package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultSettingsEnforceDefaultDenyMCP(t *testing.T) {
	def := DefaultSettings()
	if def.MCPEnabled {
		t.Fatal("MCPEnabled MUST default to false (Default-Deny Opt-In Invariant)")
	}
	if def.ExpertMode {
		t.Fatal("ExpertMode MUST default to false (Simple Mode first)")
	}
	if def.SampleRate != 48000 {
		t.Fatalf("got SampleRate=%d, want 48000", def.SampleRate)
	}
	if def.ALCEnabled {
		t.Fatal("ALCEnabled should default to false for calibrated dBFS readings")
	}
}

func TestSettingsSanitizeEdgeCases(t *testing.T) {
	cases := []struct {
		name string
		in   Settings
		want Settings
	}{
		{
			name: "invalid values fall back to safe defaults",
			in:   Settings{SampleRate: 12345, ChannelMode: "bogus", GainDB: 99, AnomalySensitivity: "extreme", AnomalyCooldownSec: 7},
			want: Settings{SampleRate: 48000, ChannelMode: "auto", GainDB: 42, AnomalySensitivity: "medium", AnomalyCooldownSec: DefaultAnomalyCoolSec},
		},
		{
			name: "negative gain clamped and non-multiple rounded to 3dB ES8389 step",
			in:   Settings{SampleRate: 96000, ChannelMode: "right", GainDB: -15, AnomalySensitivity: "high", AnomalyCooldownSec: 120},
			want: Settings{SampleRate: 96000, ChannelMode: "right", GainDB: 0, AnomalySensitivity: "high", AnomalyCooldownSec: 120},
		},
		{
			name: "gain quantized to 3dB step",
			in:   Settings{SampleRate: 16000, ChannelMode: "mix", GainDB: 26, AnomalySensitivity: "low"},
			want: Settings{SampleRate: 16000, ChannelMode: "mix", GainDB: 24, AnomalySensitivity: "low", AnomalyCooldownSec: DefaultAnomalyCoolSec},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.in
			s.Sanitize()
			if s != tc.want {
				t.Fatalf("got %+v, want %+v", s, tc.want)
			}
		})
	}
}

func TestLoadSaveRoundTripAndPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "config.json")

	// Missing file returns safe defaults without error.
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load missing file returned error: %v", err)
	}
	if got != DefaultSettings() {
		t.Fatalf("got %+v, want defaults", got)
	}

	want := DefaultSettings()
	want.ExpertMode = true
	want.MCPEnabled = true
	want.SampleRate = 96000
	want.GainDB = 30
	if err := Save(path, want); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat failed: %v", err)
	}
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Fatalf("config permissions=%o, want 0600", perm)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load saved failed: %v", err)
	}
	if loaded != want {
		t.Fatalf("loaded %+v, want %+v", loaded, want)
	}

	// Corrupted JSON must fail clearly while returning default settings.
	if err := os.WriteFile(path, []byte("{bad-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	corrupt, err := Load(path)
	if err == nil {
		t.Fatal("expected error for malformed JSON")
	}
	if corrupt.MCPEnabled {
		t.Fatal("corrupt load must not enable MCP")
	}

	// Verify sensitivity thresholds & path helpers.
	sLow := Settings{AnomalySensitivity: "low"}
	sMed := Settings{AnomalySensitivity: "medium"}
	sHigh := Settings{AnomalySensitivity: "high"}
	if !(sHigh.SensitivityThreshold() < sMed.SensitivityThreshold() && sMed.SensitivityThreshold() < sLow.SensitivityThreshold()) {
		t.Fatal("sensitivity thresholds must be strictly ordered high < medium < low")
	}
	if p, err := DefaultPath(); err != nil || p == "" {
		t.Fatalf("DefaultPath failed: %q %v", p, err)
	}
	if p, err := RecordingsDir(); err != nil || p == "" {
		t.Fatalf("RecordingsDir failed: %q %v", p, err)
	}
	if p, err := ProfilesPath(); err != nil || p == "" {
		t.Fatalf("ProfilesPath failed: %q %v", p, err)
	}
	if p, err := ModelsOverrideDir(); err != nil || p == "" {
		t.Fatalf("ModelsOverrideDir failed: %q %v", p, err)
	}
}
