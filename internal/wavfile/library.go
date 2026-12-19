package wavfile

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	// MaxRingSamples caps the pre-trigger RAM ring buffer at 240,000 samples (5s @ 48kHz = 480 KB).
	MaxRingSamples = 240_000

	// SourceManual identifies explicit user-initiated recordings stored in recordings/manual/.
	SourceManual = "manual"
	// SourceAnomaly identifies auto-captured anomaly recordings stored in recordings/anomalies/.
	SourceAnomaly = "anomaly_auto"

	// SubdirManual is the subdirectory under Library.Dir() for manual user recordings.
	SubdirManual = "manual"
	// SubdirAnomalies is the subdirectory under Library.Dir() for auto-recorded anomalies.
	SubdirAnomalies = "anomalies"
)

// ErrUnsafeFilename indicates a path traversal or disallowed filename attempt.
var ErrUnsafeFilename = errors.New("wavfile: unsafe filename")

// ClipMeta stores sidecar analysis metadata alongside each saved .wav clip.
type ClipMeta struct {
	Name         string  `json:"name"`
	Path         string  `json:"path"`
	CreatedAt    string  `json:"created_at"`
	SampleRate   int     `json:"sample_rate"`
	DurationSec  float64 `json:"duration_sec"`
	TopClass     string  `json:"top_class"`
	Confidence   float32 `json:"confidence"`
	PeakFreqHz   float32 `json:"peak_freq_hz"`
	RMSDBFS      float32 `json:"rms_dbfs"`
	AnomalyScore float32 `json:"anomaly_score"`
	Source       string  `json:"source"` // "manual" or "anomaly_auto"
}

// PreTriggerRing is a strictly bounded circular PCM16 ring buffer in RAM.
// Zero disk I/O occurs until Snapshot() is explicitly persisted on user SAVE or anomaly confirmation.
type PreTriggerRing struct {
	buf      []int16
	capN     int
	writePos int
	filled   int
}

// NewPreTriggerRing allocates a bounded ring buffer holding up to capacity samples (<= MaxRingSamples).
func NewPreTriggerRing(capacity int) *PreTriggerRing {
	if capacity <= 0 || capacity > MaxRingSamples {
		capacity = MaxRingSamples
	}
	return &PreTriggerRing{
		buf:  make([]int16, capacity),
		capN: capacity,
	}
}

// Reset clears buffered audio samples.
func (r *PreTriggerRing) Reset() {
	r.writePos = 0
	r.filled = 0
}

// Push appends PCM16 samples into the ring buffer, overwriting oldest audio once full.
func (r *PreTriggerRing) Push(samples []int16) {
	for _, s := range samples {
		r.buf[r.writePos] = s
		r.writePos = (r.writePos + 1) % r.capN
		if r.filled < r.capN {
			r.filled++
		}
	}
}

// Snapshot returns up to lastN chronological samples from the ring buffer.
func (r *PreTriggerRing) Snapshot(lastN int) []int16 {
	take := r.filled
	if lastN > 0 && lastN < take {
		take = lastN
	}
	if take == 0 {
		return nil
	}
	out := make([]int16, take)
	start := (r.writePos - take + r.capN) % r.capN
	for i := range take {
		out[i] = r.buf[(start+i)%r.capN]
	}
	return out
}

// Library manages sandboxed .wav recordings and JSON sidecar metadata under a single owned directory.
type Library struct {
	dir string
}

// NewLibrary binds a recording library strictly to dir.
func NewLibrary(dir string) *Library {
	return &Library{dir: dir}
}

// Dir returns the root recordings directory.
func (l *Library) Dir() string { return l.dir }

// SubdirForSource returns the target subdirectory path (manual/ or anomalies/) for a recording source.
func (l *Library) SubdirForSource(source string) string {
	if source == SourceAnomaly {
		return filepath.Join(l.dir, SubdirAnomalies)
	}
	return filepath.Join(l.dir, SubdirManual)
}

// Save writes a WAV recording and its sidecar metadata JSON inside manual/ or anomalies/.
func (l *Library) Save(name string, sr int, samples []int16, meta ClipMeta) (ClipMeta, error) {
	if meta.Source == "" {
		meta.Source = SourceManual
	}
	targetDir := l.SubdirForSource(meta.Source)
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		return ClipMeta{}, fmt.Errorf("wavfile: mkdir library: %w", err)
	}
	clean, err := SanitizeName(name)
	if err != nil {
		return ClipMeta{}, err
	}
	wavName := clean + ".wav"
	wavPath := filepath.Join(targetDir, wavName)
	if err := WriteFile(wavPath, sr, samples); err != nil {
		return ClipMeta{}, err
	}
	meta.Name = wavName
	meta.Path = wavPath
	meta.SampleRate = sr
	meta.DurationSec = float64(len(samples)) / float64(max(1, sr))
	if meta.CreatedAt == "" {
		meta.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if raw, err := json.MarshalIndent(meta, "", "  "); err == nil {
		_ = os.WriteFile(wavPath+".json", append(raw, '\n'), 0o600)
	}
	return meta, nil
}

// List returns all saved recordings across manual/, anomalies/, and any legacy root files, sorted newest-first.
func (l *Library) List() ([]ClipMeta, error) {
	dirs := []struct {
		path          string
		defaultSource string
	}{
		{filepath.Join(l.dir, SubdirManual), SourceManual},
		{filepath.Join(l.dir, SubdirAnomalies), SourceAnomaly},
		{l.dir, SourceManual}, // legacy flat files
	}
	var out []ClipMeta
	seen := make(map[string]struct{})
	for _, d := range dirs {
		entries, err := os.ReadDir(d.path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".wav") {
				continue
			}
			if _, dup := seen[e.Name()]; dup {
				continue
			}
			seen[e.Name()] = struct{}{}
			wavPath := filepath.Join(d.path, e.Name())
			meta := l.loadMeta(wavPath, e.Name(), d.defaultSource)
			out = append(out, meta)
		}
	}
	slices.SortFunc(out, func(a, b ClipMeta) int {
		if c := cmp.Compare(b.CreatedAt, a.CreatedAt); c != 0 {
			return c
		}
		return cmp.Compare(b.Name, a.Name)
	})
	return out, nil
}

// Delete safely removes a single .wav recording and its sidecar inside Library.Dir() (manual/, anomalies/, or root).
func (l *Library) Delete(filename string) error {
	wavPath, err := l.ResolveSafePath(filename)
	if err != nil {
		return err
	}
	if err := os.Remove(wavPath); err != nil {
		return err
	}
	_ = os.Remove(wavPath + ".json")
	return nil
}

// ResolveSafePath resolves a filename strictly within Library.Dir() (checking manual/, anomalies/, then root),
// rejecting any path traversal or subdirectory separators.
func (l *Library) ResolveSafePath(filename string) (string, error) {
	clean, err := SanitizeFilename(filename)
	if err != nil {
		return "", err
	}
	candidates := []string{
		filepath.Join(l.dir, SubdirManual, clean),
		filepath.Join(l.dir, SubdirAnomalies, clean),
		filepath.Join(l.dir, clean),
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return candidates[0], nil
}

func (l *Library) loadMeta(wavPath, name, defaultSource string) ClipMeta {
	var meta ClipMeta
	if raw, err := os.ReadFile(wavPath + ".json"); err == nil {
		if json.Unmarshal(raw, &meta) == nil && meta.Name != "" {
			meta.Path = wavPath
			if meta.Source == "" {
				meta.Source = defaultSource
			}
			return meta
		}
	}
	info, _ := os.Stat(wavPath)
	created := ""
	if info != nil {
		created = info.ModTime().UTC().Format(time.RFC3339)
	}
	if defaultSource == "" {
		defaultSource = SourceManual
	}
	return ClipMeta{
		Name:      name,
		Path:      wavPath,
		CreatedAt: created,
		Source:    defaultSource,
	}
}

// SanitizeName validates a base recording name (without .wav extension).
func SanitizeName(name string) (string, error) {
	s := strings.TrimSpace(strings.TrimSuffix(name, ".wav"))
	if s == "" || strings.ContainsAny(s, "/\\") || strings.Contains(s, "..") {
		return "", fmt.Errorf("%w: %q", ErrUnsafeFilename, name)
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "" {
		return "", fmt.Errorf("%w: %q", ErrUnsafeFilename, name)
	}
	if len(out) > 48 {
		out = out[:48]
	}
	return out, nil
}

// SanitizeFilename validates a .wav filename strictly forbidding traversal or subdirectories.
func SanitizeFilename(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "/\\") || strings.Contains(name, "..") {
		return "", fmt.Errorf("%w: %q", ErrUnsafeFilename, name)
	}
	if filepath.Base(name) != name || !strings.HasSuffix(strings.ToLower(name), ".wav") {
		return "", fmt.Errorf("%w: %q", ErrUnsafeFilename, name)
	}
	return name, nil
}
