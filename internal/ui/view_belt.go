package ui

import (
	"fmt"
	"math"

	"audio-studio/internal/dsp"
	"audio-studio/internal/fb"
	"audio-studio/internal/input"
)

func (a *App) handleBeltKey(k input.KeyAction) {
	switch k {
	case input.KeyLeft:
		a.Belt.TargetHz = max(50, a.Belt.TargetHz-1)
		if a.engine != nil {
			a.engine.SetBeltTarget(a.Belt.TargetHz)
		}
	case input.KeyRight:
		a.Belt.TargetHz = min(300, a.Belt.TargetHz+1)
		if a.engine != nil {
			a.engine.SetBeltTarget(a.Belt.TargetHz)
		}
	case input.KeyUp:
		a.Belt.TargetHz = min(300, a.Belt.TargetHz+5)
		if a.engine != nil {
			a.engine.SetBeltTarget(a.Belt.TargetHz)
		}
	case input.KeyDown:
		a.Belt.TargetHz = max(50, a.Belt.TargetHz-5)
		if a.engine != nil {
			a.engine.SetBeltTarget(a.Belt.TargetHz)
		}
	case input.KeySoft4:
		a.Belt.PresetIdx = (a.Belt.PresetIdx + 1) % len(dsp.BeltPresets)
		p := dsp.BeltPresets[a.Belt.PresetIdx]
		a.Belt.TargetHz = p.TargetHz
		if a.engine != nil {
			a.engine.SetBeltTarget(p.TargetHz)
		}
		a.showToast(fmt.Sprintf("%s (%.0f Hz)", p.Name, p.TargetHz), fb.ColCyan)
	case input.KeyEnter, input.KeySoft5:
		// Save current locked/median Hz to active Belt (A or B) and switch slot for CoreXY matching.
		cur := a.beltDisplayHz()
		if cur > 0 {
			if !a.Belt.SlotB {
				a.Belt.BeltAHz = cur
				a.Belt.SlotB = true
				a.showToast(fmt.Sprintf("Saved Belt A: %.1fHz -> Pluck B", cur), fb.ColEmerald)
			} else {
				a.Belt.BeltBHz = cur
				a.Belt.SlotB = false
				a.showToast(fmt.Sprintf("Saved Belt B: %.1fHz (d=%.1fHz)", cur, math.Abs(float64(a.Belt.BeltAHz-cur))), fb.ColMagenta)
			}
			if a.engine != nil {
				a.engine.ResetBeltPlucks()
			}
		} else {
			a.Belt.SlotB = !a.Belt.SlotB
			slot := "A"
			if a.Belt.SlotB {
				slot = "B"
			}
			a.showToast("Active slot: Belt "+slot, fb.ColCyan)
		}
	case input.KeySoft6:
		a.Belt.LiveOnly = !a.Belt.LiveOnly
		if a.Belt.LiveOnly {
			a.showToast("Mode: LIVE continuous Hz", fb.ColAmber)
		} else {
			a.showToast("Mode: PLUCK peak-hold", fb.ColCyan)
		}
	case input.KeySoft7, input.KeyDel:
		if a.engine != nil {
			a.engine.ResetBeltPlucks()
		}
		a.Belt.BeltAHz = 0
		a.Belt.BeltBHz = 0
		a.Belt.SlotB = false
		a.showToast("Belt plucks cleared", fb.ColMuted)
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) beltDisplayHz() float32 {
	b := a.frame.Belt
	if a.Belt.LiveOnly {
		return b.LiveHz
	}
	if b.LockedHz > 0 {
		return b.LockedHz
	}
	return b.LiveHz
}

func (a *App) drawBelt(c *fb.Canvas) {
	b := a.frame.Belt
	hz := a.beltDisplayHz()
	db := b.LockedDB
	if a.Belt.LiveOnly || b.LockedHz <= 0 {
		db = b.LiveDB
	}

	advCol := fb.ColMuted
	switch b.Advice {
	case "OK":
		advCol = fb.ColEmerald
	case "TIGHTEN":
		advCol = fb.ColAmber
	case "LOOSEN":
		advCol = fb.ColRed
	}
	if a.Belt.LiveOnly && !b.LiveActive {
		advCol = fb.ColMuted
	}

	// Primary Digital Frequency Readout Card (y = 20..65).
	c.FillRect(6, 20, 308, 45, fb.ColSurface)
	c.DrawRect(6, 20, 308, 45, advCol)

	hzText := "---.- Hz"
	if hz > 0 {
		hzText = fmt.Sprintf("%5.1f Hz", hz)
	}
	c.DrawText(12, 25, hzText, fb.ColCyan, 2)

	// Action pill (TIGHTEN / OK / LOOSEN / PLUCK).
	pillTxt := b.Advice
	if pillTxt == "" {
		pillTxt = "PLUCK"
	}
	c.FillRect(166, 24, 72, 16, fb.ColSurfaceAlt)
	c.DrawRect(166, 24, 72, 16, advCol)
	c.DrawTextCentered(202, 29, pillTxt, advCol, 1)

	// Sound strength dB right of action pill.
	c.DrawText(244, 29, fmt.Sprintf("%4.0fdB", db), fb.ColFg, 1)

	// Sub-telemetry: Target, Delta, 5-Pluck Median.
	slotName := "BELT-A"
	if a.Belt.SlotB {
		slotName = "BELT-B"
	}
	deltaStr := "--"
	if hz > 0 {
		deltaStr = fmt.Sprintf("%+.1fHz", hz-a.Belt.TargetHz)
	}
	medStr := "--"
	if b.MedianHz > 0 {
		medStr = fmt.Sprintf("%.1fHz(%d)", b.MedianHz, b.PluckCount)
	}
	c.DrawText(12, 46, fmt.Sprintf("%s TGT:%.0fHz (%s) MED:%s", slotName, a.Belt.TargetHz, deltaStr, medStr), fb.ColFg, 1)
	c.DrawText(12, 55, "Z/C:Target +-1Hz  Enter:Save A/B  50-340Hz", fb.ColMuted, 1)

	// High-Res 30-500 Hz Live Bar Graph (y = 68..118) with Target & Peak markers.
	const (
		x0   = 32
		binW = 4
		yTop = 68
		boxH = 48
		yBot = yTop + boxH - 2
	)
	c.FillRect(x0-2, yTop, dsp.DisplayBins*binW+4, boxH, fb.ColSurface)
	c.DrawRect(x0-2, yTop, dsp.DisplayBins*binW+4, boxH, fb.ColBorder)
	for i := range dsp.DisplayBins {
		norm := max(float32(0), min(float32(1), (a.frame.LowBandCols[i]+90.0)/90.0))
		h := int(norm * float32(boxH-6))
		if h > 0 {
			c.FillRect(x0+i*binW, yBot-h, binW-1, h, fb.WaterfallColor(norm))
		}
	}
	// Target frequency cyan line.
	tgtCol := int(math.Round(float64(a.Belt.TargetHz-dsp.LowBandMinHz) / (dsp.LowBandMaxHz - dsp.LowBandMinHz) * float64(dsp.DisplayBins-1)))
	tgtCol = max(0, min(dsp.DisplayBins-1, tgtCol))
	c.VLine(x0+tgtCol*binW+1, yTop+1, boxH-2, fb.ColMagenta)
	// Detected peak frequency emerald line.
	if hz >= dsp.LowBandMinHz && hz <= dsp.LowBandMaxHz {
		pkCol := int(math.Round(float64(hz-dsp.LowBandMinHz) / (dsp.LowBandMaxHz - dsp.LowBandMinHz) * float64(dsp.DisplayBins-1)))
		pkCol = max(0, min(dsp.DisplayBins-1, pkCol))
		c.VLine(x0+pkCol*binW+1, yTop+1, boxH-2, fb.ColEmerald)
	}

	// CoreXY Belt A vs Belt B Comparison Bar (y = 119..138).
	c.FillRect(6, 119, 308, 19, fb.ColSurface)
	c.DrawRect(6, 119, 308, 19, fb.ColBorder)
	aStr, bStr, diffStr := "--", "--", "--"
	diffCol := fb.ColMuted
	if a.Belt.BeltAHz > 0 {
		aStr = fmt.Sprintf("%.1fHz", a.Belt.BeltAHz)
	}
	if a.Belt.BeltBHz > 0 {
		bStr = fmt.Sprintf("%.1fHz", a.Belt.BeltBHz)
	}
	if a.Belt.BeltAHz > 0 && a.Belt.BeltBHz > 0 {
		d := math.Abs(float64(a.Belt.BeltAHz - a.Belt.BeltBHz))
		if d <= 2.5 {
			diffStr = fmt.Sprintf("%.1fHz MATCH", d)
			diffCol = fb.ColEmerald
		} else {
			diffStr = fmt.Sprintf("%.1fHz UNEVEN", d)
			diffCol = fb.ColAmber
		}
	}
	c.DrawText(12, 125, fmt.Sprintf("A:%-7s  B:%-7s  DIFF:", aStr, bStr), fb.ColFg, 1)
	c.DrawText(190, 125, diffStr, diffCol, 1)

	modeLbl := "HOLD"
	if a.Belt.LiveOnly {
		modeLbl = "LIVE"
	}
	a.drawNavBar(c, [5]string{"PRST", "A/B", modeLbl, "CLR", "MENU"})
}
