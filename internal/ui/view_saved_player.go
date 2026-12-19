package ui

import (
	"context"
	"fmt"
	"math"
	"time"

	"audio-studio/internal/fb"
	"audio-studio/internal/input"
	"audio-studio/internal/wavfile"
)

func (a *App) openSelectedClipPlayer() {
	item, ok := a.selectedSavedItem()
	if !ok {
		return
	}
	clip, err := wavfile.ReadFile(item.Path)
	if err != nil {
		a.showToast("WAV read failed", fb.ColRed)
		return
	}
	a.stopPlayback()
	a.Saved.PlayerMeta = item
	if clip.SampleRate > 0 && len(clip.Samples) > 0 {
		a.Saved.PlayerMeta.SampleRate = clip.SampleRate
		a.Saved.PlayerMeta.DurationSec = float64(len(clip.Samples)) / float64(clip.SampleRate)
	}
	computeWaveformEnvelope(clip.Samples, &a.Saved.WaveMin, &a.Saved.WaveMax)
	a.Saved.ConfirmDelete = false
	a.Saved.Analyzed = nil
	a.Saved.PlayerOpen = true
}

func computeWaveformEnvelope(samples []int16, dstMin, dstMax *[SavedWaveCols]float32) {
	clear(dstMin[:])
	clear(dstMax[:])
	n := len(samples)
	if n == 0 {
		return
	}
	var clipPeak float32
	for _, s := range samples {
		v := float32(s) / 32768.0
		if v < 0 {
			v = -v
		}
		if v > clipPeak {
			clipPeak = v
		}
	}
	scale := float32(1.0)
	if clipPeak > 0.01 && clipPeak < 0.85 {
		scale = min(float32(12.0), float32(0.90)/clipPeak)
	}
	for col := range SavedWaveCols {
		i0 := (col * n) / SavedWaveCols
		i1 := ((col + 1) * n) / SavedWaveCols
		if i1 <= i0 {
			i1 = min(n, i0+1)
		}
		lo, hi := float32(0), float32(0)
		for i := i0; i < i1; i++ {
			v := (float32(samples[i]) / 32768.0) * scale
			if v < -1 {
				v = -1
			} else if v > 1 {
				v = 1
			}
			if v < lo {
				lo = v
			}
			if v > hi {
				hi = v
			}
		}
		dstMin[col] = lo
		dstMax[col] = hi
	}
}

func (a *App) handleSavedPlayerKey(ctx context.Context, k input.KeyAction) {
	if a.Saved.ConfirmDelete {
		if k == input.KeyEnter || k == input.KeySoft7 {
			a.stopPlayback()
			a.deleteSelectedClip()
			a.Saved.PlayerOpen = false
		}
		a.Saved.ConfirmDelete = false
		return
	}
	switch k {
	case input.KeyEnter, input.KeySpace, input.KeySoft4:
		if a.isSavedPlaying() {
			a.stopPlayback()
			a.showToast("Playback stopped", fb.ColMuted)
		} else {
			a.playCurrentPlayerClip(ctx)
		}
	case input.KeySoft5:
		a.analyzeSelectedClip()
	case input.KeySoft7, input.KeyDel:
		a.Saved.ConfirmDelete = true
	case input.KeySoft8:
		a.stopPlayback()
		a.Saved.PlayerOpen = false
	}
}

func (a *App) playCurrentPlayerClip(ctx context.Context) {
	if a.engine == nil || a.Saved.PlayerMeta.Path == "" {
		return
	}
	path := a.Saved.PlayerMeta.Path
	a.startPlayback(ctx, func(pctx context.Context) error {
		return a.engine.PlayWAVSafe(pctx, path)
	}, "Playback done")
	a.playMu.Lock()
	if a.playCancel != nil {
		a.Saved.PlayStartedAt = time.Now()
		a.Saved.Playing = true
	}
	a.playMu.Unlock()
}

func (a *App) drawSavedPlayer(c *fb.Canvas) {
	m := a.Saved.PlayerMeta
	a.playMu.Lock()
	playing := a.Saved.Playing
	startedAt := a.Saved.PlayStartedAt
	a.playMu.Unlock()

	// Clip header bar: filename + recorded date/time (y = 21..39).
	c.FillRect(6, 21, 308, 18, fb.ColSurfaceAlt)
	c.DrawRect(6, 21, 308, 18, fb.ColCyan)
	c.DrawText(10, 26, truncate(m.Name, 24), fb.ColCyan, 1)
	c.DrawText(186, 26, fmtClipTime(m.CreatedAt), fb.ColFg, 1)

	// Full-width Waveform box (y = 42..114).
	c.FillRect(6, 42, 308, 72, fb.ColSurface)
	c.DrawRect(6, 42, 308, 72, fb.ColBorder)
	const (
		x0    = 12
		midY  = 78
		halfH = 30.0
	)
	c.HLine(x0, midY, SavedWaveCols, fb.ColBorder)

	playCol := -1
	elapsedSec := 0.0
	if playing && m.DurationSec > 0 {
		elapsedSec = min(m.DurationSec, time.Since(startedAt).Seconds())
		playCol = max(0, min(SavedWaveCols-1, int((elapsedSec/m.DurationSec)*float64(SavedWaveCols-1))))
	}

	for i := range SavedWaveCols {
		yTop := midY - int(math.Round(float64(a.Saved.WaveMax[i])*halfH))
		yBot := midY - int(math.Round(float64(a.Saved.WaveMin[i])*halfH))
		yTop = max(46, min(110, yTop))
		yBot = max(46, min(110, yBot))
		col := fb.ColCyan
		if playCol >= 0 && i <= playCol {
			col = fb.ColEmerald
		}
		if yBot <= yTop {
			c.SetPixel(x0+i, yTop, col)
		} else {
			c.VLine(x0+i, yTop, yBot-yTop+1, col)
		}
	}
	if playCol >= 0 {
		px := x0 + playCol
		// High-contrast 2px moving timestamp playhead + top marker cap.
		c.VLine(px, 43, 70, fb.ColAmber)
		if px+1 < x0+SavedWaveCols {
			c.VLine(px+1, 43, 70, fb.ColFg)
		}
		c.FillRect(max(x0, px-2), 43, 5, 3, fb.ColRed)
	}

	// Telemetry & transport strip (y = 117..138).
	c.FillRect(6, 117, 308, 21, fb.ColSurface)
	c.DrawRect(6, 117, 308, 21, fb.ColBorder)
	stateTxt, stateCol := "STOPPED", fb.ColMuted
	if playing {
		stateTxt, stateCol = "PLAYING", fb.ColEmerald
	}
	c.DrawText(10, 124, fmt.Sprintf("%s %4.1f/%.1fs", stateTxt, elapsedSec, m.DurationSec), stateCol, 1)
	c.DrawText(152, 124, fmt.Sprintf("%dk %-13s %3.0fdB", m.SampleRate/1000, truncate(m.TopClass, 13), m.RMSDBFS), fb.ColFg, 1)

	if a.Saved.ConfirmDelete {
		drawConfirmBanner(c, "Delete this .wav file? [Enter/7=YES]")
	}
	playLbl, playColAccent := "PLAY", fb.ColEmerald
	if playing {
		playLbl, playColAccent = "STOP", fb.ColRed
	}
	a.drawNavBarStyled(c, [5]string{playLbl, "INFO", "", "DEL", "BACK"}, [5]uint16{playColAccent, 0, 0, 0, 0})
}

func fmtClipTime(rfc3339 string) string {
	if rfc3339 == "" {
		return "--:--:--"
	}
	t, err := time.Parse(time.RFC3339, rfc3339)
	if err != nil {
		return truncate(rfc3339, 19)
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func (a *App) analyzeSelectedClip() {
	if a.engine == nil {
		return
	}
	item, ok := a.selectedSavedItem()
	if !ok {
		return
	}
	clip, err := wavfile.ReadFile(item.Path)
	if err != nil {
		a.showToast("WAV read failed", fb.ColRed)
		return
	}
	res := a.engine.AnalyzeClip(clip)
	a.Saved.Analyzed = &res
	a.Saved.AnalyzedName = item.Name
}

func (a *App) drawSavedAnalysis(c *fb.Canvas) {
	f := a.Saved.Analyzed
	c.FillRect(6, 22, 308, 116, fb.ColSurface)
	c.DrawRect(6, 22, 308, 116, fb.ColMagenta)
	c.DrawText(12, 27, "CLIP: "+truncate(a.Saved.AnalyzedName, 36), fb.ColCyan, 1)
	c.DrawText(12, 42, truncate(f.Sound.Label, 20), fb.ColMagenta, 2)
	c.DrawText(254, 42, fmt.Sprintf("%2.0f%%", f.Sound.Confidence*100), fb.ColEmerald, 2)
	c.DrawText(12, 64, fmt.Sprintf("RMS:%4.1fdB  PK:%4.1fdB  CF:%.1f", f.Features.RMSDBFS, f.Features.PeakDBFS, f.Features.CrestFactor), fb.ColFg, 1)
	c.DrawText(12, 78, fmt.Sprintf("PEAK:%-8s  PITCH:%-8s (%s%d)", fmtFreq(f.Features.PeakFreqHz), fmtFreq(f.Pitch.FreqHz), f.Pitch.NoteName, f.Pitch.Octave), fb.ColFg, 1)
	c.DrawText(12, 92, fmt.Sprintf("AE-SCORE:%2.0f  HOT:%-7s  THD:%.1f%%", f.AnomalyAE.NeuralScore, fmtFreq(f.AnomalyAE.PeakFreqHz), f.Features.THDPct), fb.ColAmber, 1)
	sig := "No narrowband/ultrasonic carrier"
	if f.Signals.UltrasonicActive {
		sig = fmt.Sprintf("US: %s @ %s", f.Signals.UltrasonicKind, fmtFreq(f.Signals.UltrasonicFreqHz))
	} else if f.Signals.DTMFDigit != "" {
		sig = "DTMF digit: " + f.Signals.DTMFDigit
	}
	c.DrawText(12, 108, truncate(sig, 46), fb.ColEmerald, 1)
	c.DrawText(12, 124, "Press Esc or Enter to return", fb.ColMuted, 1)
	a.drawNavBar(c, [5]string{"", "BACK", "", "", "BACK"})
}
