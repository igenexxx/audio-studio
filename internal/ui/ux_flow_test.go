package ui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"audio-studio/internal/audio"
	"audio-studio/internal/audioml"
	"audio-studio/internal/config"
	"audio-studio/internal/dsp"
	"audio-studio/internal/fb"
	"audio-studio/internal/input"
	"audio-studio/internal/trigger"
	"audio-studio/internal/wavfile"
)

func TestUXSimpleExpertNavigationAndRenderAllTabs(t *testing.T) {
	models, err := audioml.LoadModels("")
	if err != nil {
		t.Fatalf("LoadModels: %v", err)
	}
	dir := t.TempDir()
	lib := wavfile.NewLibrary(filepath.Join(dir, "rec"))
	profs := audioml.NewSoundProfileIndex(filepath.Join(dir, "profiles.json"))
	tr := audio.NewSimTransport(true)
	cfg := config.DefaultSettings()

	eng := audio.NewEngine(tr, models, profs, lib, cfg)
	canvas, err := fb.NewCanvas("")
	if err != nil {
		t.Fatal(err)
	}
	app := NewApp(eng, canvas, nil, cfg, filepath.Join(dir, "config.json"))
	ctx := context.Background()

	// Default Simple Mode MUST show exactly 5 non-scrolling items.
	if got := len(app.visibleHomeItems()); got != 5 {
		t.Fatalf("Simple Mode home items=%d, want 5", got)
	}
	// Toggle Expert Mode via Softkey 5 -> 10 items (including Belt Tuner).
	app.HandleKey(ctx, input.KeySoft5)
	if !app.Set.Settings.ExpertMode || len(app.visibleHomeItems()) != 10 {
		t.Fatalf("Expert Mode toggle failed: expert=%v items=%d", app.Set.Settings.ExpertMode, len(app.visibleHomeItems()))
	}

	// Render every single tab + Help modal + Exit Confirm with zero panics.
	tabs := []Tab{TabHome, TabListen, TabSpectrum, TabAnomaly, TabSaved, TabSettings, TabBelt, TabScope, TabUltra, TabMatch, TabGen}
	for _, tab := range tabs {
		app.SetTab(tab)
		app.Render(canvas)
	}

	// Verify Spectrum Waterfall 7 FREZ auto-snaps cursor to peak bar & Z/C still moves cursor while frozen.
	app.SetTab(TabSpectrum)
	var synthFrame audio.AcousticFrame
	for i := range synthFrame.SpectrumCols {
		synthFrame.SpectrumCols[i] = -80
	}
	synthFrame.SpectrumCols[29] = -14
	app.ApplyFrame(synthFrame)
	app.Spec.CursorCol = 2
	app.HandleKey(ctx, input.KeySoft7) // Freeze -> auto-snap to peak bar 29!
	if !app.Spec.Frozen || app.Spec.CursorCol != 29 {
		t.Fatalf("Freeze auto-snap failed: frozen=%v cursor=%d want 29", app.Spec.Frozen, app.Spec.CursorCol)
	}
	app.HandleKey(ctx, input.KeyRight)
	if app.Spec.CursorCol != 30 {
		t.Fatalf("Cursor must move while frozen: got %d want 30", app.Spec.CursorCol)
	}

	// Verify Belt Tuner target adjustment & A/B slot saving.
	app.SetTab(TabBelt)
	synthFrame.Belt.LockedHz = 110.4
	synthFrame.Belt.LockedDB = -22
	synthFrame.Belt.Advice = "OK"
	app.ApplyFrame(synthFrame)
	app.HandleKey(ctx, input.KeyRight) // 110 -> 111 Hz
	if app.Belt.TargetHz != 111 {
		t.Fatalf("Belt target adjust failed: got %.1f want 111", app.Belt.TargetHz)
	}
	app.HandleKey(ctx, input.KeySoft5) // Save Belt A -> switches to Slot B
	if app.Belt.BeltAHz != 110.4 || !app.Belt.SlotB {
		t.Fatalf("Belt A save failed: A=%.1f slotB=%v", app.Belt.BeltAHz, app.Belt.SlotB)
	}
	app.Render(canvas)

	// Esc from sub-screen returns to Home; Esc on Home opens ExitConfirm; Enter confirms quit.
	app.SetTab(TabListen)
	app.HandleKey(ctx, input.KeyBack)
	if app.Chrome.Tab != TabHome {
		t.Fatalf("Esc from Listen got tab=%v, want TabHome", app.Chrome.Tab)
	}
	app.HandleKey(ctx, input.KeyBack)
	if !app.Chrome.ExitConfirm || app.ShouldQuit() {
		t.Fatal("First Esc on Home must show ExitConfirm without quitting immediately")
	}
	app.Render(canvas)
	app.HandleKey(ctx, input.KeyEnter)
	if !app.ShouldQuit() {
		t.Fatal("Enter on ExitConfirm must quit")
	}
}

func TestSoundMatchTriggerConfigPathEditAndLogsUX(t *testing.T) {
	models, err := audioml.LoadModels("")
	if err != nil {
		t.Fatalf("LoadModels: %v", err)
	}
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "qfzx4.sh")
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	lib := wavfile.NewLibrary(filepath.Join(dir, "rec"))
	profs := audioml.NewSoundProfileIndex(filepath.Join(dir, "profiles.json"))
	var emb [audioml.SoundNetEmbedDim]float32
	emb[0] = 1
	if err := profs.Enroll("Doorbell", "Doorbell_Chime", emb); err != nil {
		t.Fatal(err)
	}
	logStore := trigger.NewLogStore(filepath.Join(dir, "trigger_log.jsonl"), 50)
	disp := trigger.NewDispatcher(trigger.NewOSExecutor(), logStore)

	tr := audio.NewSimTransport(true)
	cfg := config.DefaultSettings()
	eng := audio.NewEngine(tr, models, profs, lib, cfg)
	eng.SetTriggerDispatcher(disp)

	canvas, err := fb.NewCanvas("")
	if err != nil {
		t.Fatal(err)
	}
	app := NewApp(eng, canvas, nil, cfg, filepath.Join(dir, "config.json"))
	ctx := context.Background()

	// Triggers MUST be disarmed outside TabMatch and armed ONLY on TabMatch.
	if eng.TriggerScreenActive() {
		t.Fatal("triggers must be disarmed on Home")
	}
	app.SetTab(TabMatch)
	if !eng.TriggerScreenActive() {
		t.Fatal("triggers must be armed on TabMatch")
	}
	app.Render(canvas)

	// Open Trigger Config (5 TRIG) -> Open Direct Path Editor (5 TYPE).
	app.HandleKey(ctx, input.KeySoft5)
	if app.Match.SubView != MatchConfig {
		t.Fatalf("SubView=%v, want MatchConfig", app.Match.SubView)
	}
	app.Render(canvas)

	app.HandleKey(ctx, input.KeySoft5)
	if app.Match.SubView != MatchEditPath {
		t.Fatalf("SubView=%v, want MatchEditPath", app.Match.SubView)
	}
	// Replace buffer with scriptPath via HandleEvent including q/f/z/x/4 (must NOT quit or move!).
	app.Match.EditBuf = ""
	app.Match.EditCursor = 0
	for _, r := range scriptPath {
		app.HandleEvent(ctx, input.KeyEvent{Action: input.KeyQuit, Rune: r})
	}
	if app.ShouldQuit() {
		t.Fatal("typing 'q' in path editor must NOT quit app")
	}
	app.HandleEvent(ctx, input.KeyEvent{Action: input.KeyEnter, TextNav: input.KeyEnter})
	if app.Match.SubView != MatchConfig {
		t.Fatalf("Enter in path editor should return to MatchConfig, got %v", app.Match.SubView)
	}
	gotProf, ok := profs.Get("Doorbell")
	if !ok || gotProf.Trigger.ScriptPath != scriptPath || !gotProf.Trigger.Enabled {
		t.Fatalf("expected bound enabled trigger %q, got %+v", scriptPath, gotProf.Trigger)
	}

	// Browse directory & render.
	app.loadBrowseDir(dir)
	app.Match.SubView = MatchBrowse
	app.Render(canvas)
	app.HandleKey(ctx, input.KeyBack) // Back to MatchConfig
	app.HandleKey(ctx, input.KeyBack) // Back to MatchList

	// Run a test trigger and verify Log Viewer + Clear confirmation.
	_ = disp.FireTest(ctx, gotProf)
	app.HandleKey(ctx, input.KeySoft6) // Open MatchLogs
	if app.Match.SubView != MatchLogs || len(app.Match.Logs) != 1 {
		t.Fatalf("MatchLogs state invalid: sub=%v logs=%d", app.Match.SubView, len(app.Match.Logs))
	}
	app.Render(canvas)
	app.HandleKey(ctx, input.KeyEnter) // Detail view
	app.Render(canvas)
	app.HandleKey(ctx, input.KeyBack)  // Back to list
	app.HandleKey(ctx, input.KeySoft7) // Confirm clear
	if !app.Match.ConfirmClearLogs {
		t.Fatal("expected ConfirmClearLogs banner")
	}
	app.HandleKey(ctx, input.KeyEnter) // Confirm!
	if logStore.Count() != 0 || len(app.Match.Logs) != 0 {
		t.Fatalf("expected logs cleared, got store=%d ui=%d", logStore.Count(), len(app.Match.Logs))
	}

	// Leaving TabMatch MUST disarm triggers immediately.
	app.SetTab(TabHome)
	if eng.TriggerScreenActive() {
		t.Fatal("triggers must be disarmed after leaving TabMatch")
	}

	// Verify My Recordings opens Waveform Player on Enter and closes cleanly on Esc.
	if _, err := lib.Save("clip_wave", 16000, make([]int16, 1600), wavfile.ClipMeta{TopClass: "Pure_Tone_Sine", RMSDBFS: -22}); err != nil {
		t.Fatal(err)
	}
	app.SetTab(TabSaved)
	app.HandleKey(ctx, input.KeyEnter)
	if !app.Saved.PlayerOpen {
		t.Fatal("Enter on My Recordings must open Waveform Player")
	}
	app.Render(canvas)
	app.HandleKey(ctx, input.KeyBack)
	if app.Saved.PlayerOpen || app.Chrome.Tab != TabSaved {
		t.Fatalf("Esc in Player should return to My Recordings list: open=%v tab=%v", app.Saved.PlayerOpen, app.Chrome.Tab)
	}

	// Verify Sound Match +NEW menu -> Import from Saved Recording (.wav) & KWS menu.
	app.SetTab(TabMatch)
	app.HandleKey(ctx, input.KeySoft4) // +NEW menu (5 options)
	if app.Match.SubView != MatchAddMenu {
		t.Fatalf("SubView=%v, want MatchAddMenu", app.Match.SubView)
	}
	app.Render(canvas)
	// Option 2 -> MatchAddKWS
	app.HandleKey(ctx, input.KeyDown)
	app.HandleKey(ctx, input.KeyDown)
	app.HandleKey(ctx, input.KeyEnter)
	if app.Match.SubView != MatchAddKWS {
		t.Fatalf("SubView=%v, want MatchAddKWS", app.Match.SubView)
	}
	app.Render(canvas)
	app.HandleKey(ctx, input.KeyBack) // Back to MatchAddMenu
	// Option 3 -> MatchPickWav
	app.HandleKey(ctx, input.KeyDown)
	app.HandleKey(ctx, input.KeyEnter)
	if app.Match.SubView != MatchPickWav {
		t.Fatalf("SubView=%v, want MatchPickWav", app.Match.SubView)
	}
	app.Render(canvas)
	app.HandleKey(ctx, input.KeyEnter) // Import selected .wav -> MatchConfig
	if app.Match.SubView != MatchConfig {
		t.Fatalf("Importing .wav should open MatchConfig, got %v", app.Match.SubView)
	}

	// Verify Ultrasonic 3-tab cycling (SCAN -> DOPPLER -> HEAR) and auto-stop TX on tab exit!
	app.SetTab(TabUltra)
	app.HandleKey(ctx, input.KeySoft6) // DOPPLER
	if app.Ultra.Mode != audio.UltraModeDoppler {
		t.Fatalf("expected UltraModeDoppler, got %v", app.Ultra.Mode)
	}
	app.HandleKey(ctx, input.KeySoft4) // Start TX
	if !app.Ultra.TXActive {
		t.Fatal("expected Doppler TX active")
	}
	app.Render(canvas)
	app.HandleKey(ctx, input.KeySoft6) // Switch to HEAR -> must stop Doppler TX cleanly
	if app.Ultra.Mode != audio.UltraModeHear || app.Ultra.TXActive {
		t.Fatalf("expected UltraModeHear with TX stopped, got mode=%v tx=%v", app.Ultra.Mode, app.Ultra.TXActive)
	}
	app.HandleKey(ctx, input.KeySoft4) // Start Heterodyne Listen
	app.Render(canvas)
	app.SetTab(TabHome) // Leaving TabUltra MUST stop active TX unconditionally!
	if app.Ultra.TXActive || eng.UltraLabMode() != audio.UltraModeScan {
		t.Fatalf("leaving TabUltra must stop TX: tx=%v mode=%v", app.Ultra.TXActive, eng.UltraLabMode())
	}
}

func TestSpectrumPeakModesAndTabReset(t *testing.T) {
	canvas, err := fb.NewCanvas("")
	if err != nil {
		t.Fatal(err)
	}
	app := NewApp(nil, canvas, nil, config.DefaultSettings(), "")
	ctx := context.Background()

	if app.Spec.PeakMode != PeakDecay {
		t.Fatalf("default PeakMode must be PeakDecay, got %v", app.Spec.PeakMode)
	}
	if app.frame.SpectrumCols[0] != float32(dsp.DBFloor) || app.frame.LowBandCols[0] != float32(dsp.DBFloor) {
		t.Fatalf("initial frame spectrum must start at DBFloor (-90 dB), not 0 dBFS max: spec=%.1f low=%.1f",
			app.frame.SpectrumCols[0], app.frame.LowBandCols[0])
	}

	// Loud startup transient on Home screen must NOT stick once user opens TabSpectrum.
	var loud, quiet audio.AcousticFrame
	for i := range dsp.DisplayBins {
		loud.SpectrumCols[i] = -12
		quiet.SpectrumCols[i] = -72
	}
	app.ApplyFrame(loud)
	app.SetTab(TabSpectrum)
	if app.Spec.Peaks[0] != float32(dsp.DBFloor) || app.Spec.WFFilled != 0 {
		t.Fatalf("entering TabSpectrum must clear stale startup peaks/waterfall, got peak=%.1f wf=%d", app.Spec.Peaks[0], app.Spec.WFFilled)
	}

	// PeakDecay holds briefly (peakHoldFrames), then smoothly falls down toward quiet floor.
	app.ApplyFrame(loud)
	if app.Spec.Peaks[0] != -12 {
		t.Fatalf("expected immediate attack to -12 dB, got %.1f", app.Spec.Peaks[0])
	}
	for range peakHoldFrames {
		app.ApplyFrame(quiet)
	}
	if app.Spec.Peaks[0] != -12 {
		t.Fatalf("expected cap to hold during hold window, got %.1f", app.Spec.Peaks[0])
	}
	for range 60 {
		app.ApplyFrame(quiet)
	}
	if app.Spec.Peaks[0] != -72 {
		t.Fatalf("PeakDecay must fall all the way down to quiet floor -72 dB, got %.1f", app.Spec.Peaks[0])
	}

	// Soft5 -> PeakHold (sticky): resets caps cleanly and keeps max value across quiet frames.
	app.HandleKey(ctx, input.KeySoft5)
	if app.Spec.PeakMode != PeakHold {
		t.Fatalf("expected PeakHold after 1st Soft5, got %v", app.Spec.PeakMode)
	}
	app.ApplyFrame(loud)
	for range 25 {
		app.ApplyFrame(quiet)
	}
	if app.Spec.Peaks[0] != -12 {
		t.Fatalf("PeakHold must retain sticky -12 dB peak, got %.1f", app.Spec.Peaks[0])
	}

	// Soft5 -> PeakOff: follows live signal immediately with no sticky cap.
	app.HandleKey(ctx, input.KeySoft5)
	if app.Spec.PeakMode != PeakOff {
		t.Fatalf("expected PeakOff after 2nd Soft5, got %v", app.Spec.PeakMode)
	}
	app.ApplyFrame(loud)
	app.ApplyFrame(quiet)
	if app.Spec.Peaks[0] != -72 {
		t.Fatalf("PeakOff must drop immediately to -72 dB, got %.1f", app.Spec.Peaks[0])
	}
	app.Render(canvas)
}

func TestSavedMultiSelectAndBatchDelete(t *testing.T) {
	dir := t.TempDir()
	lib := wavfile.NewLibrary(filepath.Join(dir, "rec"))
	pcm := make([]int16, 8000)
	_, _ = lib.Save("man_keep_1", 16000, pcm, wavfile.ClipMeta{Source: wavfile.SourceManual})
	_, _ = lib.Save("anom_1", 16000, pcm, wavfile.ClipMeta{Source: wavfile.SourceAnomaly})
	_, _ = lib.Save("anom_2", 16000, pcm, wavfile.ClipMeta{Source: wavfile.SourceAnomaly})
	_, _ = lib.Save("anom_3", 16000, pcm, wavfile.ClipMeta{Source: wavfile.SourceAnomaly})

	cfg := config.DefaultSettings()
	eng := audio.NewEngine(audio.NewSimTransport(true), nil, nil, lib, cfg)
	canvas, err := fb.NewCanvas("")
	if err != nil {
		t.Fatal(err)
	}
	app := NewApp(eng, canvas, nil, cfg, "")
	ctx := context.Background()

	app.SetTab(TabSaved)
	// Switch to ANOMALIES folder tab (Z/C).
	app.HandleKey(ctx, input.KeyRight)
	if !app.Saved.ShowAnomalies {
		t.Fatal("expected ShowAnomalies=true after KeyRight")
	}

	// Mark single file with Soft4 (4 MARK) -> marks current and advances cursor.
	app.HandleKey(ctx, input.KeySoft4)
	if len(app.Saved.Selected) != 1 || app.Saved.Cursor != 1 {
		t.Fatalf("expected 1 selected and cursor=1, got sel=%d cur=%d", len(app.Saved.Selected), app.Saved.Cursor)
	}
	// Select ALL visible anomalies with Soft5 (5 ALL) -> selects all 3 anomalies.
	app.HandleKey(ctx, input.KeySoft5)
	if len(app.Saved.Selected) != 3 {
		t.Fatalf("expected all 3 anomalies selected, got %d", len(app.Saved.Selected))
	}
	app.Render(canvas)

	// Esc clears selection without leaving TabSaved.
	app.HandleKey(ctx, input.KeyBack)
	if app.Chrome.Tab != TabSaved || len(app.Saved.Selected) != 0 {
		t.Fatalf("Esc with active selection must clear selection and stay on TabSaved: tab=%v sel=%d", app.Chrome.Tab, len(app.Saved.Selected))
	}

	// Select ALL again and batch delete via Soft7 + Enter.
	app.HandleKey(ctx, input.KeySoft5)
	app.HandleKey(ctx, input.KeySoft7)
	if !app.Saved.ConfirmDelete {
		t.Fatal("expected ConfirmDelete prompt")
	}
	app.Render(canvas)
	app.HandleKey(ctx, input.KeyEnter)

	// All 3 anomalies deleted, while manual recording MUST remain untouched!
	manCnt, anmCnt := app.savedFolderCounts()
	if anmCnt != 0 || manCnt != 1 {
		t.Fatalf("batch delete in ANOMALIES must keep manual clips intact: manual=%d anomalies=%d", manCnt, anmCnt)
	}
}
