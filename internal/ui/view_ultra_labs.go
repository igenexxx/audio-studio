package ui

import (
	"fmt"

	"audio-studio/internal/audio"
	"audio-studio/internal/dsp"
	"audio-studio/internal/fb"
	"audio-studio/internal/input"
)

func (a *App) handleUltraDopplerKey(k input.KeyAction) {
	switch k {
	case input.KeyEnter, input.KeySpace, input.KeySoft4:
		a.Ultra.TXActive = !a.Ultra.TXActive
		if a.engine != nil {
			if a.Ultra.TXActive {
				a.engine.SetDopplerCarrierHz(dsp.DopplerCarriers[a.Ultra.CarrierIdx])
				a.engine.SetUltraLabMode(audio.UltraModeDoppler)
				a.showToast(fmt.Sprintf("Doppler TX %.1fkHz ON", dsp.DopplerCarriers[a.Ultra.CarrierIdx]/1000.0), fb.ColEmerald)
			} else {
				a.engine.SetUltraLabMode(audio.UltraModeScan)
				a.showToast("Doppler TX STOPPED", fb.ColMuted)
			}
		}
	case input.KeyLeft:
		a.stepDopplerCarrier(-1)
	case input.KeyRight, input.KeySoft5:
		a.stepDopplerCarrier(1)
	}
}

func (a *App) stepDopplerCarrier(dir int) {
	n := len(dsp.DopplerCarriers)
	a.Ultra.CarrierIdx = (a.Ultra.CarrierIdx + n + dir) % n
	hz := dsp.DopplerCarriers[a.Ultra.CarrierIdx]
	if a.engine != nil {
		a.engine.SetDopplerCarrierHz(hz)
	}
	a.showToast(fmt.Sprintf("Carrier: %.1f kHz", hz/1000.0), fb.ColCyan)
}

func (a *App) drawUltraDoppler(c *fb.Canvas) {
	d := a.frame.Doppler
	carrierHz := dsp.DopplerCarriers[a.Ultra.CarrierIdx]

	// Motion & Velocity Status Card (y = 35..67).
	stCol := fb.ColMuted
	switch d.State {
	case "APPROACH":
		stCol = fb.ColEmerald
	case "RECEDE":
		stCol = fb.ColCyan
	case "WAVE":
		stCol = fb.ColMagenta
	case "STILL":
		stCol = fb.ColFg
	}
	c.FillRect(6, 35, 308, 32, fb.ColSurface)
	c.DrawRect(6, 35, 308, 32, stCol)

	stateLbl := d.State
	if !a.Ultra.TXActive {
		stateLbl = "STANDBY"
		stCol = fb.ColMuted
	}
	c.DrawText(12, 40, stateLbl, stCol, 2)
	velTxt := fmt.Sprintf("%+.2f m/s", d.VelocityMS)
	if !a.Ultra.TXActive || d.State == "STILL" {
		velTxt = " 0.00 m/s"
	}
	c.DrawText(160, 40, velTxt, fb.ColFg, 2)
	c.DrawText(12, 57, fmt.Sprintf("TX: %.1fkHz  LOCK: %4.0fdB  dF: %+4.0fHz",
		carrierHz/1000.0, d.CarrierDB, d.PeakShiftHz), fb.ColMuted, 1)

	// Bipolar Doppler Spectrum (-250 Hz RECEDE .. 0 .. +250 Hz APPROACH) (y = 70..139).
	c.FillRect(6, 70, 308, 69, fb.ColSurface)
	c.DrawRect(6, 70, 308, 69, fb.ColBorder)
	c.DrawText(10, 74, "RECEDE (-Hz)", fb.ColCyan, 1)
	c.DrawTextCentered(160, 74, "0Hz", fb.ColAmber, 1)
	c.DrawText(224, 74, "APPROACH (+Hz)", fb.ColEmerald, 1)

	const (
		x0   = 32
		binW = 4
		yBot = 127
		maxH = 40
	)
	midX := x0 + (dsp.DisplayBins/2)*binW
	c.VLine(midX, 84, maxH+2, fb.ColAmber)
	for i := range dsp.DisplayBins {
		norm := max(float32(0), min(float32(1), (d.Spectrum[i]+90.0)/70.0))
		h := int(norm * maxH)
		if h > 0 {
			col := fb.ColCyan
			if i >= dsp.DisplayBins/2 {
				col = fb.ColEmerald
			}
			c.FillRect(x0+i*binW, yBot-h, binW-1, h, col)
		}
	}
	c.DrawText(10, 129, "-250", fb.ColMuted, 1)
	c.DrawTextCentered(160, 129, "Z/C: Carrier | 4: Start/Stop", fb.ColMuted, 1)
	c.DrawText(284, 129, "+250", fb.ColMuted, 1)

	btnLbl, btnCol := "START", fb.ColEmerald
	if a.Ultra.TXActive {
		btnLbl, btnCol = "STOP", fb.ColRed
	}
	a.drawNavBarStyled(c, [5]string{btnLbl, "FREQ", "MODE", "", "HOME"}, [5]uint16{btnCol, 0, 0, 0, 0})
}

func (a *App) handleUltraHearKey(k input.KeyAction) {
	switch k {
	case input.KeyEnter, input.KeySpace, input.KeySoft4:
		a.Ultra.TXActive = !a.Ultra.TXActive
		if a.engine != nil {
			if a.Ultra.TXActive {
				a.engine.SetHeterodyneConfig(a.Ultra.HeteroLOHz, a.Ultra.HeteroGain)
				a.engine.SetUltraLabMode(audio.UltraModeHear)
				a.showToast(fmt.Sprintf("Heterodyne %.0fkHz ON", a.Ultra.HeteroLOHz/1000.0), fb.ColEmerald)
			} else {
				a.engine.SetUltraLabMode(audio.UltraModeScan)
				a.showToast("Heterodyne MUTED", fb.ColMuted)
			}
		}
	case input.KeyLeft:
		a.adjustHeteroLO(-1000)
	case input.KeyRight:
		a.adjustHeteroLO(1000)
	case input.KeyUp, input.KeySoft5:
		a.adjustHeteroGain(1)
	case input.KeyDown:
		a.adjustHeteroGain(-1)
	}
}

func (a *App) adjustHeteroLO(delta float64) {
	a.Ultra.HeteroLOHz = max(dsp.HeterodyneMinLOHz, min(dsp.HeterodyneMaxLOHz, a.Ultra.HeteroLOHz+delta))
	if a.engine != nil {
		a.engine.SetHeterodyneConfig(a.Ultra.HeteroLOHz, a.Ultra.HeteroGain)
	}
}

func (a *App) adjustHeteroGain(dir int) {
	steps := []float32{1, 2, 4, 8, 12, 16}
	idx := 0
	for i, g := range steps {
		if g >= a.Ultra.HeteroGain {
			idx = i
			break
		}
	}
	idx = (idx + len(steps) + dir) % len(steps)
	a.Ultra.HeteroGain = steps[idx]
	if a.engine != nil {
		a.engine.SetHeterodyneConfig(a.Ultra.HeteroLOHz, a.Ultra.HeteroGain)
	}
}

func (a *App) drawUltraHear(c *fb.Canvas) {
	f := a.frame
	sr := max(48000, f.SampleRate)
	fHi := float64(sr) / 2.0

	// Tunable Heterodyne LO Card (y = 35..63).
	c.FillRect(6, 35, 308, 28, fb.ColSurface)
	borderCol := fb.ColCyan
	if a.Ultra.TXActive {
		borderCol = fb.ColEmerald
	}
	c.DrawRect(6, 35, 308, 28, borderCol)
	c.DrawText(12, 40, fmt.Sprintf("LO: %4.1f kHz", a.Ultra.HeteroLOHz/1000.0), borderCol, 2)
	c.DrawText(180, 41, fmt.Sprintf("GAIN:%2.0fx", a.Ultra.HeteroGain), fb.ColAmber, 1)
	c.DrawText(246, 41, fmt.Sprintf("%4.0fdB", f.Heterodyne.OutRMSDBFS), fb.ColFg, 1)
	c.DrawText(180, 52, "Z/C:Tune  F/X:Gain", fb.ColMuted, 1)

	// 18-48 kHz Ultrasonic Spectrum with highlighted Heterodyne passband window (y = 66..139).
	c.FillRect(6, 66, 308, 73, fb.ColSurface)
	c.DrawRect(6, 66, 308, 73, fb.ColBorder)
	c.DrawText(10, 70, fmt.Sprintf("HEAR BAND: %.1f - %.1f kHz -> 0-4.5 kHz",
		max(18000, a.Ultra.HeteroLOHz-dsp.HeterodyneBandHalfHz)/1000.0,
		min(fHi, a.Ultra.HeteroLOHz+dsp.HeterodyneBandHalfHz)/1000.0), fb.ColEmerald, 1)

	const (
		x0   = 32
		binW = 4
		yBot = 124
		maxH = 40
	)
	span := max(1000.0, fHi-18000.0)
	winLoX := x0 + int(max(0, (a.Ultra.HeteroLOHz-dsp.HeterodyneBandHalfHz-18000.0)/span)*float64(dsp.DisplayBins*binW))
	winHiX := x0 + int(min(1, (a.Ultra.HeteroLOHz+dsp.HeterodyneBandHalfHz-18000.0)/span)*float64(dsp.DisplayBins*binW))
	if winHiX > winLoX {
		c.FillRect(winLoX, 82, winHiX-winLoX, maxH+2, fb.ColNavActive)
		c.DrawRect(winLoX, 82, winHiX-winLoX, maxH+2, fb.ColEmerald)
	}
	loX := x0 + int(max(0, min(1, (a.Ultra.HeteroLOHz-18000.0)/span))*float64(dsp.DisplayBins*binW))
	c.VLine(loX, 82, maxH+2, fb.ColAmber)

	for i := range dsp.DisplayBins {
		norm := max(float32(0), min(float32(1), (f.UltraCols[i]+90.0)/90.0))
		h := int(norm * maxH)
		if h > 0 {
			c.FillRect(x0+i*binW, yBot-h, binW-1, h, fb.WaterfallColor(norm))
		}
	}
	c.DrawText(10, 128, "18k", fb.ColMuted, 1)
	c.DrawTextCentered(160, 128, "Headphones recommended (anti-feedback)", fb.ColMuted, 1)
	c.DrawText(286, 128, fmt.Sprintf("%.0fk", fHi/1000.0), fb.ColMuted, 1)

	btnLbl, btnCol := "LISTEN", fb.ColEmerald
	if a.Ultra.TXActive {
		btnLbl, btnCol = "MUTE", fb.ColRed
	}
	a.drawNavBarStyled(c, [5]string{btnLbl, "GAIN+", "MODE", "", "HOME"}, [5]uint16{btnCol, 0, 0, 0, 0})
}
