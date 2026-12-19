package ui

import (
	"context"
	"fmt"

	"audio-studio/internal/dsp"
	"audio-studio/internal/fb"
	"audio-studio/internal/input"
)

var genPresetFreqs = []float64{100, 220, 440, 1000, 3150, 8000, 14000, 19500}

func (a *App) handleGenKey(ctx context.Context, k input.KeyAction) {
	switch k {
	case input.KeyLeft:
		a.Gen.FreqHz = max(40, a.Gen.FreqHz/1.122462) // -2 semitones
	case input.KeyRight:
		a.Gen.FreqHz = min(20000, a.Gen.FreqHz*1.122462)
	case input.KeyUp:
		a.Gen.LevelPct = min(70, a.Gen.LevelPct+5)
	case input.KeyDown:
		a.Gen.LevelPct = max(10, a.Gen.LevelPct-5)
	case input.KeySoft4:
		a.Gen.Wave = (a.Gen.Wave + 1) % 5
	case input.KeyEnter, input.KeySoft5:
		if a.Gen.Playing {
			a.stopPlayback()
			a.showToast("Generator stopped", fb.ColAmber)
			return
		}
		if a.engine == nil {
			return
		}
		a.Gen.Playing = true
		spec := dsp.ToneSpec{
			Kind:        a.Gen.Wave,
			FreqHz:      a.Gen.FreqHz,
			EndFreqHz:   14000,
			SampleRate:  48000,
			DurationSec: 3.0,
			Amplitude:   float64(a.Gen.LevelPct) / 100.0,
		}
		a.showToast(fmt.Sprintf("TX %s %.0fHz (3s)", spec.Kind.String(), spec.FreqHz), fb.ColEmerald)
		a.startPlayback(ctx, func(pctx context.Context) error {
			return a.engine.PlayToneSafe(pctx, spec)
		}, "Tone complete")
	case input.KeySoft6:
		// Jump to next standard audio test frequency preset.
		next := genPresetFreqs[0]
		for _, f := range genPresetFreqs {
			if f > a.Gen.FreqHz+5 {
				next = f
				break
			}
		}
		a.Gen.FreqHz = next
	case input.KeySoft7:
		a.SetTab(TabScope)
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) drawGen(c *fb.Canvas) {
	borderCol := fb.ColCyan
	stateLbl := "IDLE (Half-Duplex Safe)"
	if a.Gen.Playing {
		borderCol = fb.ColEmerald
		stateLbl = "OUTPUTTING TO SPEAKER (WATCH MUTED)"
	}

	c.FillRect(6, 22, 308, 116, fb.ColSurface)
	c.DrawRect(6, 22, 308, 116, borderCol)
	c.DrawText(14, 28, stateLbl, borderCol, 1)

	c.DrawText(14, 46, "WAVE : "+a.Gen.Wave.String(), fb.ColMagenta, 2)
	c.DrawText(14, 70, fmt.Sprintf("FREQ : %s", fmtFreq(float32(a.Gen.FreqHz))), fb.ColCyan, 2)
	c.DrawText(14, 96, fmt.Sprintf("LEVEL: %d%% (capped <=70%% ear-safe)", a.Gen.LevelPct), fb.ColFg, 1)

	// Output level bar.
	c.FillRect(14, 110, 280, 9, fb.ColBg)
	c.DrawRect(14, 110, 280, 9, fb.ColBorder)
	fillW := (a.Gen.LevelPct * 276) / 70
	c.FillRect(16, 112, fillW, 5, fb.ColEmerald)
	c.DrawText(14, 124, "Z/C: Freq  F/X: Level  6: Preset", fb.ColMuted, 1)

	playLbl := "PLAY"
	if a.Gen.Playing {
		playLbl = "STOP"
	}
	a.drawNavBar(c, [5]string{"WAVE", playLbl, "PRST", "SCOP", "MENU"})
}
