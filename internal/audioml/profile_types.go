package audioml

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ProfileKind distinguishes single-frame 32D sounds, multi-frame DTW patterns, and offline KWS voice words.
type ProfileKind string

const (
	KindSingle   ProfileKind = "single"
	KindSequence ProfileKind = "sequence"
	KindKeyword  ProfileKind = "keyword"

	// MaxSoundProfiles caps on-device custom 32D Few-Shot enrolled sounds.
	MaxSoundProfiles = 64
	// DefaultMatchThreshold is the minimum cosine similarity for a confident match.
	DefaultMatchThreshold = 0.76
	// DefaultContrastMargin requires sim_target - max(sim_background) >= 0.12 when room background is calibrated.
	DefaultContrastMargin float32 = 0.12
	// MaxPositiveSamples bounds stored per-profile positive exemplars used for Auto-Threshold calibration.
	MaxPositiveSamples = 8
	// MaxBackgroundSamples bounds stored room background prototypes per embedding space.
	MaxBackgroundSamples = 12
	// DefaultTriggerCooldownSec is the default per-profile cooldown between script launches.
	DefaultTriggerCooldownSec = 10
	MinTriggerCooldownSec     = 2
	MaxTriggerCooldownSec     = 300
	MinTriggerSimilarity      = 0.50
	MaxTriggerSimilarity      = 0.98
)

// TriggerRule configures optional external script execution when a SoundProfile matches live audio.
type TriggerRule struct {
	ScriptPath    string  `json:"script_path,omitempty"`
	Enabled       bool    `json:"enabled,omitempty"`
	MinSimilarity float32 `json:"min_similarity,omitempty"`
	CooldownSec   int     `json:"cooldown_sec,omitempty"`
}

// EffectiveMinSimilarity returns the profile's cosine similarity threshold or DefaultMatchThreshold.
func (r TriggerRule) EffectiveMinSimilarity() float32 {
	if r.MinSimilarity <= 0 {
		return DefaultMatchThreshold
	}
	return max(float32(MinTriggerSimilarity), min(float32(MaxTriggerSimilarity), r.MinSimilarity))
}

// EffectiveCooldown returns the profile's cooldown duration or DefaultTriggerCooldownSec.
func (r TriggerRule) EffectiveCooldown() time.Duration {
	sec := r.CooldownSec
	if sec <= 0 {
		sec = DefaultTriggerCooldownSec
	}
	sec = max(MinTriggerCooldownSec, min(MaxTriggerCooldownSec, sec))
	return time.Duration(sec) * time.Second
}

// Sanitize normalizes paths and clamps numeric bounds in place.
func (r *TriggerRule) Sanitize() {
	r.ScriptPath = strings.TrimSpace(r.ScriptPath)
	if r.ScriptPath == "" {
		r.Enabled = false
	}
	if r.MinSimilarity != 0 {
		r.MinSimilarity = max(float32(MinTriggerSimilarity), min(float32(MaxTriggerSimilarity), r.MinSimilarity))
	}
	if r.CooldownSec != 0 {
		r.CooldownSec = max(MinTriggerCooldownSec, min(MaxTriggerCooldownSec, r.CooldownSec))
	}
}

// Active reports whether this rule is enabled and bound to a non-empty script path.
func (r TriggerRule) Active() bool {
	return r.Enabled && strings.TrimSpace(r.ScriptPath) != ""
}

// SoundProfile stores one user-enrolled sound, multi-frame DTW sequence, or offline KWS voice word.
type SoundProfile struct {
	Name        string                      `json:"name"`
	Kind        ProfileKind                 `json:"kind,omitempty"`
	BaseClass   string                      `json:"base_class"`
	BuiltinWord string                      `json:"builtin_word,omitempty"`
	CreatedAt   string                      `json:"created_at"`
	Samples     int                         `json:"samples"`
	Embedding   [SoundNetEmbedDim]float32   `json:"embedding"`
	Positives   [][SoundNetEmbedDim]float32 `json:"positives,omitempty"`
	Sequence    [][SoundNetEmbedDim]float32 `json:"sequence,omitempty"`
	Trigger     TriggerRule                 `json:"trigger,omitempty"`
}

// EffectiveKind returns KindSingle when Kind is unset (legacy profiles.json compatibility).
func (p SoundProfile) EffectiveKind() ProfileKind {
	switch p.Kind {
	case KindSequence, KindKeyword:
		return p.Kind
	default:
		return KindSingle
	}
}

// ProfileMatch reports one scored match candidate (single 32D, sequence DTW, or KWS voice word).
type ProfileMatch struct {
	Name          string      `json:"name"`
	Kind          ProfileKind `json:"kind"`
	BaseClass     string      `json:"base_class"`
	Similarity    float32     `json:"similarity"`
	BackgroundSim float32     `json:"background_sim,omitempty"`
	Margin        float32     `json:"margin,omitempty"`
	MinSimilarity float32     `json:"min_similarity"`
	Confident     bool        `json:"confident"`
	TriggerActive bool        `json:"trigger_active,omitempty"`
}

type profileStoreFile struct {
	Version       int                         `json:"version"`
	Profiles      []SoundProfile              `json:"profiles"`
	Background    [][SoundNetEmbedDim]float32 `json:"background,omitempty"`
	KWSBackground [][KWSEmbedDim]float32      `json:"kws_background,omitempty"`
}

// Load reads enrolled profiles (supporting both v2 wrapper object and legacy flat array format).
func (idx *SoundProfileIndex) Load() error {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.path == "" {
		return nil
	}
	data, err := os.ReadFile(idx.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("audioml: read profiles: %w", err)
	}
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, "[") {
		var list []SoundProfile
		if err := json.Unmarshal(data, &list); err != nil {
			return fmt.Errorf("audioml: decode legacy profiles: %w", err)
		}
		if len(list) > MaxSoundProfiles {
			list = list[:MaxSoundProfiles]
		}
		idx.profiles = list
		return nil
	}
	var store profileStoreFile
	if err := json.Unmarshal(data, &store); err != nil {
		return fmt.Errorf("audioml: decode profiles: %w", err)
	}
	if len(store.Profiles) > MaxSoundProfiles {
		store.Profiles = store.Profiles[:MaxSoundProfiles]
	}
	idx.profiles = store.Profiles
	idx.background = store.Background
	idx.kwsBackground = store.KWSBackground
	return nil
}

// Save atomically persists enrolled profiles and room background prototypes with 0600 permissions.
func (idx *SoundProfileIndex) Save() error {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.saveLocked()
}

func (idx *SoundProfileIndex) saveLocked() error {
	if idx.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(idx.path), 0o700); err != nil {
		return fmt.Errorf("audioml: mkdir profiles: %w", err)
	}
	store := profileStoreFile{
		Version:       2,
		Profiles:      idx.profiles,
		Background:    idx.background,
		KWSBackground: idx.kwsBackground,
	}
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return fmt.Errorf("audioml: encode profiles: %w", err)
	}
	tmp := idx.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("audioml: write profiles: %w", err)
	}
	return os.Rename(tmp, idx.path)
}
