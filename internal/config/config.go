package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

const (
	// AppDirName is the canonical directory under $HOME/.config/ and $HOME/.
	AppDirName = "audio-studio"
	// ConfigFileName is the JSON settings filename.
	ConfigFileName = "config.json"

	MinGainDB             = 0
	MaxGainDB             = 42
	GainStepDB            = 3
	MinSpeakerVol         = 0
	MaxSpeakerVol         = 100
	SpeakerVolStep        = 5
	DefaultAnomalyCoolSec = 60
)

// ValidSampleRates enumerates supported hardware capture rates in Hz (SSOT).
var ValidSampleRates = []int{16000, 48000, 96000}

// ValidChannelModes enumerates supported ES8389 stereo-to-mono channel routes.
var ValidChannelModes = []string{"auto", "right", "left", "mix"}

// ValidSensitivities enumerates anomaly alert sensitivity presets.
var ValidSensitivities = []string{"low", "medium", "high"}

// ValidAnomalyCooldowns enumerates minimum seconds between automatic anomaly recordings (SSOT).
var ValidAnomalyCooldowns = []int{15, 30, 60, 120, 300}

// Settings persists user-controlled Audio Studio preferences at 0600 permissions.
// MCPEnabled MUST default to false (Default-Deny Opt-In Invariant).
type Settings struct {
	ExpertMode         bool   `json:"expert_mode"`
	MCPEnabled         bool   `json:"mcp_enabled"`
	TriggersEnabled    bool   `json:"triggers_enabled"`
	SampleRate         int    `json:"sample_rate"`
	ChannelMode        string `json:"channel_mode"`
	GainDB             int    `json:"gain_db"`
	SpeakerVolume      int    `json:"speaker_volume"`
	ALCEnabled         bool   `json:"alc_enabled"`
	AutoRecordAnomaly  bool   `json:"auto_record_anomaly"`
	AnomalySensitivity string `json:"anomaly_sensitivity"`
	AnomalyCooldownSec int    `json:"anomaly_cooldown_sec"`
}

// DefaultSettings returns safe, hardware-calibrated defaults with MCP disabled.
func DefaultSettings() Settings {
	return Settings{
		ExpertMode:         false,
		MCPEnabled:         false,
		TriggersEnabled:    true,
		SampleRate:         48000,
		ChannelMode:        "auto",
		GainDB:             36,
		SpeakerVolume:      85,
		ALCEnabled:         false,
		AutoRecordAnomaly:  true,
		AnomalySensitivity: "medium",
		AnomalyCooldownSec: DefaultAnomalyCoolSec,
	}
}

// Sanitize clamps and normalizes all fields to valid domain bounds.
func (s *Settings) Sanitize() {
	if !slices.Contains(ValidSampleRates, s.SampleRate) {
		s.SampleRate = 48000
	}
	if !slices.Contains(ValidChannelModes, s.ChannelMode) {
		s.ChannelMode = "auto"
	}
	if !slices.Contains(ValidSensitivities, s.AnomalySensitivity) {
		s.AnomalySensitivity = "medium"
	}
	if !slices.Contains(ValidAnomalyCooldowns, s.AnomalyCooldownSec) {
		s.AnomalyCooldownSec = DefaultAnomalyCoolSec
	}
	s.GainDB = max(MinGainDB, min(MaxGainDB, s.GainDB))
	s.GainDB = (s.GainDB / GainStepDB) * GainStepDB
	s.SpeakerVolume = max(MinSpeakerVol, min(MaxSpeakerVol, s.SpeakerVolume))
	s.SpeakerVolume = (s.SpeakerVolume / SpeakerVolStep) * SpeakerVolStep
}

// SensitivityThreshold returns the fused anomaly alert threshold (0..100) for current setting.
func (s Settings) SensitivityThreshold() float32 {
	switch s.AnomalySensitivity {
	case "low":
		return 80.0
	case "high":
		return 54.0
	default:
		return 68.0
	}
}

// DefaultPath returns $HOME/.config/audio-studio/config.json.
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("config: resolve home dir: %w", err)
	}
	return filepath.Join(home, ".config", AppDirName, ConfigFileName), nil
}

// RecordingsDir returns $HOME/audio-studio/recordings.
func RecordingsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("config: resolve home dir: %w", err)
	}
	return filepath.Join(home, AppDirName, "recordings"), nil
}

// ScriptsDir returns $HOME/audio-studio/scripts as the default script browser root.
func ScriptsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("config: resolve home dir: %w", err)
	}
	return filepath.Join(home, AppDirName, "scripts"), nil
}

// TriggerLogPath returns $HOME/audio-studio/trigger_log.jsonl for script execution logs.
func TriggerLogPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("config: resolve home dir: %w", err)
	}
	return filepath.Join(home, AppDirName, "trigger_log.jsonl"), nil
}

// ProfilesPath returns $HOME/.config/audio-studio/profiles.json for 32D Few-Shot sounds.
func ProfilesPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("config: resolve home dir: %w", err)
	}
	return filepath.Join(home, ".config", AppDirName, "profiles.json"), nil
}

// ModelsOverrideDir returns $HOME/.config/audio-studio/models for hot-swap .czml models.
func ModelsOverrideDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("config: resolve home dir: %w", err)
	}
	return filepath.Join(home, ".config", AppDirName, "models"), nil
}

// Load reads Settings from path, returning DefaultSettings when the file does not exist.
func Load(path string) (Settings, error) {
	def := DefaultSettings()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return def, nil
		}
		return def, fmt.Errorf("config: read %s: %w", path, err)
	}
	s := def
	if err := json.Unmarshal(data, &s); err != nil {
		return def, fmt.Errorf("config: decode %s: %w", path, err)
	}
	s.Sanitize()
	return s, nil
}

// Save atomically persists Settings to path with 0600 permissions.
func Save(path string, s Settings) error {
	s.Sanitize()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("config: mkdir %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("config: encode: %w", err)
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("config: write temp %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("config: rename %s: %w", path, err)
	}
	return nil
}
