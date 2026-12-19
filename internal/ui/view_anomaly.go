package ui

import (
	"fmt"
	"time"

	"audio-studio/internal/audio"
	"audio-studio/internal/audioml"
	"audio-studio/internal/config"
	"audio-studio/internal/dsp"
	"audio-studio/internal/fb"
	"audio-studio/internal/input"
)

func (a *App) handleAnomalyKey(k input.KeyAction) {
	switch k {
	case input.KeyEnter, input.KeySoft4:
		if a.engine != nil {
			a.engine.StartBaselineLearn(5 * time.Second)
			a.showToast("Learning 5s normal baseline...", fb.ColCyan)
		}
	case input.KeySoft5:
		a.Set.Settings.AutoRecordAnomaly = !a.Set.Settings.AutoRecordAnomaly
		a.persistSettings()
		if a.engine != nil {
			a.engine.ApplySettings(a.Set.Settings)
		}
		if a.Set.Settings.AutoRecordAnomaly {
			a.showToast("Auto-Rec 2s+3s ARMED", fb.ColEmerald)
		} else {
			a.showToast("Auto-Rec PAUSED", fb.ColAmber)
		}
	case input.KeySoft6:
		idx := 0
		for i, s := range config.ValidSensitivities {
			if s == a.Set.Settings.AnomalySensitivity {
				idx = (i + 1) % len(config.ValidSensitivities)
				break
			}
		}
		a.Set.Settings.AnomalySensitivity = config.ValidSensitivities[idx]
		a.persistSettings()
		if a.engine != nil {
			a.engine.ApplySettings(a.Set.Settings)
		}
		a.showToast("Sensitivity: "+a.Set.Settings.AnomalySensitivity, fb.ColAmber)
	case input.KeySoft7:
		a.Anomaly.ShowLog = !a.Anomaly.ShowLog
	case input.KeyDel:
		if a.engine != nil {
			a.engine.ClearAnomalyLogs()
			a.showToast("Anomaly log cleared", fb.ColMuted)
		}
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) drawAnomaly(c *fb.Canvas) {
	f := a.frame
	verdictCol := fb.ColEmerald
	switch f.Fused.Verdict {
	case audioml.VerdictWatch:
		verdictCol = fb.ColAmber
	case audioml.VerdictAnomaly:
		verdictCol = fb.ColRed
	}
	if f.Learning {
		verdictCol = fb.ColCyan
	}

	// Verdict & Fused Score Card (y = 21..57).
	c.FillRect(6, 21, 308, 36, fb.ColSurface)
	c.DrawRect(6, 21, 308, 36, verdictCol)
	badge := f.Fused.Verdict.String()
	if f.Learning {
		badge = "LEARNING"
	} else if f.PlaybackMuted {
		badge = "MUTED"
	}
	c.DrawText(12, 26, badge, verdictCol, 2)
	c.DrawText(142, 26, fmt.Sprintf("SCORE:%3.0f", f.Fused.FusedScore), fb.ColFg, 2)
	c.DrawText(12, 45, fmt.Sprintf("Z:%+.1f AE:%2.0f HOT:%-6s %s CD:%s",
		f.Fused.BaselineZ, f.Fused.NeuralScore, fmtFreq(f.Fused.PeakFreqHz),
		a.Set.Settings.AnomalySensitivity[:3], fmtCooldownSec(a.Set.Settings.AnomalyCooldownSec)), fb.ColMuted, 1)

	if a.Anomaly.ShowLog {
		a.drawAnomalyLogPanel(c)
	} else {
		a.drawAnomalyHeatPanel(c)
	}

	armLbl := "ARMD"
	if !a.Set.Settings.AutoRecordAnomaly {
		armLbl = "PASS"
	}
	logLbl := "LOG"
	if a.Anomaly.ShowLog {
		logLbl = "HEAT"
	}
	a.drawNavBar(c, [5]string{"LERN", armLbl, "SENS", logLbl, "MENU"})
}

func (a *App) drawAnomalyHeatPanel(c *fb.Canvas) {
	c.FillRect(6, 60, 308, 79, fb.ColSurface)
	c.DrawRect(6, 60, 308, 79, fb.ColBorder)
	c.DrawText(12, 64, "32-BAND FAULT HEATMAP (EWMA + AnomalyAE-2D)", fb.ColMagenta, 1)

	const (
		x0   = 16
		barW = 9
		yBot = 124
		maxH = 46
	)
	for b := range dsp.MLNumMels {
		v := max(float32(0), min(float32(1), a.frame.Fused.BandHeat[b]))
		h := max(2, int(v*maxH))
		col := fb.ColCyan
		if v > 0.70 {
			col = fb.ColRed
		} else if v > 0.42 {
			col = fb.ColAmber
		}
		c.FillRect(x0+b*barW, yBot-h, barW-2, h, col)
	}
	c.DrawText(16, 128, "60Hz", fb.ColMuted, 1)
	c.DrawTextCentered(160, 128, "1.2kHz", fb.ColMuted, 1)
	c.DrawText(270, 128, "7.8kHz", fb.ColMuted, 1)
}

func (a *App) drawAnomalyLogPanel(c *fb.Canvas) {
	c.FillRect(6, 60, 308, 79, fb.ColSurface)
	c.DrawRect(6, 60, 308, 79, fb.ColBorder)
	c.DrawText(12, 64, "CONFIRMED ANOMALY EVENTS (DEL: CLEAR)", fb.ColAmber, 1)
	var logs []audio.AnomalyEventLog
	if a.engine != nil {
		logs = a.engine.AnomalyLogs()
	}
	if len(logs) == 0 {
		c.DrawTextCentered(160, 96, "No confirmed anomalies yet", fb.ColMuted, 1)
		return
	}
	y := 78
	for i := range min(4, len(logs)) {
		ev := logs[i]
		line := fmt.Sprintf("%s S:%2.0f %-7s %s",
			ev.Timestamp.Local().Format("15:04:05"), ev.Score, fmtFreq(ev.PeakFreqHz), truncate(ev.TopClass, 14))
		c.DrawText(12, y, line, fb.ColFg, 1)
		if ev.ClipName != "" {
			c.DrawText(276, y, "WAV", fb.ColEmerald, 1)
		}
		y += 14
	}
}
