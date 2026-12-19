package audio

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"audio-studio/internal/audioml"
	"audio-studio/internal/config"
	"audio-studio/internal/dsp"
	"audio-studio/internal/wavfile"
)

func TestEngineLivePipelineAndOfflineAnalyze(t *testing.T) {
	models, err := audioml.LoadModels("")
	if err != nil {
		t.Fatalf("LoadModels: %v", err)
	}
	dir := t.TempDir()
	lib := wavfile.NewLibrary(filepath.Join(dir, "rec"))
	profs := audioml.NewSoundProfileIndex(filepath.Join(dir, "profiles.json"))
	tr := NewSimTransport(true)
	cfg := config.DefaultSettings()
	cfg.SampleRate = 96000

	eng := NewEngine(tr, models, profs, lib, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	eng.Start(ctx)
	defer eng.Stop()

	// Pump frames on 440Hz tone scene and verify pitch + ML classification run cleanly.
	var gotFrame AcousticFrame
	timeout := time.After(4 * time.Second)
	for range 30 {
		select {
		case gotFrame = <-eng.Frames():
		case <-timeout:
			t.Fatal("timed out waiting for frames")
		}
	}
	if !gotFrame.UltrasonicOK || gotFrame.SampleRate != 96000 {
		t.Fatalf("expected 96 kHz ultrasonic stream, got sr=%d ok=%v", gotFrame.SampleRate, gotFrame.UltrasonicOK)
	}
	if gotFrame.Sound.Label == "" {
		t.Fatal("expected non-empty SoundNet-2D prediction")
	}
	if !gotFrame.Pitch.Voiced || gotFrame.Pitch.NoteName != "A" {
		t.Fatalf("expected A4 pitch on SceneTone440, got %+v", gotFrame.Pitch)
	}

	// Switch to Ultrasonic scene and confirm 21.5 kHz Ultrasonic_Beacon detection.
	tr.SetScene(SceneUltrasonic)
	foundUS := false
	for range 25 {
		select {
		case f := <-eng.Frames():
			if f.Signals.UltrasonicActive && f.Signals.UltrasonicKind == "Ultrasonic_Beacon" {
				foundUS = true
			}
		case <-timeout:
			t.Fatal("timed out waiting for ultrasonic frame")
		}
		if foundUS {
			break
		}
	}
	if !foundUS {
		t.Fatal("expected Ultrasonic_Beacon detection on SceneUltrasonic")
	}

	// Manual record & save + offline AnalyzeClip.
	eng.StartManualRecording()
	for range 5 {
		<-eng.Frames()
	}
	meta, err := eng.StopAndSaveRecording("unit")
	if err != nil {
		t.Fatalf("StopAndSaveRecording: %v", err)
	}
	clip, err := wavfile.ReadFile(meta.Path)
	if err != nil {
		t.Fatalf("ReadFile saved clip: %v", err)
	}
	analyzed := eng.AnalyzeClip(clip)
	if analyzed.Sound.Label == "" {
		t.Fatal("AnalyzeClip produced empty SoundNet label")
	}

	// Half-Duplex safe tone generation.
	if err := eng.PlayToneSafe(ctx, dsp.ToneSpec{Kind: dsp.WavePinkNoise, FreqHz: 440, SampleRate: 48000, DurationSec: 0.2, Amplitude: 0.3}); err != nil {
		t.Fatalf("PlayToneSafe: %v", err)
	}
	if tr.LastPlayedSamples() == 0 {
		t.Fatal("expected SimTransport to record played samples")
	}
}
