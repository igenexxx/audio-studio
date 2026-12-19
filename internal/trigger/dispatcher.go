package trigger

import (
	"context"
	"strings"
	"sync"
	"time"

	"audio-studio/internal/audioml"
)

// Dispatcher debounces live custom-profile matches, enforces per-profile cooldowns,
// executes bound scripts asynchronously off the audio/UI threads, and logs launches.
type Dispatcher struct {
	exec    Executor
	logs    *LogStore
	timeout time.Duration
	sem     chan struct{}
	wg      sync.WaitGroup

	mu         sync.Mutex
	streaks    map[string]int
	lastFired  map[string]time.Time
	latestEv   Event
	latestSeq  uint64
	nowFn      func() time.Time
}

// NewDispatcher wires a script Executor and persistent LogStore via DI.
func NewDispatcher(exec Executor, logs *LogStore) *Dispatcher {
	if exec == nil {
		exec = NewOSExecutor()
	}
	if logs == nil {
		logs = NewLogStore("", MaxLogEntries)
	}
	return &Dispatcher{
		exec:      exec,
		logs:      logs,
		timeout:   DefaultExecTimeout,
		sem:       make(chan struct{}, MaxConcurrentScripts),
		streaks:   make(map[string]int),
		lastFired: make(map[string]time.Time),
		nowFn:     time.Now,
	}
}

// Logs exposes the underlying persistent LogStore.
func (d *Dispatcher) Logs() *LogStore { return d.logs }

// LatestEvent returns the most recently completed script-launch Event and its monotonic sequence ID.
func (d *Dispatcher) LatestEvent() (Event, uint64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.latestEv, d.latestSeq
}

// ResetStreaks clears consecutive match streaks (called when leaving Sound Match or muting).
func (d *Dispatcher) ResetStreaks() {
	d.mu.Lock()
	clear(d.streaks)
	d.mu.Unlock()
}

// WaitIdle blocks until all currently running async trigger scripts finish.
func (d *Dispatcher) WaitIdle() {
	d.wg.Wait()
}

// Evaluate inspects live 32D profile matches and launches any eligible bound script asynchronously.
// Non-matching or unarmed frames are never logged; logs are written strictly on script launch.
func (d *Dispatcher) Evaluate(
	ctx context.Context,
	profiles []audioml.SoundProfile,
	matches []audioml.ProfileMatch,
	rmsDBFS, peakHz float32,
	armed bool,
) {
	if !armed || len(profiles) == 0 || len(matches) == 0 || rmsDBFS < MinTriggerRMSDBFS {
		d.ResetStreaks()
		return
	}

	top := matches[0]
	prof, ok := findProfile(profiles, top.Name)
	if !ok || !prof.Trigger.Active() || !top.Confident || top.Similarity < prof.Trigger.EffectiveMinSimilarity() {
		d.ResetStreaks()
		return
	}

	reqStreak := ConfirmStreakFrames
	if prof.EffectiveKind() == audioml.KindSequence || prof.EffectiveKind() == audioml.KindKeyword {
		reqStreak = 1
	}

	now := d.nowFn()
	key := strings.ToLower(prof.Name)

	d.mu.Lock()
	// Reset streaks for all other profiles so only consecutive matches of this profile count.
	for k := range d.streaks {
		if k != key {
			delete(d.streaks, k)
		}
	}
	d.streaks[key]++
	if d.streaks[key] < reqStreak {
		d.mu.Unlock()
		return
	}
	if last, exists := d.lastFired[key]; exists && now.Sub(last) < prof.Trigger.EffectiveCooldown() {
		d.mu.Unlock()
		return
	}
	// Try to acquire concurrency slot without blocking the audio worker thread.
	select {
	case d.sem <- struct{}{}:
	default:
		d.mu.Unlock()
		return
	}
	d.lastFired[key] = now
	d.streaks[key] = 0
	d.wg.Add(1)
	d.mu.Unlock()

	sample := MatchSample{
		ProfileName: prof.Name,
		BaseClass:   prof.BaseClass,
		Similarity:  top.Similarity,
		RMSDBFS:     rmsDBFS,
		PeakFreqHz:  peakHz,
		Timestamp:   now.UTC(),
		Source:      SourceMatch,
	}
	scriptPath := prof.Trigger.ScriptPath

	go func() {
		defer d.wg.Done()
		defer func() { <-d.sem }()
		d.runAndLog(ctx, scriptPath, sample)
	}()
}

// FireTest synchronously runs a profile's bound script once and logs the launch event.
func (d *Dispatcher) FireTest(ctx context.Context, prof audioml.SoundProfile) Event {
	sample := MatchSample{
		ProfileName: prof.Name,
		BaseClass:   prof.BaseClass,
		Similarity:  1.0,
		RMSDBFS:     0,
		PeakFreqHz:  0,
		Timestamp:   d.nowFn().UTC(),
		Source:      SourceTest,
	}
	return d.runAndLog(ctx, prof.Trigger.ScriptPath, sample)
}

func (d *Dispatcher) runAndLog(ctx context.Context, scriptPath string, sample MatchSample) Event {
	res := d.exec.Execute(ctx, scriptPath, sample, d.timeout)
	ev := Event{
		Timestamp:   sample.Timestamp,
		ProfileName: sample.ProfileName,
		BaseClass:   sample.BaseClass,
		Similarity:  sample.Similarity,
		RMSDBFS:     sample.RMSDBFS,
		PeakFreqHz:  sample.PeakFreqHz,
		ScriptPath:  scriptPath,
		Status:      res.Status,
		ExitCode:    res.ExitCode,
		DurationMs:  res.DurationMs,
		Output:      res.Output,
		Error:       res.Error,
		Source:      sample.Source,
	}
	_ = d.logs.Append(ev)

	d.mu.Lock()
	d.latestEv = ev
	d.latestSeq++
	d.mu.Unlock()
	return ev
}

func findProfile(profiles []audioml.SoundProfile, name string) (audioml.SoundProfile, bool) {
	for _, p := range profiles {
		if strings.EqualFold(p.Name, name) {
			return p, true
		}
	}
	return audioml.SoundProfile{}, false
}
