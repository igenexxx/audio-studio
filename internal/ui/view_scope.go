package ui

import (
	"fmt"
	"math"

	"audio-studio/internal/fb"
	"audio-studio/internal/input"
)

func (a *App) handleScopeKey(k input.KeyAction) {
	switch k {
	case input.KeyUp, input.KeySoft4:
		switch a.Scope.GainX {
		case 1:
			a.Scope.GainX = 2
		case 2:
			a.Scope.GainX = 4
		default:
			a.Scope.GainX = 1
		}
		a.showToast(fmt.Sprintf("Scope Gain: %dx", a.Scope.GainX), fb.ColCyan)
	case input.KeyDown:
		if a.Scope.GainX > 1 {
			a.Scope.GainX /= 2
		}
	case input.KeySoft5:
		a.Scope.Frozen = !a.Scope.Frozen
	case input.KeySoft6:
		a.SetTab(TabGen)
	case input.KeySoft7:
		a.SetTab(TabSpectrum)
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) drawScope(c *fb.Canvas) {
	f := a.frame

	// Triggered Oscilloscope box (y = 21..82).
	const (
		boxX = 6
		boxY = 21
		boxW = 308
		boxH = 60
		midY = boxY + boxH/2
	)
	c.FillRect(boxX, boxY, boxW, boxH, fb.ColSurface)
	c.DrawRect(boxX, boxY, boxW, boxH, fb.ColBorder)
	// Graticule grid
	c.HLine(boxX+1, midY, boxW-2, fb.ColBorder)
	for gx := boxX + 38; gx < boxX+boxW; gx += 38 {
		c.VLine(gx, boxY+1, boxH-2, fb.ColBorder)
	}
	scale := 24.0 * float64(a.Scope.GainX)
	prevX, prevY := boxX+2, midY
	for i, s := range f.Waveform {
		x := boxX + 2 + (i*(boxW-4))/len(f.Waveform)
		y := midY - int(math.Round(float64(s)*scale))
		y = max(boxY+2, min(boxY+boxH-3, y))
		if i > 0 {
			c.DrawLine(prevX, prevY, x, y, fb.ColEmerald)
		}
		prevX, prevY = x, y
	}
	c.DrawText(10, 24, fmt.Sprintf("TRIG:0+ %dx", a.Scope.GainX), fb.ColCyan, 1)
	c.DrawText(214, 24, fmt.Sprintf("CF:%.1f THD:%.0f%%", f.Features.CrestFactor, f.Features.THDPct), fb.ColMuted, 1)

	// YIN Chromatic Tuner Card (y = 84..139).
	c.FillRect(6, 84, 308, 55, fb.ColSurface)
	c.DrawRect(6, 84, 308, 55, fb.ColCyan)
	if f.Pitch.Voiced {
		noteStr := fmt.Sprintf("%s%d", f.Pitch.NoteName, f.Pitch.Octave)
		noteCol := fb.ColEmerald
		if f.Pitch.CentsOff > 10 || f.Pitch.CentsOff < -10 {
			noteCol = fb.ColAmber
		}
		c.DrawText(14, 90, noteStr, noteCol, 2)
		c.DrawText(74, 90, fmt.Sprintf("%.1f Hz", f.Pitch.FreqHz), fb.ColFg, 2)
		c.DrawText(246, 94, fmt.Sprintf("%+3dc", f.Pitch.CentsOff), noteCol, 1)

		// Cents meter (-50 .. +50 cents).
		barX, barY, barW := 24, 114, 272
		c.FillRect(barX, barY, barW, 8, fb.ColBg)
		c.DrawRect(barX, barY, barW, 8, fb.ColBorder)
		centerX := barX + barW/2
		c.VLine(centerX, barY-2, 12, fb.ColEmerald)
		clamped := max(-50, min(50, f.Pitch.CentsOff))
		needleX := centerX + (clamped*(barW/2-4))/50
		c.FillRect(needleX-2, barY+1, 5, 6, noteCol)
		c.DrawText(24, 126, "-50c", fb.ColMuted, 1)
		c.DrawTextCentered(centerX, 126, fmt.Sprintf("CLARITY: %.0f%%", f.Pitch.Clarity*100), fb.ColMuted, 1)
		c.DrawText(272, 126, "+50c", fb.ColMuted, 1)
	} else {
		c.DrawTextCentered(160, 102, "YIN TUNER: NO TONAL PITCH", fb.ColMuted, 1)
		c.DrawTextCentered(160, 118, fmt.Sprintf("RMS:%4.1fdB  ZCR:%.3f  CENT:%s",
			f.Features.RMSDBFS, f.Features.ZCR, fmtFreq(f.Features.CentroidHz)), fb.ColFg, 1)
	}

	a.drawNavBar(c, [5]string{fmt.Sprintf("GAIN%d", a.Scope.GainX), "FREZ", "GEN", "SPEC", "MENU"})
}
