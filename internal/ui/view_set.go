package ui

import (
	"fmt"
	"slices"

	"audio-studio/internal/config"
	"audio-studio/internal/fb"
	"audio-studio/internal/input"
)

const settingsRowCount = 10

func (a *App) isSliderSettingRow() bool {
	return a.Set.Cursor == 0 || a.Set.Cursor == 1
}

func (a *App) handleSettingsKey(k input.KeyAction) {
	switch k {
	case input.KeyUp:
		a.Set.Cursor = (a.Set.Cursor + settingsRowCount - 1) % settingsRowCount
	case input.KeyDown:
		a.Set.Cursor = (a.Set.Cursor + 1) % settingsRowCount
	case input.KeyLeft:
		a.adjustSetting(-1)
	case input.KeyRight, input.KeyEnter:
		a.adjustSetting(1)
	case input.KeySoft4:
		if a.isSliderSettingRow() {
			a.adjustSetting(-1)
		} else {
			a.adjustSetting(1)
		}
	case input.KeySoft5:
		if a.isSliderSettingRow() {
			a.adjustSetting(1)
		} else {
			a.resetSettings()
		}
	case input.KeySoft6:
		if a.isSliderSettingRow() {
			a.resetSettings()
		}
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) resetSettings() {
	a.Set.Settings = config.DefaultSettings()
	a.persistSettings()
	if a.engine != nil {
		a.engine.ApplySettings(a.Set.Settings)
	}
	a.showToast("Settings reset to default", fb.ColAmber)
}

func (a *App) adjustSetting(dir int) {
	s := &a.Set.Settings
	switch a.Set.Cursor {
	case 0:
		s.GainDB = max(config.MinGainDB, min(config.MaxGainDB, s.GainDB+dir*config.GainStepDB))
	case 1:
		s.SpeakerVolume = max(config.MinSpeakerVol, min(config.MaxSpeakerVol, s.SpeakerVolume+dir*config.SpeakerVolStep))
	case 2:
		s.ExpertMode = !s.ExpertMode
	case 3:
		idx := max(0, slices.Index(config.ValidSampleRates, s.SampleRate))
		s.SampleRate = config.ValidSampleRates[(idx+len(config.ValidSampleRates)+dir)%len(config.ValidSampleRates)]
	case 4:
		idx := max(0, slices.Index(config.ValidChannelModes, s.ChannelMode))
		s.ChannelMode = config.ValidChannelModes[(idx+len(config.ValidChannelModes)+dir)%len(config.ValidChannelModes)]
	case 5:
		s.ALCEnabled = !s.ALCEnabled
	case 6:
		s.AutoRecordAnomaly = !s.AutoRecordAnomaly
	case 7:
		idx := max(0, slices.Index(config.ValidAnomalyCooldowns, s.AnomalyCooldownSec))
		s.AnomalyCooldownSec = config.ValidAnomalyCooldowns[(idx+len(config.ValidAnomalyCooldowns)+dir)%len(config.ValidAnomalyCooldowns)]
	case 8:
		s.TriggersEnabled = !s.TriggersEnabled
	case 9:
		s.MCPEnabled = !s.MCPEnabled
	}
	s.Sanitize()
	a.persistSettings()
	if a.engine != nil {
		a.engine.ApplySettings(*s)
	}
	if a.Set.Cursor == 9 {
		if s.MCPEnabled {
			a.showToast("MCP Server ENABLED (--mcp)", fb.ColEmerald)
		} else {
			a.showToast("MCP Server DISABLED", fb.ColAmber)
		}
	} else if a.Set.Cursor == 8 {
		if s.TriggersEnabled {
			a.showToast("Script Triggers ENABLED", fb.ColEmerald)
		} else {
			a.showToast("Script Triggers PAUSED", fb.ColAmber)
		}
	}
}

type settingsRow struct {
	Label    string
	Val      string
	Col      uint16
	IsSlider bool
	Frac     float32
}

func (a *App) drawSettings(c *fb.Canvas) {
	s := a.Set.Settings
	micCol := fb.ColEmerald
	if s.GainDB >= 39 {
		micCol = fb.ColAmber
	}
	spkCol := fb.ColCyan
	if s.SpeakerVolume >= 90 {
		spkCol = fb.ColAmber
	}
	rows := [settingsRowCount]settingsRow{
		{
			Label:    "Mic Gain",
			Val:      fmt.Sprintf("+%2ddB", s.GainDB),
			Col:      micCol,
			IsSlider: true,
			Frac:     float32(s.GainDB) / float32(config.MaxGainDB),
		},
		{
			Label:    "Speaker Vol",
			Val:      fmt.Sprintf("%3d%%", s.SpeakerVolume),
			Col:      spkCol,
			IsSlider: true,
			Frac:     float32(s.SpeakerVolume) / float32(config.MaxSpeakerVol),
		},
		{Label: "Expert Mode", Val: onOff(s.ExpertMode), Col: boolCol(s.ExpertMode, fb.ColMagenta, fb.ColMuted)},
		{Label: "Sample Rate", Val: fmt.Sprintf("%d kHz", s.SampleRate/1000), Col: fb.ColCyan},
		{Label: "Mic Channel", Val: s.ChannelMode, Col: fb.ColCyan},
		{Label: "Hardware ALC", Val: onOff(s.ALCEnabled), Col: boolCol(s.ALCEnabled, fb.ColAmber, fb.ColEmerald)},
		{Label: "Anomaly Auto-Rec", Val: onOff(s.AutoRecordAnomaly), Col: boolCol(s.AutoRecordAnomaly, fb.ColEmerald, fb.ColMuted)},
		{Label: "Anomaly Cooldown", Val: fmtCooldownSec(s.AnomalyCooldownSec), Col: fb.ColCyan},
		{Label: "Script Triggers", Val: onOff(s.TriggersEnabled), Col: boolCol(s.TriggersEnabled, fb.ColEmerald, fb.ColAmber)},
		{Label: "MCP Server (--mcp)", Val: onOff(s.MCPEnabled), Col: boolCol(s.MCPEnabled, fb.ColEmerald, fb.ColAmber)},
	}

	const (
		vis   = 6
		rowH  = 19
		rowY0 = 22
	)
	start := 0
	if a.Set.Cursor >= vis {
		start = a.Set.Cursor - vis + 1
	}
	for i := range min(vis, settingsRowCount-start) {
		idx := start + i
		r := rows[idx]
		y := rowY0 + i*rowH
		sel := idx == a.Set.Cursor
		bg, border := fb.ColSurface, fb.ColBorder
		if sel {
			bg, border = fb.ColNavActive, fb.ColCyan
		}
		c.FillRect(6, y, 308, rowH-2, bg)
		c.DrawRect(6, y, 308, rowH-2, border)
		prefix := "  "
		if sel {
			prefix = "> "
		}
		c.DrawText(10, y+5, prefix+r.Label, fb.ColFg, 1)
		if r.IsSlider {
			drawSettingsSlider(c, 102, y+5, 160, r.Frac, r.Col, sel)
			c.DrawText(270, y+5, r.Val, r.Col, 1)
		} else {
			c.DrawText(238, y+5, r.Val, r.Col, 1)
		}
	}
	if a.isSliderSettingRow() {
		a.drawNavBar(c, [5]string{"VOL -", "VOL +", "RESET", "", "HOME"})
	} else {
		a.drawNavBar(c, [5]string{"CHANGE", "RESET", "", "", "HOME"})
	}
}

func drawSettingsSlider(c *fb.Canvas, x, y, w int, frac float32, fillCol uint16, active bool) {
	frac = max(float32(0), min(float32(1), frac))
	// Track background & border (height 7px).
	c.FillRect(x, y, w, 7, fb.ColBg)
	c.DrawRect(x, y, w, 7, fb.ColBorder)
	// Subtle 25% / 50% / 75% scale ticks.
	for _, q := range [3]int{1, 2, 3} {
		tx := x + (w*q)/4
		c.VLine(tx, y+1, 5, fb.ColBorder)
	}
	// Filled level bar.
	fillW := int(frac * float32(w-2))
	if fillW > 0 {
		c.FillRect(x+1, y+1, fillW, 5, fillCol)
	}
	// Crisp thumb knob marking the exact selected position on the scale.
	knobX := x + 1 + fillW - 2
	knobX = max(x, min(x+w-5, knobX))
	knobCol := fb.ColFg
	if active {
		knobCol = fb.ColFg
	}
	c.FillRect(knobX, y-2, 5, 11, knobCol)
	c.DrawRect(knobX, y-2, 5, 11, fillCol)
}

func onOff(v bool) string {
	if v {
		return "ENABLED"
	}
	return "DISABLED"
}

func boolCol(v bool, yesCol, noCol uint16) uint16 {
	if v {
		return yesCol
	}
	return noCol
}

func fmtCooldownSec(sec int) string {
	if sec >= 60 && sec%60 == 0 {
		return fmt.Sprintf("%dm", sec/60)
	}
	return fmt.Sprintf("%ds", sec)
}
