package ui

import (
	"context"

	"audio-studio/internal/audio"
	"audio-studio/internal/config"
	"audio-studio/internal/dsp"
	"audio-studio/internal/fb"
	"audio-studio/internal/trigger"
)

const (
	peakHoldFrames  = 10
	peakDecayStepDB = float32(1.2)
)

// ApplyFrame ingests one live AcousticFrame from the background audio engine.
func (a *App) ApplyFrame(f audio.AcousticFrame) {
	a.frame = f
	if !a.Spec.Frozen {
		srcCols := f.SpectrumCols
		if a.Spec.LowBandZoom {
			srcCols = f.LowBandCols
		}
		a.Spec.Waterfall[a.Spec.WFHead] = srcCols
		a.Spec.WFHead = (a.Spec.WFHead + 1) % WaterfallRows
		if a.Spec.WFFilled < WaterfallRows {
			a.Spec.WFFilled++
		}
		a.updateSpectrumPeaks(srcCols)
	}
	for i, v := range f.UltraCols {
		if v > a.Ultra.UltraPeaks[i] {
			a.Ultra.UltraPeaks[i] = v
		} else {
			a.Ultra.UltraPeaks[i] = a.Ultra.UltraPeaks[i]*0.96 + v*0.04
		}
	}
	if f.Signals.DTMFDigit != "" {
		if f.Signals.DTMFDigit != a.Ultra.LastDTMF || a.Ultra.DTMFHold <= 0 {
			a.Ultra.DTMFHistory += f.Signals.DTMFDigit
			if len(a.Ultra.DTMFHistory) > 20 {
				a.Ultra.DTMFHistory = a.Ultra.DTMFHistory[len(a.Ultra.DTMFHistory)-20:]
			}
		}
		a.Ultra.LastDTMF = f.Signals.DTMFDigit
		a.Ultra.DTMFHold = 6
	} else if a.Ultra.DTMFHold > 0 {
		a.Ultra.DTMFHold--
		if a.Ultra.DTMFHold == 0 {
			a.Ultra.LastDTMF = ""
		}
	}
	if f.TriggerSeq > a.Match.LastTriggerSeq && f.LastTrigger != nil {
		a.Match.LastTriggerSeq = f.TriggerSeq
		a.reloadTriggerLogs()
		ev := f.LastTrigger
		if ev.Status == trigger.StatusOK {
			a.showToast("TRIG OK: "+truncate(ev.ProfileName, 18), fb.ColEmerald)
		} else {
			a.showToast("TRIG "+ev.Status+": "+truncate(ev.ProfileName, 14), fb.ColRed)
		}
	}
}

func (a *App) updateSpectrumPeaks(srcCols [dsp.DisplayBins]float32) {
	for i, v := range srcCols {
		switch a.Spec.PeakMode {
		case PeakOff:
			a.Spec.Peaks[i] = v
			a.Spec.PeakAge[i] = 0
		case PeakHold:
			if v > a.Spec.Peaks[i] {
				a.Spec.Peaks[i] = v
			}
		default: // PeakDecay: instant attack, ~0.55s hold, then smooth dB decay
			if v >= a.Spec.Peaks[i] {
				a.Spec.Peaks[i] = v
				a.Spec.PeakAge[i] = peakHoldFrames
			} else if a.Spec.PeakAge[i] > 0 {
				a.Spec.PeakAge[i]--
			} else {
				a.Spec.Peaks[i] = max(v, a.Spec.Peaks[i]-peakDecayStepDB)
			}
		}
	}
}

func (a *App) showToast(text string, col uint16) {
	a.Chrome.ToastText = text
	a.Chrome.ToastCol = col
	a.Chrome.ToastTicks = ToastSecs
}

func (a *App) stopPlayback() {
	a.playMu.Lock()
	cancel := a.playCancel
	a.playCancel = nil
	a.Listen.Playing = false
	a.Gen.Playing = false
	a.Saved.Playing = false
	a.playMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) startPlayback(parent context.Context, fn func(context.Context) error, doneMsg string) {
	a.stopPlayback()
	pctx, cancel := context.WithCancel(parent)
	a.playMu.Lock()
	a.playCancel = cancel
	a.playMu.Unlock()
	go func() {
		defer cancel()
		err := fn(pctx)
		a.playMu.Lock()
		if a.playCancel != nil {
			a.playCancel = nil
			a.Listen.Playing = false
			a.Gen.Playing = false
			a.Saved.Playing = false
		}
		a.playMu.Unlock()
		if err != nil && pctx.Err() == nil {
			a.showToast("Playback error", fb.ColRed)
		} else if doneMsg != "" && pctx.Err() == nil {
			a.showToast(doneMsg, fb.ColEmerald)
		}
	}()
}

func (a *App) isSavedPlaying() bool {
	a.playMu.Lock()
	defer a.playMu.Unlock()
	return a.Saved.Playing
}

func (a *App) setSampleRate(sr int) {
	a.Set.Settings.SampleRate = sr
	a.persistSettings()
	for i := range a.frame.SpectrumCols {
		a.frame.SpectrumCols[i] = float32(dsp.DBFloor)
		a.frame.LowBandCols[i] = float32(dsp.DBFloor)
		a.frame.UltraCols[i] = float32(dsp.DBFloor)
	}
	if a.engine != nil {
		a.engine.ApplySettings(a.Set.Settings)
	}
}

func (a *App) persistSettings() {
	if a.Set.ConfigPath != "" {
		_ = config.Save(a.Set.ConfigPath, a.Set.Settings)
	}
}

func (a *App) cycleSimScene() {
	if a.engine == nil {
		return
	}
	st, ok := a.engine.Transport().(*audio.SimTransport)
	if !ok {
		return
	}
	next := (st.Scene() + 1) % 8
	st.SetScene(next)
	a.showToast("SIM Scene: "+next.String(), fb.ColAmber)
}

func (a *App) reloadSaved() {
	if a.engine == nil || a.engine.Library() == nil {
		return
	}
	items, _ := a.engine.Library().List()
	a.Saved.Items = items
	if a.Saved.Cursor >= len(items) && len(items) > 0 {
		a.Saved.Cursor = len(items) - 1
	}
}

func (a *App) reloadProfiles() {
	if a.engine == nil || a.engine.Profiles() == nil {
		return
	}
	a.Match.Profiles = a.engine.Profiles().List()
	if a.Match.Cursor >= len(a.Match.Profiles) && len(a.Match.Profiles) > 0 {
		a.Match.Cursor = len(a.Match.Profiles) - 1
	}
}

func (a *App) selectProfileByName(name string) {
	for i, p := range a.Match.Profiles {
		if p.Name == name {
			a.Match.Cursor = i
			return
		}
	}
}

func (a *App) reloadTriggerLogs() {
	if a.engine == nil || a.engine.Triggers() == nil {
		a.Match.Logs = nil
		return
	}
	a.Match.Logs = a.engine.Triggers().Logs().List(trigger.MaxLogEntries, "")
	if a.Match.LogCursor >= len(a.Match.Logs) && len(a.Match.Logs) > 0 {
		a.Match.LogCursor = len(a.Match.Logs) - 1
	}
}
