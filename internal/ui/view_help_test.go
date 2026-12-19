package ui

import (
	"context"
	"testing"

	"audio-studio/internal/audio"
	"audio-studio/internal/config"
	"audio-studio/internal/fb"
	"audio-studio/internal/input"
)

func TestContextAwareHelpAllScreensAndBounds(t *testing.T) {
	canvas, err := fb.NewCanvas("")
	if err != nil {
		t.Fatalf("NewCanvas: %v", err)
	}
	cfg := config.DefaultSettings()
	app := NewApp(nil, canvas, nil, cfg, "")
	ctx := context.Background()

	setupCases := []struct {
		name      string
		setup     func()
		wantTitle string
	}{
		{"home simple", func() {
			app.Set.Settings.ExpertMode = false
			app.SetTab(TabHome)
		}, "HOME MENU"},
		{"home expert", func() {
			app.Set.Settings.ExpertMode = true
			app.SetTab(TabHome)
		}, "HOME MENU"},
		{"listen", func() {
			app.SetTab(TabListen)
		}, "LISTEN & CLASSIFY"},
		{"spectrum", func() {
			app.SetTab(TabSpectrum)
		}, "SPECTRUM WATERFALL"},
		{"anomaly heatmap", func() {
			app.SetTab(TabAnomaly)
			app.Anomaly.ShowLog = false
		}, "ANOMALY WATCH"},
		{"anomaly logs", func() {
			app.SetTab(TabAnomaly)
			app.Anomaly.ShowLog = true
		}, "ANOMALY WATCH (LOGS)"},
		{"saved list manual", func() {
			app.SetTab(TabSaved)
			app.Saved.ShowAnomalies = false
			app.Saved.PlayerOpen = false
			app.Saved.Analyzed = nil
		}, "MY RECORDINGS (MANUAL)"},
		{"saved list anomalies", func() {
			app.SetTab(TabSaved)
			app.Saved.ShowAnomalies = true
			app.Saved.PlayerOpen = false
			app.Saved.Analyzed = nil
		}, "MY RECORDINGS (ANOMALIES)"},
		{"saved player", func() {
			app.SetTab(TabSaved)
			app.Saved.PlayerOpen = true
			app.Saved.Analyzed = nil
		}, "RECORDING PLAYER"},
		{"saved analysis", func() {
			app.SetTab(TabSaved)
			f := audio.DefaultEmptyFrame(48000)
			app.Saved.Analyzed = &f
		}, "RECORDING ANALYSIS"},
		{"settings simple", func() {
			app.Set.Settings.ExpertMode = false
			app.SetTab(TabSettings)
		}, "SETTINGS (SIMPLE)"},
		{"settings expert", func() {
			app.Set.Settings.ExpertMode = true
			app.SetTab(TabSettings)
		}, "SETTINGS (EXPERT)"},
		{"belt tuner", func() {
			app.SetTab(TabBelt)
		}, "BELT TUNER (3D)"},
		{"scope tuner", func() {
			app.SetTab(TabScope)
		}, "OSCILLOSCOPE & TUNER"},
		{"ultra scan", func() {
			app.SetTab(TabUltra)
			app.Ultra.Mode = audio.UltraModeScan
		}, "ULTRASONIC SCAN"},
		{"ultra doppler", func() {
			app.SetTab(TabUltra)
			app.Ultra.Mode = audio.UltraModeDoppler
		}, "ULTRASONIC DOPPLER"},
		{"ultra hear", func() {
			app.SetTab(TabUltra)
			app.Ultra.Mode = audio.UltraModeHear
		}, "ULTRASONIC HEAR (HET)"},
		{"match list", func() {
			app.SetTab(TabMatch)
			app.Match.SubView = MatchList
		}, "SOUND MATCH (32D/SEQ/KWS)"},
		{"match add menu", func() {
			app.SetTab(TabMatch)
			app.Match.SubView = MatchAddMenu
		}, "SOUND MATCH (+NEW MENU)"},
		{"match pick wav", func() {
			app.SetTab(TabMatch)
			app.Match.SubView = MatchPickWav
		}, "IMPORT SOUND (.WAV)"},
		{"match add kws", func() {
			app.SetTab(TabMatch)
			app.Match.SubView = MatchAddKWS
		}, "ADD VOICE WORD (KWS)"},
		{"match trigger config", func() {
			app.SetTab(TabMatch)
			app.Match.SubView = MatchConfig
		}, "TRIGGER CONFIG"},
		{"match browse scripts", func() {
			app.SetTab(TabMatch)
			app.Match.SubView = MatchBrowse
		}, "BROWSE SCRIPTS"},
		{"match edit path", func() {
			app.SetTab(TabMatch)
			app.Match.SubView = MatchEditPath
		}, "EDIT SCRIPT PATH"},
		{"match logs list", func() {
			app.SetTab(TabMatch)
			app.Match.SubView = MatchLogs
			app.Match.LogDetail = false
		}, "TRIGGER LAUNCH LOGS"},
		{"match logs detail", func() {
			app.SetTab(TabMatch)
			app.Match.SubView = MatchLogs
			app.Match.LogDetail = true
		}, "TRIGGER LOG DETAIL"},
		{"tone gen", func() {
			app.SetTab(TabGen)
		}, "TONE & SWEEP GEN"},
	}

	for _, tc := range setupCases {
		t.Run(tc.name, func(t *testing.T) {
			tc.setup()
			h := app.ActiveScreenHelp()
			if h.ScreenTitle != tc.wantTitle {
				t.Fatalf("ScreenTitle = %q, want %q", h.ScreenTitle, tc.wantTitle)
			}
			if h.Summary[0] == "" {
				t.Fatalf("Summary[0] must not be empty")
			}
			if len(h.Summary[0]) > helpSummaryMaxCh || len(h.Summary[1]) > helpSummaryMaxCh {
				t.Fatalf("summary line exceeds %d chars: %q / %q", helpSummaryMaxCh, h.Summary[0], h.Summary[1])
			}
			if len(h.Keys) == 0 {
				t.Fatalf("Keys must not be empty")
			}
			for _, k := range h.Keys {
				if k.Key == "" || len(k.Key) > 7 {
					t.Fatalf("keycap label %q must be 1..7 chars", k.Key)
				}
				if k.Desc == "" || len(k.Desc) > helpDescMaxCh {
					t.Fatalf("key desc %q must be 1..%d chars", k.Desc, helpDescMaxCh)
				}
			}

			// Open Help via H, render every page without panic, verify paging wrap, and close on Back & Help.
			app.HandleKey(ctx, input.KeyH)
			if !app.Chrome.HelpOpen || app.Chrome.HelpPage != 0 {
				t.Fatalf("expected HelpOpen=true HelpPage=0, got open=%v page=%d", app.Chrome.HelpOpen, app.Chrome.HelpPage)
			}
			pages := h.PageCount()
			for p := range pages {
				if app.Chrome.HelpPage != p {
					t.Fatalf("HelpPage = %d, want %d", app.Chrome.HelpPage, p)
				}
				app.Render(canvas)
				if pages > 1 {
					app.HandleKey(ctx, input.KeyRight)
				}
			}
			if pages > 1 && app.Chrome.HelpPage != 0 {
				t.Fatalf("expected HelpPage wrap back to 0, got %d", app.Chrome.HelpPage)
			}
			if pages > 1 {
				app.HandleKey(ctx, input.KeyLeft)
				if app.Chrome.HelpPage != pages-1 {
					t.Fatalf("expected KeyLeft wrap to %d, got %d", pages-1, app.Chrome.HelpPage)
				}
			}
			app.HandleKey(ctx, input.KeyBack)
			if app.Chrome.HelpOpen {
				t.Fatalf("expected KeyBack to close Help modal")
			}

			// Re-open and confirm KeyH toggles Help modal closed too.
			app.HandleKey(ctx, input.KeyH)
			if !app.Chrome.HelpOpen || app.Chrome.HelpPage != 0 {
				t.Fatalf("expected Help re-open at page 0")
			}
			app.HandleKey(ctx, input.KeyH)
			if app.Chrome.HelpOpen {
				t.Fatalf("expected KeyH to close Help modal")
			}
		})
	}
}
