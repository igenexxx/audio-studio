package trigger

import (
	"context"
	"time"
)

const (
	// MaxLogEntries bounds persistent JSONL trigger history on microSD.
	MaxLogEntries = 200
	// DefaultExecTimeout caps every triggered script invocation.
	DefaultExecTimeout = 15 * time.Second
	// MaxOutputBytes caps captured combined stdout+stderr per script execution.
	MaxOutputBytes = 4096
	// MaxDisplayOutput bounds single-line output preview stored in Event.Output.
	MaxDisplayOutput = 180
	// ConfirmStreakFrames requires consecutive matching ML frames before firing.
	ConfirmStreakFrames = 2
	// MinTriggerRMSDBFS prevents near-silence frames from triggering scripts.
	MinTriggerRMSDBFS float32 = -65.0
	// MaxConcurrentScripts bounds parallel script subprocesses on 512 MB CM0.
	MaxConcurrentScripts = 2

	StatusOK      = "ok"
	StatusError   = "error"
	StatusTimeout = "timeout"
	StatusInvalid = "invalid"

	SourceMatch = "match"
	SourceTest  = "test"
)

// MatchSample is an immutable snapshot of the acoustic match that triggered a script launch.
type MatchSample struct {
	ProfileName string    `json:"profile_name"`
	BaseClass   string    `json:"base_class"`
	Similarity  float32   `json:"similarity"`
	RMSDBFS     float32   `json:"rms_dbfs"`
	PeakFreqHz  float32   `json:"peak_freq_hz"`
	Timestamp   time.Time `json:"timestamp"`
	Source      string    `json:"source"`
}

// ExecResult carries the outcome of one isolated script launch.
type ExecResult struct {
	ResolvedPath string
	Status       string
	ExitCode     int
	DurationMs   int64
	Output       string
	Error        string
}

// Event is one persisted JSONL log record written strictly when a script is launched.
type Event struct {
	Timestamp   time.Time `json:"timestamp"`
	ProfileName string    `json:"profile_name"`
	BaseClass   string    `json:"base_class,omitempty"`
	Similarity  float32   `json:"similarity"`
	RMSDBFS     float32   `json:"rms_dbfs"`
	PeakFreqHz  float32   `json:"peak_freq_hz"`
	ScriptPath  string    `json:"script_path"`
	Status      string    `json:"status"`
	ExitCode    int       `json:"exit_code"`
	DurationMs  int64     `json:"duration_ms"`
	Output      string    `json:"output,omitempty"`
	Error       string    `json:"error,omitempty"`
	Source      string    `json:"source"`
}

// Executor isolates OS process spawning from trigger evaluation and logging (DI seam).
type Executor interface {
	Execute(ctx context.Context, scriptPath string, sample MatchSample, timeout time.Duration) ExecResult
}
