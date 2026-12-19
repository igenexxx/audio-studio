package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"audio-studio/internal/audio"
	"audio-studio/internal/audioml"
	"audio-studio/internal/config"
	"audio-studio/internal/fb"
	"audio-studio/internal/input"
	"audio-studio/internal/mcpserver"
	"audio-studio/internal/trigger"
	"audio-studio/internal/ui"
	"audio-studio/internal/wavfile"
)

// Options configures Audio Studio runtime modes from cmd/audio-studio flags.
type Options struct {
	SimMode    bool
	ProbeOnly  bool
	MCPMode    bool
	SampleRate int
	FBPath     string
	ConfigPath string
}

// Run is the Composition Root wiring config, .czml models, transport, engine, UI, and MCP.
func Run(ctx context.Context, opts Options, stdin io.Reader, stdout, stderr io.Writer) error {
	cfgPath := opts.ConfigPath
	if cfgPath == "" {
		p, err := config.DefaultPath()
		if err != nil {
			return err
		}
		cfgPath = p
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Fprintf(stderr, "audio-studio: warning loading config (%v), using defaults\n", err)
		cfg = config.DefaultSettings()
	}
	if opts.SampleRate > 0 {
		cfg.SampleRate = opts.SampleRate
		cfg.Sanitize()
	}

	// Enforce Default-Deny MCP Opt-In Invariant before touching hardware.
	if opts.MCPMode {
		if err := mcpserver.CheckOptIn(cfg.MCPEnabled); err != nil {
			return err
		}
	}

	overrideDir, _ := config.ModelsOverrideDir()
	models, err := audioml.LoadModels(overrideDir)
	if err != nil {
		return fmt.Errorf("load ml models: %w", err)
	}

	profPath, _ := config.ProfilesPath()
	profiles := audioml.NewSoundProfileIndex(profPath)
	_ = profiles.Load()

	recDir, _ := config.RecordingsDir()
	lib := wavfile.NewLibrary(recDir)

	var tr audio.Transport
	if opts.SimMode {
		tr = audio.NewSimTransport(false)
	} else {
		tr = audio.NewLinuxTransport()
	}

	if opts.ProbeOnly {
		return runProbe(stdout, tr, models, cfg)
	}

	eng := audio.NewEngine(tr, models, profiles, lib, cfg)
	trigLogPath, _ := config.TriggerLogPath()
	trigLogs := trigger.NewLogStore(trigLogPath, trigger.MaxLogEntries)
	_ = trigLogs.Load()
	eng.SetTriggerDispatcher(trigger.NewDispatcher(trigger.NewOSExecutor(), trigLogs))
	eng.Start(ctx)
	defer eng.Stop()

	if opts.MCPMode {
		backend := mcpserver.NewEngineBackend(eng, cfg)
		srv := mcpserver.NewServer(backend)
		return srv.ServeStdio(ctx, stdin, stdout)
	}

	fbPath := opts.FBPath
	if opts.SimMode && fbPath == "/dev/fb0" {
		if _, err := os.Stat(fbPath); err != nil {
			fbPath = ""
		}
	}
	canvas, err := fb.NewCanvas(fbPath)
	if err != nil {
		if opts.SimMode {
			canvas, err = fb.NewCanvas("")
		}
		if err != nil {
			return fmt.Errorf("open framebuffer: %w", err)
		}
	}
	defer canvas.Close()

	keys := input.StartEvdevReader()
	defer keys.Close()

	app := ui.NewApp(eng, canvas, keys, cfg, cfgPath)
	return app.Run(ctx)
}

func runProbe(w io.Writer, tr audio.Transport, models *audioml.ModelBundle, cfg config.Settings) error {
	report := map[string]any{
		"mixer":    tr.MixerState(),
		"settings": cfg,
		"models":   models.Infos(),
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}
