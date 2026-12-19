package trigger

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// OSExecutor runs validated executable scripts directly (never via sh -c) with process-group timeouts.
type OSExecutor struct{}

// NewOSExecutor returns the default Linux process executor.
func NewOSExecutor() *OSExecutor { return &OSExecutor{} }

// ResolveScriptPath expands leading ~/ and verifies the target is a regular executable file.
func ResolveScriptPath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", errors.New("script path is empty")
	}
	if strings.ContainsRune(p, '\x00') {
		return "", errors.New("script path contains NUL byte")
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home dir: %w", err)
		}
		if p == "~" {
			p = home
		} else {
			p = filepath.Join(home, p[2:])
		}
	}
	cleaned := filepath.Clean(p)
	info, err := os.Stat(cleaned)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cleaned, errors.New("script file not found")
		}
		return cleaned, fmt.Errorf("stat script: %w", err)
	}
	if info.IsDir() {
		return cleaned, errors.New("script path is a directory")
	}
	if info.Mode()&0o111 == 0 {
		return cleaned, errors.New("script not executable (run chmod +x)")
	}
	return cleaned, nil
}

// Execute launches scriptPath directly with AUDIO_STUDIO_* env vars, a hard pgid timeout, and 4 KB output cap.
func (OSExecutor) Execute(ctx context.Context, scriptPath string, sample MatchSample, timeout time.Duration) ExecResult {
	start := time.Now()
	resolved, err := ResolveScriptPath(scriptPath)
	if err != nil {
		return ExecResult{
			ResolvedPath: resolved,
			Status:       StatusInvalid,
			ExitCode:     -1,
			DurationMs:   time.Since(start).Milliseconds(),
			Error:        err.Error(),
		}
	}
	if timeout <= 0 {
		timeout = DefaultExecTimeout
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.Command(resolved)
	cmd.Dir = filepath.Dir(resolved)
	cmd.Env = buildScriptEnv(sample)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	outBuf := &limitedBuffer{limit: MaxOutputBytes}
	cmd.Stdout = outBuf
	cmd.Stderr = outBuf

	if err := cmd.Start(); err != nil {
		return ExecResult{
			ResolvedPath: resolved,
			Status:       StatusError,
			ExitCode:     -1,
			DurationMs:   time.Since(start).Milliseconds(),
			Error:        err.Error(),
		}
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	var waitErr error
	timedOut := false
	select {
	case waitErr = <-done:
	case <-tctx.Done():
		timedOut = errors.Is(tctx.Err(), context.DeadlineExceeded)
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		waitErr = <-done
	}

	res := ExecResult{
		ResolvedPath: resolved,
		DurationMs:   time.Since(start).Milliseconds(),
		Output:       sanitizeOutputPreview(outBuf.String()),
	}
	if timedOut {
		res.Status = StatusTimeout
		res.ExitCode = -1
		res.Error = fmt.Sprintf("script timed out after %s", timeout.Round(time.Millisecond))
		return res
	}
	if waitErr == nil {
		res.Status = StatusOK
		res.ExitCode = 0
		return res
	}
	res.Status = StatusError
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
	} else {
		res.ExitCode = -1
	}
	res.Error = waitErr.Error()
	return res
}

func buildScriptEnv(s MatchSample) []string {
	ts := s.Timestamp
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	src := s.Source
	if src == "" {
		src = SourceMatch
	}
	return append(os.Environ(),
		"AUDIO_STUDIO_PROFILE="+s.ProfileName,
		"AUDIO_STUDIO_BASE_CLASS="+s.BaseClass,
		fmt.Sprintf("AUDIO_STUDIO_SIMILARITY=%.4f", s.Similarity),
		fmt.Sprintf("AUDIO_STUDIO_RMS_DBFS=%.2f", s.RMSDBFS),
		fmt.Sprintf("AUDIO_STUDIO_PEAK_HZ=%.1f", s.PeakFreqHz),
		"AUDIO_STUDIO_TIMESTAMP="+ts.UTC().Format(time.RFC3339),
		"AUDIO_STUDIO_SOURCE="+src,
	)
}

func sanitizeOutputPreview(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var last string
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if t != "" {
			last = t
		}
	}
	if len(last) > MaxDisplayOutput {
		return last[:MaxDisplayOutput-1] + "."
	}
	return last
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	origLen := len(p)
	remain := b.limit - b.buf.Len()
	if remain > 0 {
		if len(p) > remain {
			p = p[:remain]
		}
		_, _ = b.buf.Write(p)
	}
	return origLen, nil
}

func (b *limitedBuffer) String() string { return b.buf.String() }
