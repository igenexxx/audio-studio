package ui

import (
	"fmt"
	"math"

	"audio-studio/internal/dsp"
	"audio-studio/internal/fb"
	"audio-studio/internal/input"
)

func (a *App) handleSpectrumKey(k input.KeyAction) {
	switch k {
	case input.KeyLeft:
		a.Spec.CursorCol = max(0, a.Spec.CursorCol-1)
	case input.KeyRight:
		a.Spec.CursorCol = min(dsp.DisplayBins-1, a.Spec.CursorCol+1)
	case input.KeyUp:
		a.Spec.CursorCol = min(dsp.DisplayBins-1, a.Spec.CursorCol+4)
	case input.KeyDown:
		a.Spec.CursorCol = max(0, a.Spec.CursorCol-4)
	case input.KeySoft4:
		if a.Spec.LowBandZoom {
			a.showToast("500Hz Belt Zoom uses LIN scale", fb.ColAmber)
			return
		}
		a.Spec.Scale = (a.Spec.Scale + 1) % 3
		if a.engine != nil {
			a.engine.SetScaleMode(a.Spec.Scale)
		}
		a.resetSpectrumPeaks()
		a.showToast("Scale: "+a.Spec.Scale.String(), fb.ColCyan)
	case input.KeySoft5:
		a.Spec.PeakMode = (a.Spec.PeakMode + 1) % 3
		a.resetSpectrumPeakCaps()
		switch a.Spec.PeakMode {
		case PeakDecay:
			a.showToast("Peak Caps: DECAY (falling)", fb.ColAmber)
		case PeakHold:
			a.showToast("Peak Caps: MAX HOLD (sticky)", fb.ColAmber)
		default:
			a.showToast("Peak Caps: OFF", fb.ColMuted)
		}
	case input.KeySoft6:
		// Cycle band mode: 48 kHz -> 96 kHz US -> 30-500 Hz High-Res Belt Zoom.
		switch {
		case a.Spec.LowBandZoom:
			a.Spec.LowBandZoom = false
			a.setSampleRate(48000)
			a.resetSpectrumPeaks()
			a.showToast("Band: 40Hz-24kHz (48k)", fb.ColCyan)
		case a.Set.Settings.SampleRate < 96000:
			a.setSampleRate(96000)
			a.resetSpectrumPeaks()
			a.showToast("Band: 40Hz-48kHz (96kUS)", fb.ColMagenta)
		default:
			a.Spec.LowBandZoom = true
			a.resetSpectrumPeaks()
			a.showToast("Band: 30-500Hz High-Res", fb.ColEmerald)
		}
	case input.KeySoft7:
		a.Spec.Frozen = !a.Spec.Frozen
		if a.Spec.Frozen {
			a.snapCursorToPeakBar()
			a.showToast("Frozen at peak! Z/C: inspect", fb.ColAmber)
		}
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) snapCursorToPeakBar() {
	src := &a.Spec.Peaks
	if a.Spec.PeakMode == PeakOff {
		if a.Spec.LowBandZoom {
			src = &a.frame.LowBandCols
		} else {
			src = &a.frame.SpectrumCols
		}
	}
	bestCol := 0
	bestVal := src[0]
	for i := 1; i < dsp.DisplayBins; i++ {
		if src[i] > bestVal {
			bestVal = src[i]
			bestCol = i
		}
	}
	a.Spec.CursorCol = bestCol
}

func (a *App) resetSpectrumPeakCaps() {
	for i := range a.Spec.Peaks {
		a.Spec.Peaks[i] = float32(dsp.DBFloor)
	}
	clear(a.Spec.PeakAge[:])
}

func (a *App) resetSpectrumPeaks() {
	a.resetSpectrumPeakCaps()
	a.Spec.WFFilled = 0
}

func (a *App) drawSpectrum(c *fb.Canvas) {
	sr := a.frame.SampleRate
	if sr <= 0 {
		sr = a.Set.Settings.SampleRate
	}
	cols := &a.frame.SpectrumCols
	fLo, fHi := 40.0, float64(sr)/2.0
	scaleMode := a.Spec.Scale
	bandTag := fmt.Sprintf("%dk %s", sr/1000, scaleMode.String())
	if a.Spec.LowBandZoom {
		cols = &a.frame.LowBandCols
		fLo, fHi = dsp.LowBandMinHz, dsp.LowBandMaxHz
		scaleMode = dsp.ScaleLinear
		bandTag = "30-500Hz"
	}
	if a.Spec.Frozen && a.Spec.WFFilled > 0 {
		lastIdx := (a.Spec.WFHead - 1 + WaterfallRows) % WaterfallRows
		cols = &a.Spec.Waterfall[lastIdx]
	}

	curHz := dsp.ColumnCenterFreqHz(a.Spec.CursorCol, dsp.DisplayBins, scaleMode, fLo, fHi)
	curDB := cols[a.Spec.CursorCol]
	curMaxDB := a.Spec.Peaks[a.Spec.CursorCol]

	// Overall live peak readout (uses high-res Belt Hz when in 30-500 Hz zoom!).
	pkHz := a.frame.Features.PeakFreqHz
	pkDB := a.frame.Features.PeakBinDBFS
	if a.Spec.LowBandZoom && a.frame.Belt.LiveHz > 0 {
		pkHz = a.frame.Belt.LiveHz
		pkDB = a.frame.Belt.LiveDB
	}

	// Crisp 2-line numeric readout header (y = 19..36).
	c.DrawText(6, 20, fmt.Sprintf("BAR#%02d:%-7s NOW:%4.0fdB MAX:%4.0fdB",
		a.Spec.CursorCol+1, fmtFreq(float32(curHz)), curDB, curMaxDB), fb.ColCyan, 1)
	c.DrawText(6, 29, fmt.Sprintf("PEAK:%-8s (%4.0fdB)  [%s]",
		fmtFreq(pkHz), pkDB, bandTag), fb.ColEmerald, 1)

	const (
		barY0  = 39
		barH   = 42
		wfY0   = 84
		wfH    = 45
		binW   = 4
		gridX0 = 32
	)
	// Live Spectrum + Peak Caps panel (y = 39..81).
	c.FillRect(gridX0-2, barY0, dsp.DisplayBins*binW+4, barH, fb.ColBg)
	c.DrawRect(gridX0-2, barY0, dsp.DisplayBins*binW+4, barH, fb.ColBorder)
	// Subtle horizontal dB reference lines so bar heights are immediately readable.
	for _, refDB := range [2]float32{-60, -30} {
		ry := barY0 + barH - 2 - int(spectrumDisplayNorm(refDB)*float32(barH-4))
		for gx := gridX0; gx < gridX0+dsp.DisplayBins*binW; gx += 4 {
			c.SetPixel(gx, ry, fb.ColBorder)
		}
	}
	for i := range dsp.DisplayBins {
		x := gridX0 + i*binW
		norm := spectrumDisplayNorm(cols[i])
		h := int(norm * float32(barH-4))
		if cols[i] > float32(dsp.DBFloor)+0.5 && h < 1 {
			h = 1
		}
		barCol := spectrumBarColor(norm)
		if i == a.Spec.CursorCol {
			// Highlight the active cursor bar clearly in bright white-fg.
			barCol = fb.ColFg
			c.FillRect(x-1, barY0+1, binW+1, barH-2, fb.ColNavActive)
		}
		if h > 0 {
			c.FillRect(x, barY0+barH-2-h, binW-1, h, barCol)
		}
		if a.Spec.PeakMode != PeakOff {
			pNorm := spectrumDisplayNorm(a.Spec.Peaks[i])
			py := barY0 + barH - 2 - int(pNorm*float32(barH-4))
			c.FillRect(x, py, binW-1, 1, fb.ColAmber)
		}
	}
	curX := gridX0 + a.Spec.CursorCol*binW + 1
	c.VLine(curX, barY0+1, barH-2, fb.ColCyan)

	// 2D Waterfall spectrogram (y = 84..129).
	c.FillRect(gridX0-2, wfY0, dsp.DisplayBins*binW+4, wfH, fb.ColBg)
	c.DrawRect(gridX0-2, wfY0, dsp.DisplayBins*binW+4, wfH, fb.ColBorder)
	for r := range min(a.Spec.WFFilled, WaterfallRows) {
		rowIdx := (a.Spec.WFHead - 1 - r + WaterfallRows) % WaterfallRows
		py := wfY0 + 2 + r
		if py >= wfY0+wfH-1 {
			break
		}
		row := &a.Spec.Waterfall[rowIdx]
		for b := range dsp.DisplayBins {
			norm := spectrumDisplayNorm(row[b])
			c.HLine(gridX0+b*binW, py, binW, fb.WaterfallColor(norm))
		}
	}
	c.VLine(curX, wfY0+1, wfH-2, fb.ColCyan)

	// Frequency axis labels (y = 132).
	c.DrawText(gridX0, 132, fmtFreq(float32(fLo)), fb.ColMuted, 1)
	midHz := dsp.ColumnCenterFreqHz(dsp.DisplayBins/2, dsp.DisplayBins, scaleMode, fLo, fHi)
	c.DrawTextCentered(gridX0+dsp.DisplayBins*binW/2, 132, fmtFreq(float32(midHz)), fb.ColMuted, 1)
	c.DrawText(gridX0+dsp.DisplayBins*binW-36, 132, fmtFreq(float32(fHi)), fb.ColMuted, 1)
	if a.Spec.Frozen {
		c.DrawText(6, 44, "FRZ", fb.ColAmber, 1)
	}

	bandBtn := "96kUS"
	if a.Spec.LowBandZoom {
		bandBtn = "48kHz"
	} else if a.Set.Settings.SampleRate >= 96000 {
		bandBtn = "500Hz"
	}
	a.drawNavBar(c, [5]string{scaleMode.String(), a.Spec.PeakMode.ButtonLabel(), bandBtn, "FREZ", "MENU"})
}

// spectrumDisplayNorm maps dBFS in [-90, -6] onto [0, 1] with mild perceptual lift so quiet room
// signals and speech show crisp, legible bars without saturating at 100% on normal room audio.
func spectrumDisplayNorm(db float32) float32 {
	const (
		floorDB = float32(dsp.DBFloor)
		ceilDB  = float32(-6.0)
	)
	t := (db - floorDB) / (ceilDB - floorDB)
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	return float32(math.Pow(float64(t), 0.80))
}

// spectrumBarColor renders high-contrast RTA bars that remain clearly visible even at low amplitudes.
func spectrumBarColor(norm float32) uint16 {
	switch {
	case norm >= 0.85:
		return fb.ColRed
	case norm >= 0.65:
		return fb.ColAmber
	case norm >= 0.40:
		return fb.ColEmerald
	case norm >= 0.18:
		return fb.ColCyan
	default:
		return fb.RGB565(0x16, 0x86, 0xd4)
	}
}
