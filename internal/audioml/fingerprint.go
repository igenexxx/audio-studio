package audioml

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// SoundProfileIndex manages persistent 32D sound profiles, sequences, KWS words, and background contrast vectors.
type SoundProfileIndex struct {
	mu            sync.RWMutex
	path          string
	profiles      []SoundProfile
	background    [][SoundNetEmbedDim]float32
	kwsBackground [][KWSEmbedDim]float32
}

// NewSoundProfileIndex creates an index backed by JSON file path (empty path = memory only).
func NewSoundProfileIndex(path string) *SoundProfileIndex {
	return &SoundProfileIndex{path: path}
}

// List returns a copy of all enrolled custom acoustic profiles.
func (idx *SoundProfileIndex) List() []SoundProfile {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	out := make([]SoundProfile, len(idx.profiles))
	copy(out, idx.profiles)
	return out
}

// HasBackground reports whether room ambient contrast prototypes are calibrated.
func (idx *SoundProfileIndex) HasBackground() bool {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return len(idx.background) > 0 || len(idx.kwsBackground) > 0
}

// BackgroundCount returns the number of stored SoundNet and KWS room background prototypes.
func (idx *SoundProfileIndex) BackgroundCount() (envCount, kwsCount int) {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return len(idx.background), len(idx.kwsBackground)
}

// HasKeywordProfiles reports whether at least one KWS voice profile is enrolled.
func (idx *SoundProfileIndex) HasKeywordProfiles() bool {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	for _, p := range idx.profiles {
		if p.EffectiveKind() == KindKeyword {
			return true
		}
	}
	return false
}

// SetBackground stores normalized room noise prototypes for Background Contrast rejection.
func (idx *SoundProfileIndex) SetBackground(envBg [][SoundNetEmbedDim]float32, kwsBg [][KWSEmbedDim]float32) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.background = capNormalizedVecs(envBg, MaxBackgroundSamples)
	idx.kwsBackground = capNormalizedVecs(kwsBg, MaxBackgroundSamples)
	return idx.saveLocked()
}

// Enroll adds or refines a single-frame 32D SoundNet profile and records the positive exemplar for Auto-Threshold.
func (idx *SoundProfileIndex) Enroll(name, baseClass string, emb [SoundNetEmbedDim]float32) error {
	return idx.enrollTyped(name, KindSingle, baseClass, "", emb, nil)
}

// EnrollSequence stores a multi-frame temporal 32D sound pattern (2-3 s) for Subsequence DTW matching.
func (idx *SoundProfileIndex) EnrollSequence(name, baseClass string, seq [][SoundNetEmbedDim]float32) error {
	if len(seq) < MinSequenceFrames {
		return fmt.Errorf("audioml: sequence requires at least %d frames, got %d", MinSequenceFrames, len(seq))
	}
	if len(seq) > MaxSequenceFrames {
		seq = seq[:MaxSequenceFrames]
	}
	cleanSeq := make([][SoundNetEmbedDim]float32, len(seq))
	var meanVec [SoundNetEmbedDim]float32
	for i, v := range seq {
		cleanSeq[i] = normalizeVec32(v)
		for d := range SoundNetEmbedDim {
			meanVec[d] += cleanSeq[i][d]
		}
	}
	return idx.enrollTyped(name, KindSequence, baseClass, "", normalizeVec32(meanVec), cleanSeq)
}

// EnrollKeyword registers either a built-in Speech Commands word or a custom 32D KWS Few-Shot voice wake-word.
func (idx *SoundProfileIndex) EnrollKeyword(name, builtinWord string, emb [KWSEmbedDim]float32) error {
	bw := strings.ToLower(strings.TrimSpace(builtinWord))
	base := "KWS_Custom"
	if bw != "" {
		base = "KWS:" + bw
	}
	return idx.enrollTyped(name, KindKeyword, base, bw, emb, nil)
}

func (idx *SoundProfileIndex) enrollTyped(
	name string,
	kind ProfileKind,
	baseClass, builtinWord string,
	emb [SoundNetEmbedDim]float32,
	seq [][SoundNetEmbedDim]float32,
) error {
	clean := sanitizeProfileName(name)
	if clean == "" {
		return fmt.Errorf("audioml: empty profile name")
	}
	normEmb := normalizeVec32(emb)
	idx.mu.Lock()
	defer idx.mu.Unlock()
	for i := range idx.profiles {
		if strings.EqualFold(idx.profiles[i].Name, clean) {
			p := &idx.profiles[i]
			p.Kind = kind
			if builtinWord != "" {
				p.BuiltinWord = builtinWord
			}
			if len(seq) > 0 {
				p.Sequence = seq
			}
			if normEmb != ([SoundNetEmbedDim]float32{}) {
				w := float32(max(1, p.Samples))
				var avg [SoundNetEmbedDim]float32
				for d := range SoundNetEmbedDim {
					avg[d] = (p.Embedding[d]*w + normEmb[d]) / (w + 1)
				}
				p.Embedding = normalizeVec32(avg)
				if len(p.Positives) < MaxPositiveSamples {
					p.Positives = append(p.Positives, normEmb)
				}
			}
			p.Samples++
			if baseClass != "" {
				p.BaseClass = baseClass
			}
			return idx.saveLocked()
		}
	}
	if len(idx.profiles) >= MaxSoundProfiles {
		return fmt.Errorf("audioml: max %d profiles reached", MaxSoundProfiles)
	}
	var pos [][SoundNetEmbedDim]float32
	if normEmb != ([SoundNetEmbedDim]float32{}) {
		pos = [][SoundNetEmbedDim]float32{normEmb}
	}
	idx.profiles = append(idx.profiles, SoundProfile{
		Name:        clean,
		Kind:        kind,
		BaseClass:   baseClass,
		BuiltinWord: builtinWord,
		CreatedAt:   time.Now().UTC().Format(time.RFC3339),
		Samples:     1,
		Embedding:   normEmb,
		Positives:   pos,
		Sequence:    seq,
	})
	return idx.saveLocked()
}

// Get returns a copy of the enrolled profile matching name (case-insensitive).
func (idx *SoundProfileIndex) Get(name string) (SoundProfile, bool) {
	clean := sanitizeProfileName(name)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	for _, p := range idx.profiles {
		if strings.EqualFold(p.Name, clean) {
			return p, true
		}
	}
	return SoundProfile{}, false
}

// SetTrigger updates the TriggerRule for an enrolled profile and persists atomically.
func (idx *SoundProfileIndex) SetTrigger(name string, rule TriggerRule) error {
	clean := sanitizeProfileName(name)
	if clean == "" {
		return fmt.Errorf("audioml: empty profile name")
	}
	rule.Sanitize()
	idx.mu.Lock()
	defer idx.mu.Unlock()
	for i := range idx.profiles {
		if strings.EqualFold(idx.profiles[i].Name, clean) {
			idx.profiles[i].Trigger = rule
			return idx.saveLocked()
		}
	}
	return os.ErrNotExist
}

// AutoCalibrateThreshold computes and persists an optimal cosine threshold from positive exemplars & room background.
func (idx *SoundProfileIndex) AutoCalibrateThreshold(name string) (thresh, minPos, maxBg float32, err error) {
	clean := sanitizeProfileName(name)
	idx.mu.Lock()
	defer idx.mu.Unlock()
	for i := range idx.profiles {
		if !strings.EqualFold(idx.profiles[i].Name, clean) {
			continue
		}
		p := &idx.profiles[i]
		minPos = float32(0.86)
		if len(p.Positives) >= 2 {
			minPos = 1.0
			for _, v := range p.Positives {
				if s := CosineSim32(v, p.Embedding); s < minPos {
					minPos = s
				}
			}
		}
		bgSet := idx.background
		if p.EffectiveKind() == KindKeyword {
			bgSet = idx.kwsBackground
		}
		maxBg = float32(0.56)
		if len(bgSet) > 0 {
			if p.EffectiveKind() == KindSequence && len(p.Sequence) >= MinSequenceFrames {
				maxBg = SequenceBackgroundSim(p.Sequence, bgSet)
			} else {
				maxBg = maxCosineToSet(p.Embedding, bgSet)
			}
		}
		opt := float32(0.5*(minPos+maxBg) + 0.03)
		if minPos <= maxBg+0.08 {
			opt = maxBg + 0.08
		}
		pct := math.Round(float64(max(float32(0.62), min(float32(0.94), opt)))*50.0) * 2.0
		thresh = float32(pct / 100.0)
		p.Trigger.MinSimilarity = thresh
		return thresh, minPos, maxBg, idx.saveLocked()
	}
	return 0, 0, 0, os.ErrNotExist
}

// Delete removes an enrolled profile by name.
func (idx *SoundProfileIndex) Delete(name string) error {
	clean := sanitizeProfileName(name)
	idx.mu.Lock()
	defer idx.mu.Unlock()
	before := len(idx.profiles)
	idx.profiles = slices.DeleteFunc(idx.profiles, func(p SoundProfile) bool {
		return strings.EqualFold(p.Name, clean)
	})
	if len(idx.profiles) == before {
		return os.ErrNotExist
	}
	return idx.saveLocked()
}
