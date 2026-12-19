package ui

import (
	"context"
	"sync"
	"time"

	"audio-studio/internal/audio"
	"audio-studio/internal/config"
	"audio-studio/internal/dsp"
	"audio-studio/internal/fb"
	"audio-studio/internal/input"
)

const frameInterval = 55 * time.Millisecond

// App coordinates the 320x170 CardputerZero Audio Studio UI state machine and render loop.
type App struct {
	engine *audio.Engine
	canvas *fb.Canvas
	keys   input.Reader

	Chrome  ChromeState
	Home    HomeState
	Listen  ListenState
	Spec    SpecState
	Belt    BeltState
	Anomaly AnomalyState
	Scope   ScopeState
	Ultra   UltraState
	Match   MatchState
	Gen     GenState
	Set     SettingsState
	Saved   SavedState

	frame      audio.AcousticFrame
	playMu     sync.Mutex
	playCancel context.CancelFunc
	quit       bool
}

// NewApp constructs an Audio Studio UI coordinator with injected engine, canvas, input, and settings.
func NewApp(engine *audio.Engine, canvas *fb.Canvas, keys input.Reader, cfg config.Settings, cfgPath string) *App {
	cfg.Sanitize()
	sim := engine != nil && engine.Transport() != nil && engine.Transport().IsSim()
	devLabel := "ES8389"
	if sim {
		devLabel = "SIM"
	}
	a := &App{
		engine: engine,
		canvas: canvas,
		keys:   keys,
		Chrome: ChromeState{
			Tab:         TabHome,
			SimMode:     sim,
			DeviceLabel: devLabel,
		},
		Spec: SpecState{
			Scale:     dsp.ScaleLogRTA,
			PeakMode:  PeakDecay,
			CursorCol: dsp.DisplayBins / 4,
		},
		Belt: BeltState{
			TargetHz: dsp.BeltPresets[0].TargetHz,
		},
		Scope: ScopeState{GainX: 1},
		Ultra: UltraState{
			CarrierIdx: 1, // 19.5 kHz peak SNR on CardputerZero ES8389
			HeteroLOHz: dsp.HeterodyneDefaultLOHz,
			HeteroGain: 4.0,
		},
		Gen: GenState{
			Wave:     dsp.WaveSine,
			FreqHz:   440,
			LevelPct: 35,
		},
		Set: SettingsState{
			Settings:   cfg,
			ConfigPath: cfgPath,
		},
		frame: audio.DefaultEmptyFrame(cfg.SampleRate),
	}
	for i := range a.Spec.Peaks {
		a.Spec.Peaks[i] = float32(dsp.DBFloor)
		a.Ultra.UltraPeaks[i] = float32(dsp.DBFloor)
	}
	a.reloadProfiles()
	a.reloadSaved()
	return a
}

// Run executes the non-blocking 55 ms UI loop until context cancellation or user exit.
func (a *App) Run(ctx context.Context) error {
	defer a.stopPlayback()
	ticker := time.NewTicker(frameInterval)
	defer ticker.Stop()

	var keyCh <-chan input.KeyAction
	var evCh <-chan input.KeyEvent
	if a.keys != nil {
		if er, ok := a.keys.(input.EventReader); ok {
			evCh = er.KeyEvents()
		} else {
			keyCh = a.keys.Events()
		}
	}
	var frameCh <-chan audio.AcousticFrame
	var seqDoneCh <-chan string
	if a.engine != nil {
		frameCh = a.engine.Frames()
		seqDoneCh = a.engine.SequenceCompleted()
	}

	a.Render(a.canvas)
	_ = a.canvas.Flush()

	for !a.quit {
		select {
		case <-ctx.Done():
			return nil
		case f, ok := <-frameCh:
			if ok {
				a.ApplyFrame(f)
			}
		case seqName, ok := <-seqDoneCh:
			if ok && seqName != "" {
				a.reloadProfiles()
				a.selectProfileByName(seqName)
				if a.Chrome.Tab == TabMatch {
					a.Match.CfgCursor = 1
					a.Match.SubView = MatchConfig
				}
				a.showToast("Pattern saved! Press 4 FILES", fb.ColEmerald)
			}
		case ev, ok := <-evCh:
			if ok {
				a.HandleEvent(ctx, ev)
				a.Render(a.canvas)
				_ = a.canvas.Flush()
			}
		case k, ok := <-keyCh:
			if ok {
				a.HandleKey(ctx, k)
				a.Render(a.canvas)
				_ = a.canvas.Flush()
			}
		case <-ticker.C:
			if a.Chrome.ToastTicks > 0 {
				a.Chrome.ToastTicks--
			}
			a.Render(a.canvas)
			_ = a.canvas.Flush()
		}
	}
	return nil
}

// SetTab switches the active screen, cleanly halting playback or delete confirmations.
func (a *App) SetTab(t Tab) {
	a.stopPlayback()
	a.Chrome.ExitConfirm = false
	a.Saved.ConfirmDelete = false
	clear(a.Saved.Selected)
	a.Saved.PlayerOpen = false
	a.Saved.Playing = false
	a.Saved.Analyzed = nil
	a.Match.ConfirmDelete = false
	a.Match.SubView = MatchList
	a.Match.LogDetail = false
	a.Match.ConfirmClearLogs = false
	if a.Chrome.Tab == TabUltra && t != TabUltra {
		a.stopUltraTX()
	}
	a.Chrome.Tab = t
	if a.engine != nil {
		a.engine.SetTriggerScreenActive(t == TabMatch)
	}
	switch t {
	case TabSpectrum:
		a.resetSpectrumPeaks()
	case TabSaved:
		a.reloadSaved()
	case TabMatch:
		a.reloadProfiles()
		a.reloadTriggerLogs()
	case TabUltra:
		if a.Set.Settings.SampleRate < 96000 {
			a.setSampleRate(96000)
		}
	}
}

// ShouldQuit reports whether the user confirmed exit.
func (a *App) ShouldQuit() bool { return a.quit }

// HandleEvent processes a full keyboard event (supporting QWERTY path editing on CardputerZero).
func (a *App) HandleEvent(ctx context.Context, ev input.KeyEvent) {
	if a.Chrome.Tab == TabMatch && a.Match.SubView == MatchEditPath && !a.Chrome.HelpOpen && !a.Chrome.ExitConfirm {
		a.handleMatchPathEditEvent(ev)
		return
	}
	if ev.Action != input.KeyNone {
		a.HandleKey(ctx, ev.Action)
	}
}

// HandleKey processes one CardputerZero KeyAction cleanly.
func (a *App) HandleKey(ctx context.Context, k input.KeyAction) {
	if k == input.KeyQuit {
		a.quit = true
		return
	}
	if a.Chrome.HelpOpen {
		a.handleHelpKey(k)
		return
	}
	if k == input.KeyH {
		a.Chrome.HelpPage = 0
		a.Chrome.HelpOpen = true
		return
	}
	if k == input.KeyR && a.Chrome.SimMode {
		a.cycleSimScene()
		return
	}
	if a.Chrome.ExitConfirm {
		if k == input.KeyEnter || k == input.KeyBack {
			a.quit = true
		} else {
			a.Chrome.ExitConfirm = false
		}
		return
	}
	if k == input.KeyBack {
		a.handleBackKey()
		return
	}
	a.dispatchTabKey(ctx, k)
}

func (a *App) handleBackKey() {
	if a.Chrome.Tab == TabSaved && a.handleSavedBack() {
		return
	}
	if a.Chrome.Tab == TabMatch && a.handleMatchBack() {
		return
	}
	if a.Chrome.Tab == TabHome {
		a.Chrome.ExitConfirm = true
		return
	}
	a.SetTab(TabHome)
}

func (a *App) dispatchTabKey(ctx context.Context, k input.KeyAction) {
	switch a.Chrome.Tab {
	case TabHome:
		a.handleHomeKey(k)
	case TabListen:
		a.handleListenKey(ctx, k)
	case TabSpectrum:
		a.handleSpectrumKey(k)
	case TabAnomaly:
		a.handleAnomalyKey(k)
	case TabSaved:
		a.handleSavedKey(ctx, k)
	case TabSettings:
		a.handleSettingsKey(k)
	case TabBelt:
		a.handleBeltKey(k)
	case TabScope:
		a.handleScopeKey(k)
	case TabUltra:
		a.handleUltraKey(k)
	case TabMatch:
		a.handleMatchKey(ctx, k)
	case TabGen:
		a.handleGenKey(ctx, k)
	}
}

// Render draws the active screen onto canvas c.
func (a *App) Render(c *fb.Canvas) {
	c.Clear(fb.ColBg)
	a.drawHeader(c)
	switch a.Chrome.Tab {
	case TabHome:
		a.drawHome(c)
	case TabListen:
		a.drawListen(c)
	case TabSpectrum:
		a.drawSpectrum(c)
	case TabAnomaly:
		a.drawAnomaly(c)
	case TabSaved:
		a.drawSaved(c)
	case TabSettings:
		a.drawSettings(c)
	case TabBelt:
		a.drawBelt(c)
	case TabScope:
		a.drawScope(c)
	case TabUltra:
		a.drawUltra(c)
	case TabMatch:
		a.drawMatch(c)
	case TabGen:
		a.drawGen(c)
	}
	if a.Chrome.ExitConfirm {
		drawConfirmBanner(c, "Exit Audio Studio? [Enter/Esc=YES]")
	}
	a.drawToast(c)
	if a.Chrome.HelpOpen {
		a.drawHelpModal(c)
	}
}

