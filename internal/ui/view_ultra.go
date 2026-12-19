package ui

import (
	"fmt"

	"audio-studio/internal/audio"
	"audio-studio/internal/dsp"
	"audio-studio/internal/fb"
	"audio-studio/internal/input"
)

func (a *App) stopUltraTX() {
	a.Ultra.TXActive = false
	if a.engine != nil {
		a.engine.SetUltraLabMode(audio.UltraModeScan)
	}
}

func (a *App) cycleUltraMode() {
	a.stopUltraTX()
	a.Ultra.Mode = (a.Ultra.Mode + 1) % 3
	if a.engine != nil {
		a.engine.SetDopplerCarrierHz(dsp.DopplerCarriers[a.Ultra.CarrierIdx])
		a.engine.SetHeterodyneConfig(a.Ultra.HeteroLOHz, a.Ultra.HeteroGain)
	}
}

func (a *App) handleUltraKey(k input.KeyAction) {
	if k == input.KeyTab || k == input.KeySoft6 {
		a.cycleUltraMode()
		return
	}
	if k == input.KeySoft8 {
		a.stopUltraTX()
		a.SetTab(TabHome)
		return
	}
	switch a.Ultra.Mode {
	case audio.UltraModeDoppler:
		a.handleUltraDopplerKey(k)
		return
	case audio.UltraModeHear:
		a.handleUltraHearKey(k)
		return
	}

	switch k {
	case input.KeySoft4:
		nextRate := 96000
		if a.Set.Settings.SampleRate >= 96000 {
			nextRate = 48000
		}
		a.setSampleRate(nextRate)
		a.showToast(fmt.Sprintf("Capture: %d kHz", nextRate/1000), fb.ColMagenta)
	case input.KeySoft5:
		a.Ultra.DTMFHistory = ""
		for i := range a.Ultra.UltraPeaks {
			a.Ultra.UltraPeaks[i] = float32(dsp.DBFloor)
		}
		a.showToast("Cleared DTMF & peaks", fb.ColCyan)
	case input.KeySoft7:
		a.SetTab(TabSpectrum)
	}
}

func (a *App) drawUltraSubTabs(c *fb.Canvas) {
	tabs := [3]struct {
		mode  audio.UltraLabMode
		label string
		col   uint16
	}{
		{audio.UltraModeScan, "SCAN (18-48k)", fb.ColMagenta},
		{audio.UltraModeDoppler, "DOPPLER RADAR", fb.ColEmerald},
		{audio.UltraModeHear, "US HEAR (HET)", fb.ColCyan},
	}
	const w = 100
	for i, tb := range tabs {
		x := 6 + i*104
		bg, bdr, txt := fb.ColSurface, fb.ColBorder, fb.ColMuted
		if a.Ultra.Mode == tb.mode {
			bg, bdr, txt = fb.ColNavActive, tb.col, tb.col
		}
		c.FillRect(x, 20, w, 13, bg)
		c.DrawRect(x, 20, w, 13, bdr)
		c.DrawTextCentered(x+w/2, 23, tb.label, txt, 1)
	}
}

func (a *App) drawUltra(c *fb.Canvas) {
	a.drawUltraSubTabs(c)
	switch a.Ultra.Mode {
	case audio.UltraModeDoppler:
		a.drawUltraDoppler(c)
		return
	case audio.UltraModeHear:
		a.drawUltraHear(c)
		return
	}

	f := a.frame
	sr := f.SampleRate
	if sr <= 0 {
		sr = a.Set.Settings.SampleRate
	}
	fHi := float64(sr) / 2.0

	// Ultrasonic 18-48 kHz Band Plot (y = 35..80).
	c.FillRect(6, 35, 308, 45, fb.ColSurface)
	c.DrawRect(6, 35, 308, 45, fb.ColMagenta)
	bandLbl := fmt.Sprintf("ULTRASONIC: 18-%.0fkHz", fHi/1000.0)
	if !f.UltrasonicOK {
		bandLbl = "48kHz LIMIT (18-24k) - USE 96k!"
	}
	c.DrawText(10, 38, bandLbl, fb.ColMagenta, 1)

	const (
		x0   = 32
		binW = 4
		yBot = 76
		maxH = 27
	)
	for i := range dsp.DisplayBins {
		norm := max(float32(0), min(float32(1), (f.UltraCols[i]+90.0)/90.0))
		h := int(norm * maxH)
		if h > 0 {
			c.FillRect(x0+i*binW, yBot-h, binW-1, h, fb.WaterfallColor(norm))
		}
		pNorm := max(float32(0), min(float32(1), (a.Ultra.UltraPeaks[i]+90.0)/90.0))
		py := yBot - int(pNorm*maxH)
		c.FillRect(x0+i*binW, py, binW-1, 1, fb.ColAmber)
	}

	// Deterministic Signal Decoders Card (y = 83..139).
	c.FillRect(6, 83, 308, 56, fb.ColSurface)
	c.DrawRect(6, 83, 308, 56, fb.ColBorder)

	usTxt, usCol := "US CARRIER : Quiet", fb.ColMuted
	if f.Signals.UltrasonicActive {
		usTxt = fmt.Sprintf("US CARRIER : %s @ %s (%.0fdB)",
			truncate(f.Signals.UltrasonicKind, 15), fmtFreq(f.Signals.UltrasonicFreqHz), f.Signals.UltrasonicPeakDB)
		usCol = fb.ColMagenta
	}
	c.DrawText(12, 87, truncate(usTxt, 48), usCol, 1)

	humTxt, humCol := "MAINS HUM  : None (50/60 Hz clean)", fb.ColEmerald
	if f.Signals.MainsHumHz > 0 {
		humTxt = fmt.Sprintf("MAINS HUM  : %.0f Hz detected (%.0fdB)", f.Signals.MainsHumHz, f.Signals.MainsHumDB)
		humCol = fb.ColAmber
	}
	c.DrawText(12, 100, humTxt, humCol, 1)

	alTxt, alCol := "ALARM T3/4 : Clear", fb.ColEmerald
	if f.Signals.AlarmDetected {
		alTxt = "ALARM T3/4 : ACTIVE " + f.Signals.AlarmKind
		alCol = fb.ColRed
	}
	c.DrawText(12, 113, alTxt, alCol, 1)

	dtmf := a.Ultra.DTMFHistory
	if dtmf == "" {
		dtmf = "(listening 697-1633 Hz)"
	}
	c.DrawText(12, 126, "DTMF STREAM: "+truncate(dtmf, 33), fb.ColCyan, 1)

	rateLbl := "96kUS"
	if a.Set.Settings.SampleRate >= 96000 {
		rateLbl = "48kHz"
	}
	a.drawNavBar(c, [5]string{rateLbl, "CLEAR", "MODE", "SPEC", "HOME"})
}
