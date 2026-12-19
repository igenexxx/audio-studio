package trigger

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// LogStore persists script-launch Events as bounded JSONL (newest-first in memory).
type LogStore struct {
	mu         sync.RWMutex
	path       string
	maxEntries int
	entries    []Event
}

// NewLogStore creates a persistent trigger log store (empty path = memory only).
func NewLogStore(path string, maxEntries int) *LogStore {
	if maxEntries <= 0 {
		maxEntries = MaxLogEntries
	}
	return &LogStore{
		path:       path,
		maxEntries: maxEntries,
	}
}

// Path returns the configured JSONL file path.
func (s *LogStore) Path() string { return s.path }

// Load reads existing JSONL trigger events from disk, skipping malformed lines gracefully.
func (s *LogStore) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path == "" {
		return nil
	}
	f, err := os.Open(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.entries = nil
			return nil
		}
		return fmt.Errorf("trigger: open log: %w", err)
	}
	defer f.Close()

	var chron []Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 8192), 64*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var ev Event
		if err := json.Unmarshal(line, &ev); err != nil {
			continue
		}
		chron = append(chron, ev)
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("trigger: scan log: %w", err)
	}
	if len(chron) > s.maxEntries {
		chron = chron[len(chron)-s.maxEntries:]
	}
	s.entries = make([]Event, len(chron))
	for i := range chron {
		s.entries[len(chron)-1-i] = chron[i]
	}
	return nil
}

// Append records one script-launch Event in memory and persists it to disk.
func (s *LogStore) Append(ev Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.entries = append([]Event{ev}, s.entries...)
	trimmed := false
	if len(s.entries) > s.maxEntries {
		s.entries = s.entries[:s.maxEntries]
		trimmed = true
	}
	if s.path == "" {
		return nil
	}
	if trimmed {
		return s.rewriteLocked()
	}
	return s.appendLineLocked(ev)
}

// List returns up to limit newest-first events, optionally filtered by profile name.
func (s *LogStore) List(limit int, profileFilter string) []Event {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.entries) == 0 {
		return nil
	}
	filter := strings.TrimSpace(profileFilter)
	out := make([]Event, 0, min(len(s.entries), max(1, limit)))
	for _, ev := range s.entries {
		if filter != "" && !strings.EqualFold(ev.ProfileName, filter) {
			continue
		}
		out = append(out, ev)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// Count returns the total number of stored trigger launch events.
func (s *LogStore) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.entries)
}

// Clear removes all trigger launch events from memory and truncates the JSONL file.
func (s *LogStore) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = nil
	if s.path == "" {
		return nil
	}
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("trigger: clear log: %w", err)
	}
	return nil
}

func (s *LogStore) appendLineLocked(ev Event) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("trigger: mkdir log dir: %w", err)
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("trigger: encode event: %w", err)
	}
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("trigger: open log append: %w", err)
	}
	_, werr := f.Write(append(raw, '\n'))
	cerr := f.Close()
	if werr != nil {
		return fmt.Errorf("trigger: append log: %w", werr)
	}
	return cerr
}

func (s *LogStore) rewriteLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("trigger: mkdir log dir: %w", err)
	}
	var buf bytes.Buffer
	// Write chronological order (oldest -> newest) so tail/cat on SSH reads naturally.
	for i := len(s.entries) - 1; i >= 0; i-- {
		raw, err := json.Marshal(s.entries[i])
		if err != nil {
			return fmt.Errorf("trigger: encode event: %w", err)
		}
		buf.Write(raw)
		buf.WriteByte('\n')
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return fmt.Errorf("trigger: write temp log: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("trigger: rename log: %w", err)
	}
	return nil
}
