package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"time"

	"audio-studio/internal/audio"
	"audio-studio/internal/audioml"
	"audio-studio/internal/config"
	"audio-studio/internal/dsp"
	"audio-studio/internal/fb"
	"audio-studio/internal/input"
	"audio-studio/internal/trigger"
	"audio-studio/internal/ui"
	"audio-studio/internal/wavfile"
)

func main() {
	outDir := flag.String("out", "assets/screenshots", "Output directory for 320x170 screenshots")
	scale := flag.Int("scale", 1, "Integer pixel scale (1 = exact 320x170)")
	iconPath := flag.String("icon", "assets/images/audio-studio-icon.png", "Output path for 256x256 icon PNG")
	flag.Parse()

	if err := run(*outDir, *scale, *iconPath); err != nil {
		fmt.Fprintf(os.Stderr, "shots: %v\n", err)
		os.Exit(1)
	}
}

func run(outDir string, scale int, iconPath string) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	if iconPath != "" {
		if err := os.MkdirAll(filepath.Dir(iconPath), 0o755); err != nil {
			return err
		}
		if err := writeIcon(iconPath); err != nil {
			return err
		}
	}

	models, err := audioml.LoadModels("")
	if err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp("", "audio-studio-shots-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	lib := wavfile.NewLibrary(filepath.Join(tmpDir, "recordings"))
	profs := audioml.NewSoundProfileIndex(filepath.Join(tmpDir, "profiles.json"))
	tr := audio.NewSimTransport(true)
	cfg := config.DefaultSettings()
	cfg.SampleRate = 96000

	eng := audio.NewEngine(tr, models, profs, lib, cfg)
	trigStore := trigger.NewLogStore(filepath.Join(tmpDir, "trigger_log.jsonl"), 50)
	eng.SetTriggerDispatcher(trigger.NewDispatcher(trigger.NewOSExecutor(), trigStore))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	eng.Start(ctx)
	defer eng.Stop()

	canvas, err := fb.NewCanvas("")
	if err != nil {
		return err
	}
	app := ui.NewApp(eng, canvas, nil, cfg, filepath.Join(tmpDir, "config.json"))

	// Seed rich recordings, 32D / Sequence / Keyword profiles, room background contrast, and sample launch logs.
	pumpFrames(eng, app, 45)
	_ = profs.Enroll("K1C_Fan_Normal", "Fan_HVAC_Hum", eng.Latest().Sound.Embedding)
	_ = profs.EnrollSequence("Double_Clap", "Clap_Impact", [][audioml.SoundNetEmbedDim]float32{
		eng.Latest().Sound.Embedding,
		eng.Latest().Sound.Embedding,
		eng.Latest().Sound.Embedding,
		eng.Latest().Sound.Embedding,
	})
	_ = profs.EnrollKeyword("Voice_Stop", "stop", [audioml.KWSEmbedDim]float32{})
	_ = profs.SetBackground([][audioml.SoundNetEmbedDim]float32{
		{0.1, 0.2, 0.3},
		{0.1, 0.25, 0.2},
	}, nil)
	_ = profs.SetTrigger("K1C_Fan_Normal", audioml.TriggerRule{
		ScriptPath:    "~/audio-studio/scripts/notify_fan.sh",
		Enabled:       true,
		MinSimilarity: 0.80,
		CooldownSec:   15,
	})
	_ = trigStore.Append(trigger.Event{
		Timestamp:   time.Now().Add(-2 * time.Minute).UTC(),
		ProfileName: "K1C_Fan_Normal",
		BaseClass:   "Fan_HVAC_Hum",
		Similarity:  0.89,
		RMSDBFS:     -24.2,
		PeakFreqHz:  185,
		ScriptPath:  "~/audio-studio/scripts/notify_fan.sh",
		Status:      trigger.StatusOK,
		ExitCode:    0,
		DurationMs:  38,
		Output:      "webhook sent OK",
		Source:      trigger.SourceMatch,
	})
	_ = trigStore.Append(trigger.Event{
		Timestamp:   time.Now().Add(-15 * time.Second).UTC(),
		ProfileName: "Lab_Tone_440Hz",
		BaseClass:   "Pure_Tone_Sine",
		Similarity:  1.0,
		ScriptPath:  "~/audio-studio/scripts/ping.sh",
		Status:      trigger.StatusOK,
		ExitCode:    0,
		DurationMs:  19,
		Output:      "PING OK",
		Source:      trigger.SourceTest,
	})
	_, _ = lib.Save("k1c_fan_check", 48000, dsp.SynthesizePCM16(dsp.ToneSpec{Kind: dsp.WaveSine, FreqHz: 440, SampleRate: 48000, DurationSec: 1.5, Amplitude: 0.4}), wavfile.ClipMeta{
		TopClass: "Fan_HVAC_Hum", Confidence: 0.94, PeakFreqHz: 185, RMSDBFS: -24, Source: "manual",
	})
	_, _ = lib.Save("anom_bearing_spike", 48000, dsp.SynthesizePCM16(dsp.ToneSpec{Kind: dsp.WaveLogChirp, FreqHz: 900, EndFreqHz: 4200, SampleRate: 48000, DurationSec: 5.0, Amplitude: 0.5}), wavfile.ClipMeta{
		TopClass: "Power_Tool_Drill", Confidence: 0.88, PeakFreqHz: 3420, RMSDBFS: -16, AnomalyScore: 84, Source: "anomaly_auto",
	})

	shots := []struct {
		name  string
		setup func()
	}{
		{"home", func() {
			app.Set.Settings.ExpertMode = false
			app.SetTab(ui.TabHome)
		}},
		{"listen", func() {
			tr.SetScene(audio.SceneTone440)
			pumpFrames(eng, app, 30)
			app.SetTab(ui.TabListen)
		}},
		{"spectrum", func() {
			tr.SetScene(audio.SceneBeltPluck)
			app.SetTab(ui.TabSpectrum)
			app.Spec.LowBandZoom = true
			app.Spec.CursorCol = 11
			pumpFrames(eng, app, 48)
		}},
		{"belt", func() {
			tr.SetScene(audio.SceneBeltPluck)
			pumpFrames(eng, app, 45)
			app.Set.Settings.ExpertMode = true
			app.Belt.BeltAHz = 110.2
			app.Belt.BeltBHz = 110.4
			app.SetTab(ui.TabBelt)
		}},
		{"anomaly", func() {
			tr.SetScene(audio.SceneQuietRoom)
			eng.StartBaselineLearn(80 * time.Millisecond)
			pumpFrames(eng, app, 25)
			tr.SetScene(audio.SceneMachineFault)
			pumpFrames(eng, app, 35)
			app.SetTab(ui.TabAnomaly)
		}},
		{"scope", func() {
			tr.SetScene(audio.SceneTone440)
			pumpFrames(eng, app, 25)
			app.Set.Settings.ExpertMode = true
			app.SetTab(ui.TabScope)
		}},
		{"ultra", func() {
			tr.SetScene(audio.SceneUltrasonic)
			pumpFrames(eng, app, 30)
			app.SetTab(ui.TabUltra)
		}},
		{"ultra_doppler", func() {
			tr.SetScene(audio.SceneDopplerWave)
			app.SetTab(ui.TabUltra)
			app.Ultra.Mode = audio.UltraModeDoppler
			app.Ultra.TXActive = true
			eng.SetDopplerCarrierHz(dsp.DopplerDefaultCarrierHz)
			eng.SetUltraLabMode(audio.UltraModeDoppler)
			pumpFrames(eng, app, 15)
			for range 60 {
				pumpFrames(eng, app, 1)
				if d := eng.Latest().Doppler; d.State == "APPROACH" && d.VelocityMS > 0.25 {
					break
				}
			}
		}},
		{"ultra_hear", func() {
			tr.SetScene(audio.SceneUltrasonic)
			app.SetTab(ui.TabUltra)
			app.Ultra.Mode = audio.UltraModeHear
			app.Ultra.TXActive = true
			eng.SetHeterodyneConfig(24000, 4.0)
			eng.SetUltraLabMode(audio.UltraModeHear)
			pumpFrames(eng, app, 15)
		}},
		{"match", func() {
			app.SetTab(ui.TabMatch)
		}},
		{"match_add", func() {
			app.SetTab(ui.TabMatch)
			app.Match.SubView = ui.MatchAddMenu
		}},
		{"match_trigger", func() {
			app.SetTab(ui.TabMatch)
			app.Match.SubView = ui.MatchConfig
		}},
		{"match_logs", func() {
			app.SetTab(ui.TabMatch)
			app.Match.SubView = ui.MatchLogs
		}},
		{"gen", func() {
			app.SetTab(ui.TabGen)
		}},
		{"saved", func() {
			app.SetTab(ui.TabSaved)
		}},
		{"saved_player", func() {
			app.SetTab(ui.TabSaved)
			app.HandleKey(ctx, input.KeyEnter)
			app.Saved.Playing = true
			app.Saved.PlayStartedAt = time.Now().Add(-1400 * time.Millisecond)
		}},
		{"settings", func() {
			app.SetTab(ui.TabSettings)
		}},
	}

	for _, sh := range shots {
		sh.setup()
		app.Render(canvas)
		path := filepath.Join(outDir, sh.name+".png")
		if err := canvas.SavePNG(path, scale); err != nil {
			return err
		}
		fmt.Printf("wrote %s\n", path)
	}
	return nil
}

func pumpFrames(eng *audio.Engine, app *ui.App, count int) {
	timeout := time.After(4 * time.Second)
	for range count {
		select {
		case f := <-eng.Frames():
			app.ApplyFrame(f)
		case <-timeout:
			return
		}
	}
}

func writeIcon(path string) error {
	const sz = 256
	img := image.NewRGBA(image.Rect(0, 0, sz, sz))
	bg := color.RGBA{11, 17, 23, 255}
	cyan := color.RGBA{0, 217, 255, 255}
	emerald := color.RGBA{16, 225, 145, 255}
	magenta := color.RGBA{232, 121, 249, 255}
	amber := color.RGBA{245, 158, 11, 255}
	border := color.RGBA{30, 41, 59, 255}

	for y := range sz {
		for x := range sz {
			img.SetRGBA(x, y, bg)
		}
	}
	// Outer rounded frame accent.
	for i := 12; i < sz-12; i++ {
		for t := range 4 {
			img.SetRGBA(i, 12+t, border)
			img.SetRGBA(i, sz-13-t, border)
			img.SetRGBA(12+t, i, border)
			img.SetRGBA(sz-13-t, i, border)
		}
	}
	// Stylized 11-bar acoustic spectrum + sine wave overlay.
	heights := [11]int{42, 74, 122, 154, 108, 176, 134, 96, 146, 84, 52}
	cols := [11]color.RGBA{cyan, cyan, emerald, emerald, cyan, magenta, magenta, emerald, amber, amber, cyan}
	for b, h := range heights {
		x0 := 28 + b*18
		y0 := (sz - h) / 2
		for y := y0; y < y0+h; y++ {
			for x := x0; x < x0+12; x++ {
				img.SetRGBA(x, y, cols[b])
			}
		}
	}
	// Crisp oscilloscope sine overlay.
	for x := 22; x < sz-22; x++ {
		ang := float64(x-22) / float64(sz-44) * 4.0 * math.Pi
		cy := int(float64(sz)/2.0 + math.Sin(ang)*42.0)
		for dy := -3; dy <= 3; dy++ {
			img.SetRGBA(x, cy+dy, color.RGBA{226, 232, 240, 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
