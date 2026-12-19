package trigger

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"audio-studio/internal/audioml"
)

func TestLogStorePersistCapFilterClear(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "trigger_log.jsonl")
	store := NewLogStore(path, 3)

	// Missing file loads cleanly with zero entries.
	if err := store.Load(); err != nil {
		t.Fatalf("Load missing file: %v", err)
	}
	if store.Count() != 0 {
		t.Fatalf("Count=%d, want 0", store.Count())
	}

	base := time.Date(2026, 11, 24, 15, 0, 0, 0, time.UTC)
	for i := range 5 {
		prof := "Doorbell"
		if i%2 == 1 {
			prof = "PrinterBeep"
		}
		ev := Event{
			Timestamp:   base.Add(time.Duration(i) * time.Second),
			ProfileName: prof,
			Similarity:  0.80 + float32(i)*0.02,
			ScriptPath:  "/tmp/test.sh",
			Status:      StatusOK,
			ExitCode:    0,
			Source:      SourceMatch,
		}
		if err := store.Append(ev); err != nil {
			t.Fatalf("Append %d: %v", i, err)
		}
	}

	if store.Count() != 3 {
		t.Fatalf("Count=%d, want cap 3", store.Count())
	}
	// Reload from disk and verify newest-first order + corrupt line tolerance.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("{corrupt json line\n\n")
	_ = f.Close()

	reloaded := NewLogStore(path, 3)
	if err := reloaded.Load(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	all := reloaded.List(10, "")
	if len(all) != 3 {
		t.Fatalf("reloaded len=%d, want 3", len(all))
	}
	if !all[0].Timestamp.After(all[1].Timestamp) {
		t.Fatalf("expected newest-first order: %v vs %v", all[0].Timestamp, all[1].Timestamp)
	}

	filtered := reloaded.List(10, "printerbeep")
	if len(filtered) != 1 || filtered[0].ProfileName != "PrinterBeep" {
		t.Fatalf("unexpected filtered result: %+v", filtered)
	}

	if err := reloaded.Clear(); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if reloaded.Count() != 0 {
		t.Fatalf("Count after Clear=%d, want 0", reloaded.Count())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected file removed after Clear, got err=%v", err)
	}
}

func TestResolveScriptPathAndOSExecutor(t *testing.T) {
	dir := t.TempDir()
	okScript := filepath.Join(dir, "ok.sh")
	if err := os.WriteFile(okScript, []byte("#!/bin/sh\necho \"PROF=$AUDIO_STUDIO_PROFILE SIM=$AUDIO_STUDIO_SIMILARITY SRC=$AUDIO_STUDIO_SOURCE\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	failScript := filepath.Join(dir, "fail.sh")
	if err := os.WriteFile(failScript, []byte("#!/bin/sh\necho \"boom\" >&2\nexit 7\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	noExecScript := filepath.Join(dir, "noexec.sh")
	if err := os.WriteFile(noExecScript, []byte("#!/bin/sh\necho hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hangScript := filepath.Join(dir, "hang.sh")
	if err := os.WriteFile(hangScript, []byte("#!/bin/sh\nsleep 10\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	chattyScript := filepath.Join(dir, "chatty.sh")
	if err := os.WriteFile(chattyScript, []byte("#!/bin/sh\nhead -c 20000 /dev/zero | tr '\\0' 'A'\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		path     string
		timeout  time.Duration
		wantStat string
		wantCode int
		wantSub  string
	}{
		{"empty path", "", time.Second, StatusInvalid, -1, "empty"},
		{"nul byte", "/tmp/a\x00b", time.Second, StatusInvalid, -1, "NUL"},
		{"missing file", filepath.Join(dir, "nope.sh"), time.Second, StatusInvalid, -1, "not found"},
		{"directory", dir, time.Second, StatusInvalid, -1, "directory"},
		{"not executable", noExecScript, time.Second, StatusInvalid, -1, "chmod +x"},
		{"ok with env", okScript, 2 * time.Second, StatusOK, 0, "PROF=Doorbell SIM=0.9100 SRC=match"},
		{"non-zero exit", failScript, 2 * time.Second, StatusError, 7, "boom"},
		{"timeout pgid kill", hangScript, 150 * time.Millisecond, StatusTimeout, -1, "timed out"},
		{"output capped", chattyScript, 2 * time.Second, StatusOK, 0, "AAAA"},
	}

	exec := NewOSExecutor()
	sample := MatchSample{
		ProfileName: "Doorbell",
		BaseClass:   "Doorbell_Chime",
		Similarity:  0.91,
		RMSDBFS:     -22.5,
		PeakFreqHz:  880,
		Timestamp:   time.Now().UTC(),
		Source:      SourceMatch,
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := exec.Execute(context.Background(), tc.path, sample, tc.timeout)
			if res.Status != tc.wantStat {
				t.Fatalf("status=%q, want %q (err=%q out=%q)", res.Status, tc.wantStat, res.Error, res.Output)
			}
			if res.ExitCode != tc.wantCode {
				t.Fatalf("exitCode=%d, want %d", res.ExitCode, tc.wantCode)
			}
			combined := res.Output + " " + res.Error
			if !strings.Contains(combined, tc.wantSub) {
				t.Fatalf("expected %q in %q", tc.wantSub, combined)
			}
			if len(res.Output) > MaxDisplayOutput {
				t.Fatalf("output preview len=%d exceeds %d", len(res.Output), MaxDisplayOutput)
			}
		})
	}
}

type stubExecutor struct {
	mu    sync.Mutex
	calls []MatchSample
	delay time.Duration
}

func (s *stubExecutor) Execute(_ context.Context, scriptPath string, sample MatchSample, _ time.Duration) ExecResult {
	if s.delay > 0 {
		time.Sleep(s.delay)
	}
	s.mu.Lock()
	s.calls = append(s.calls, sample)
	s.mu.Unlock()
	return ExecResult{
		ResolvedPath: scriptPath,
		Status:       StatusOK,
		ExitCode:     0,
		DurationMs:   5,
		Output:       "ran " + sample.ProfileName,
	}
}

func (s *stubExecutor) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

func TestDispatcherDebounceCooldownArmedAndTestFire(t *testing.T) {
	stub := &stubExecutor{}
	store := NewLogStore(filepath.Join(t.TempDir(), "log.jsonl"), 10)
	disp := NewDispatcher(stub, store)

	now := time.Date(2026, 11, 24, 16, 0, 0, 0, time.UTC)
	disp.nowFn = func() time.Time { return now }

	profiles := []audioml.SoundProfile{
		{
			Name:      "Bell",
			BaseClass: "Doorbell_Chime",
			Trigger: audioml.TriggerRule{
				ScriptPath:    "/tmp/bell.sh",
				Enabled:       true,
				MinSimilarity: 0.80,
				CooldownSec:   10,
			},
		},
	}
	matchOK := []audioml.ProfileMatch{{Name: "Bell", Similarity: 0.88, Confident: true, TriggerActive: true}}
	matchWeak := []audioml.ProfileMatch{{Name: "Bell", Similarity: 0.72, Confident: false, TriggerActive: true}}
	ctx := context.Background()

	// Unarmed (not on Sound Match screen) MUST NOT fire or log.
	disp.Evaluate(ctx, profiles, matchOK, -25, 880, false)
	disp.Evaluate(ctx, profiles, matchOK, -25, 880, false)
	disp.WaitIdle()
	if stub.count() != 0 || store.Count() != 0 {
		t.Fatalf("unarmed fired: calls=%d logs=%d", stub.count(), store.Count())
	}

	// Below RMS floor MUST NOT fire.
	disp.Evaluate(ctx, profiles, matchOK, -72, 880, true)
	disp.Evaluate(ctx, profiles, matchOK, -72, 880, true)
	disp.WaitIdle()
	if stub.count() != 0 {
		t.Fatalf("low RMS fired: calls=%d", stub.count())
	}

	// Single frame below ConfirmStreakFrames (2) MUST NOT fire; weak frame resets streak.
	disp.Evaluate(ctx, profiles, matchOK, -25, 880, true)
	disp.Evaluate(ctx, profiles, matchWeak, -25, 880, true)
	disp.Evaluate(ctx, profiles, matchOK, -25, 880, true)
	disp.WaitIdle()
	if stub.count() != 0 {
		t.Fatalf("non-consecutive streak fired: calls=%d", stub.count())
	}

	// Second consecutive frame fires once and logs 1 entry!
	disp.Evaluate(ctx, profiles, matchOK, -25, 880, true)
	disp.WaitIdle()
	if stub.count() != 1 || store.Count() != 1 {
		t.Fatalf("expected 1 fire & 1 log, got calls=%d logs=%d", stub.count(), store.Count())
	}

	// Inside 10s cooldown MUST NOT re-fire.
	now = now.Add(5 * time.Second)
	disp.Evaluate(ctx, profiles, matchOK, -25, 880, true)
	disp.Evaluate(ctx, profiles, matchOK, -25, 880, true)
	disp.WaitIdle()
	if stub.count() != 1 {
		t.Fatalf("cooldown violated: calls=%d", stub.count())
	}

	// After cooldown expires, 2 consecutive frames fire again.
	now = now.Add(6 * time.Second)
	disp.Evaluate(ctx, profiles, matchOK, -25, 880, true)
	disp.Evaluate(ctx, profiles, matchOK, -25, 880, true)
	disp.WaitIdle()
	if stub.count() != 2 || store.Count() != 2 {
		t.Fatalf("expected 2nd fire after cooldown, got calls=%d logs=%d", stub.count(), store.Count())
	}

	// Manual FireTest logs with SourceTest and increments LatestEvent sequence.
	ev := disp.FireTest(ctx, profiles[0])
	if ev.Source != SourceTest || ev.Status != StatusOK {
		t.Fatalf("unexpected FireTest event: %+v", ev)
	}
	latest, seq := disp.LatestEvent()
	if seq != 3 || latest.Source != SourceTest {
		t.Fatalf("unexpected LatestEvent: seq=%d ev=%+v", seq, latest)
	}
}

func TestResolveHomeExpansionAndMemoryLogStore(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	s := filepath.Join(fakeHome, "my.sh")
	if err := os.WriteFile(s, []byte("#!/bin/sh\necho home\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := ResolveScriptPath("~/my.sh")
	if err != nil || got != s {
		t.Fatalf("ResolveScriptPath(~/my.sh) = (%q, %v), want %q", got, err, s)
	}
	if _, err := ResolveScriptPath("~"); err == nil {
		t.Fatal("expected error for directory ~")
	}
	mem := NewLogStore("", 0)
	if mem.Path() != "" || mem.Load() != nil || mem.Clear() != nil {
		t.Fatal("memory-only LogStore helpers failed")
	}
	if err := mem.Append(Event{ProfileName: "A", Status: StatusOK}); err != nil {
		t.Fatal(err)
	}
	if len(mem.List(1, "")) != 1 {
		t.Fatalf("expected 1 item from memory store")
	}
}
