package ui

import (
	"context"
	"fmt"
	"math"

	"audio-studio/internal/fb"
	"audio-studio/internal/input"
)

func (a *App) handleListenKey(ctx context.Context, k input.KeyAction) {
	switch k {
	case input.KeyEnter, input.KeySoft4:
		if a.engine == nil {
			return
		}
		if a.frame.Recording {
			meta, err := a.engine.StopAndSaveRecording("rec")
			if err != nil {
				a.showToast("Save failed", fb.ColRed)
			} else {
				a.Listen.LastSaved = meta.Name
				a.Listen.LastClipPath = meta.Path
				a.reloadSaved()
				a.showToast("Saved "+truncate(meta.Name, 22), fb.ColEmerald)
			}
		} else {
			a.engine.StartManualRecording()
			a.showToast("Recording .wav...", fb.ColRed)
		}
	case input.KeySoft5:
		if a.Listen.LastClipPath != "" && a.engine != nil {
			a.Listen.Playing = true
			path := a.Listen.LastClipPath
			a.startPlayback(ctx, func(pctx context.Context) error {
				return a.engine.PlayWAVSafe(pctx, path)
			}, "Playback done")
		} else if a.engine != nil {
			meta, err := a.engine.StopAndSaveRecording("snap")
			if err == nil {
				a.Listen.LastSaved = meta.Name
				a.Listen.LastClipPath = meta.Path
				a.reloadSaved()
				a.showToast("Saved 2s ring snap", fb.ColEmerald)
			}
		}
	case input.KeySoft6:
		a.enrollCurrentSound()
	case input.KeySoft7:
		a.Listen.Frozen = !a.Listen.Frozen
		if a.Listen.Frozen {
			a.Listen.FrozenFrame = a.frame
			a.showToast("Display frozen", fb.ColAmber)
		} else {
			a.showToast("Live resume", fb.ColCyan)
		}
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) enrollCurrentSound() string {
	if a.engine == nil || a.engine.Profiles() == nil {
		return ""
	}
	f := a.activeListenFrame()
	if f.Sound.Label == "" {
		a.showToast("Wait for audio frame", fb.ColAmber)
		return ""
	}
	a.Match.NextSeq++
	name := fmt.Sprintf("Sound_%02d_%s", a.Match.NextSeq, truncate(f.Sound.Label, 10))
	if err := a.engine.Profiles().Enroll(name, f.Sound.Label, f.Sound.Embedding); err != nil {
		a.showToast("Learn failed", fb.ColRed)
		return ""
	}
	a.reloadProfiles()
	a.selectProfileByName(name)
	a.showToast("Learned "+truncate(name, 20), fb.ColMagenta)
	return name
}

func (a *App) activeListenFrame() (f struct {
	WaveformLen int
	Sound       struct {
		Label      string
		Coarse     string
		Confidence float32
		IsAlert    bool
		Embedding  [32]float32
	}
}) {
	src := a.frame
	if a.Listen.Frozen {
		src = a.Listen.FrozenFrame
	}
	f.WaveformLen = len(src.Waveform)
	f.Sound.Label = src.Sound.Label
	f.Sound.Coarse = src.Sound.Coarse
	f.Sound.Confidence = src.Sound.Confidence
	f.Sound.IsAlert = src.Sound.IsAlert
	f.Sound.Embedding = src.Sound.Embedding
	return f
}

func (a *App) drawListen(c *fb.Canvas) {
	f := a.frame
	if a.Listen.Frozen {
		f = a.Listen.FrozenFrame
	}

	// Waveform ribbon box (y = 21..64).
	c.FillRect(6, 21, 308, 42, fb.ColSurface)
	c.DrawRect(6, 21, 308, 42, fb.ColBorder)
	midY := 42
	c.HLine(7, midY, 306, fb.ColBorder)
	prevX, prevY := 8, midY
	for i, s := range f.Waveform {
		x := 8 + (i*302)/len(f.Waveform)
		y := midY - int(math.Round(float64(s)*18.0))
		y = max(23, min(61, y))
		if i > 0 {
			c.DrawLine(prevX, prevY, x, y, fb.ColCyan)
		}
		prevX, prevY = x, y
	}
	if a.Listen.Frozen {
		c.DrawText(272, 24, "FROZEN", fb.ColAmber, 1)
	}

	// RMS dBFS Level Meter (y = 66..76).
	rmsFrac := max(float32(0), min(float32(1), (f.Features.RMSDBFS+90.0)/90.0))
	barW := int(rmsFrac * 214)
	barCol := fb.ColEmerald
	if f.Features.RMSDBFS > -12 {
		barCol = fb.ColAmber
	}
	if f.Features.ClippingFlag {
		barCol = fb.ColRed
	}
	c.FillRect(6, 66, 218, 9, fb.ColSurface)
	c.DrawRect(6, 66, 218, 9, fb.ColBorder)
	if barW > 0 {
		c.FillRect(8, 68, barW, 5, barCol)
	}
	c.DrawText(228, 67, fmt.Sprintf("%4.0fdB %s", f.Features.RMSDBFS, fmtFreq(f.Features.PeakFreqHz)), fb.ColFg, 1)

	// SoundNet-2D ML Classification Card (y = 78..139).
	cardBorder := fb.ColMagenta
	if f.Sound.IsAlert {
		cardBorder = fb.ColRed
	}
	c.FillRect(6, 78, 308, 61, fb.ColSurface)
	c.DrawRect(6, 78, 308, 61, cardBorder)
	lbl := f.Sound.Label
	if lbl == "" {
		lbl = "Listening..."
	}
	c.DrawText(12, 82, truncate(lbl, 22), cardBorder, 2)
	c.DrawText(248, 82, fmt.Sprintf("%3.0f%%", f.Sound.Confidence*100), fb.ColEmerald, 2)

	// Top-2 / Top-3 runner-ups + Coarse group + Custom 32D match.
	c.DrawText(12, 102, fmt.Sprintf("GRP:%-12s  FLAT:%.2f  F0:%s",
		truncate(f.Sound.Coarse, 12), f.Features.Flatness, fmtFreq(f.Pitch.FreqHz)), fb.ColMuted, 1)
	if f.Sound.Top3[1].Label != "" {
		c.DrawText(12, 114, fmt.Sprintf("2:%-16s %2.0f%%  3:%-12s %2.0f%%",
			truncate(f.Sound.Top3[1].Label, 16), f.Sound.Top3[1].Confidence*100,
			truncate(f.Sound.Top3[2].Label, 12), f.Sound.Top3[2].Confidence*100), fb.ColFg, 1)
	}
	status := "Press 4 REC to record or 5 SNAP 2s ring"
	statusCol := fb.ColMuted
	if len(f.ProfileMatch) > 0 && f.ProfileMatch[0].Confident {
		status = fmt.Sprintf("32D MATCH: %s (%.0f%%)", f.ProfileMatch[0].Name, f.ProfileMatch[0].Similarity*100)
		statusCol = fb.ColEmerald
	} else if a.Listen.LastSaved != "" {
		status = "Last: " + a.Listen.LastSaved
		statusCol = fb.ColCyan
	}
	c.DrawText(12, 127, truncate(status, 48), statusCol, 1)

	recLbl := "REC"
	if a.frame.Recording {
		recLbl = "STOP"
	}
	playLbl := "SNAP"
	if a.Listen.LastClipPath != "" {
		playLbl = "PLAY"
	}
	a.drawNavBar(c, [5]string{recLbl, playLbl, "LEARN", "HOLD", "HOME"})
}
