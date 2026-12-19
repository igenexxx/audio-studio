package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"sync"
)

// LinuxTransport drives CardputerZero ES8389 ALSA (hw:1,0) and PipeWire (pw-cat / pw-play)
// with zero CGO and zero shell invocation (strict exec.CommandContext argv arrays).
type LinuxTransport struct {
	mu           sync.Mutex
	alsaCard     string
	alsaDev      string
	gainDB       int
	speakerVol   int
	alcEnabled   bool
	backendLabel string
}

// NewLinuxTransport constructs a hardware transport targeting CardputerZero ES8389 (card 1, dev 0).
func NewLinuxTransport() *LinuxTransport {
	return &LinuxTransport{
		alsaCard:     "1",
		alsaDev:      "hw:1,0",
		gainDB:       36,
		speakerVol:   85,
		alcEnabled:   false,
		backendLabel: "ES8389",
	}
}

// IsSim returns false for real Linux hardware.
func (t *LinuxTransport) IsSim() bool { return false }

// OpenCapture opens a live S16_LE stereo PCM capture stream.
// Enforces the True-Ultrasonic Route Invariant: 96 kHz opens direct ALSA hw:1,0 first.
func (t *LinuxTransport) OpenCapture(ctx context.Context, cfg CaptureConfig) (*CaptureStream, error) {
	sr := cfg.SampleRate
	if sr != 16000 && sr != 48000 && sr != 96000 {
		sr = 48000
	}
	if sr == 96000 || cfg.PreferDirectALSA {
		if st, err := t.openArecord(ctx, t.alsaDev, sr); err == nil {
			t.setBackendLabel("ES8389")
			return st, nil
		}
		if sr == 96000 {
			// Fallback to 48 kHz PipeWire and explicitly flag UltrasonicOK=false (48k-LIM badge).
			if st, err := t.openPipeWire(ctx, 48000); err == nil {
				st.UltrasonicOK = false
				t.setBackendLabel("PW-48K")
				return st, nil
			}
		}
	}
	if st, err := t.openPipeWire(ctx, sr); err == nil {
		t.setBackendLabel("PW")
		return st, nil
	}
	if st, err := t.openArecord(ctx, "plughw:1,0", sr); err == nil {
		t.setBackendLabel("ES8389")
		return st, nil
	}
	return nil, fmt.Errorf("audio: failed to open PipeWire or ALSA capture at %d Hz", sr)
}

func (t *LinuxTransport) openArecord(ctx context.Context, dev string, sr int) (*CaptureStream, error) {
	if _, err := exec.LookPath("arecord"); err != nil {
		return nil, err
	}
	cctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(cctx, "arecord",
		"-D", dev,
		"-r", strconv.Itoa(sr),
		"-f", "S16_LE",
		"-c", "2",
		"-t", "raw",
		"-q",
		"-",
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	return &CaptureStream{
		Reader:       &procReadCloser{rc: stdout, cmd: cmd, cancel: cancel},
		SampleRate:   sr,
		Channels:     2,
		BackendLabel: "ES8389",
		UltrasonicOK: sr >= 96000,
	}, nil
}

func (t *LinuxTransport) openPipeWire(ctx context.Context, sr int) (*CaptureStream, error) {
	if _, err := exec.LookPath("pw-cat"); err != nil {
		return nil, err
	}
	cctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(cctx, "pw-cat",
		"--record",
		"--raw",
		"--rate", strconv.Itoa(sr),
		"--channels", "2",
		"--format", "s16",
		"-",
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	return &CaptureStream{
		Reader:       &procReadCloser{rc: stdout, cmd: cmd, cancel: cancel},
		SampleRate:   sr,
		Channels:     2,
		BackendLabel: "PW",
		UltrasonicOK: false,
	}, nil
}

// OpenDuplexOut opens a clock-locked stereo S16_LE playback stream compatible with simultaneous capture.
// At 96 kHz it opens direct ALSA hw:1,0 so ES8389 runs true full-duplex without PipeWire clock conflict.
func (t *LinuxTransport) OpenDuplexOut(ctx context.Context, sampleRate int) (DuplexOut, error) {
	if sampleRate <= 0 {
		sampleRate = 48000
	}
	cctx, cancel := context.WithCancel(ctx)
	var cmd *exec.Cmd
	if sampleRate >= 96000 {
		if _, err := exec.LookPath("aplay"); err != nil {
			cancel()
			return nil, err
		}
		cmd = exec.CommandContext(cctx, "aplay",
			"-D", t.alsaDev,
			"-r", strconv.Itoa(sampleRate),
			"-f", "S16_LE",
			"-c", "2",
			"-t", "raw",
			"-q",
			"-",
		)
	} else if _, err := exec.LookPath("pw-cat"); err == nil {
		cmd = exec.CommandContext(cctx, "pw-cat",
			"--playback", "--raw",
			"--rate", strconv.Itoa(sampleRate),
			"--channels", "2",
			"--format", "s16",
			"-",
		)
	} else {
		cmd = exec.CommandContext(cctx, "aplay",
			"-D", "plughw:1,0",
			"-r", strconv.Itoa(sampleRate),
			"-f", "S16_LE",
			"-c", "2",
			"-t", "raw",
			"-q",
			"-",
		)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	return &procDuplexOut{wc: stdin, cmd: cmd, cancel: cancel}, nil
}

// PlayPCM16 plays mono S16_LE samples via pw-cat (or aplay fallback).
func (t *LinuxTransport) PlayPCM16(ctx context.Context, sampleRate int, samples []int16) error {
	if len(samples) == 0 || sampleRate <= 0 {
		return nil
	}
	raw := make([]byte, len(samples)*2)
	for i, s := range samples {
		binary.LittleEndian.PutUint16(raw[i*2:], uint16(s))
	}
	if _, err := exec.LookPath("pw-cat"); err == nil {
		cmd := exec.CommandContext(ctx, "pw-cat",
			"--playback", "--raw",
			"--rate", strconv.Itoa(sampleRate),
			"--channels", "1",
			"--format", "s16",
			"-",
		)
		cmd.Stdin = bytes.NewReader(raw)
		if err := cmd.Run(); err == nil {
			return nil
		}
	}
	cmd := exec.CommandContext(ctx, "aplay",
		"-D", "plughw:1,0",
		"-r", strconv.Itoa(sampleRate),
		"-f", "S16_LE",
		"-c", "1",
		"-t", "raw",
		"-q",
		"-",
	)
	cmd.Stdin = bytes.NewReader(raw)
	return cmd.Run()
}

// PlayWAV plays a .wav file through PipeWire (pw-play) or ALSA (aplay) fallback.
func (t *LinuxTransport) PlayWAV(ctx context.Context, wavPath string) error {
	if _, err := exec.LookPath("pw-play"); err == nil {
		if err := exec.CommandContext(ctx, "pw-play", wavPath).Run(); err == nil {
			return nil
		}
	}
	return exec.CommandContext(ctx, "aplay", "-D", "plughw:1,0", "-q", wavPath).Run()
}

// MixerState returns current tracked ES8389 gain, speaker volume, & ALC values.
func (t *LinuxTransport) MixerState() MixerState {
	t.mu.Lock()
	defer t.mu.Unlock()
	return MixerState{
		GainDB:        t.gainDB,
		SpeakerVolume: t.speakerVol,
		ALCEnabled:    t.alcEnabled,
		BackendLabel:  t.backendLabel,
		SimMode:       false,
	}
}

// SetSpeakerVolume sets PipeWire default sink volume (0..100%) with ES8389 ALSA DAC fallback.
func (t *LinuxTransport) SetSpeakerVolume(pct int) error {
	pct = max(0, min(100, pct))
	t.mu.Lock()
	t.speakerVol = pct
	t.mu.Unlock()
	if _, err := exec.LookPath("wpctl"); err == nil {
		volStr := fmt.Sprintf("%.2f", float64(pct)/100.0)
		if err := exec.Command("wpctl", "set-volume", "@DEFAULT_AUDIO_SINK@", volStr).Run(); err == nil {
			return nil
		}
	}
	if _, err := exec.LookPath("amixer"); err != nil {
		return nil
	}
	// Map 0..100% onto ES8389 DACL/DACR 0..191 (0 dB max).
	dacVal := strconv.Itoa((pct * 191) / 100)
	_ = exec.Command("amixer", "-q", "-c", t.alsaCard, "sset", "DACL", dacVal).Run()
	return exec.Command("amixer", "-q", "-c", t.alsaCard, "sset", "DACR", dacVal).Run()
}

// SetGainDB sets ES8389 ADCL/ADCR PGA Volume (0..42 dB in 3 dB steps = steps 0..14).
func (t *LinuxTransport) SetGainDB(db int) error {
	db = max(0, min(42, (db/3)*3))
	step := strconv.Itoa(db / 3)
	t.mu.Lock()
	t.gainDB = db
	t.mu.Unlock()
	if _, err := exec.LookPath("amixer"); err != nil {
		return nil
	}
	_ = exec.Command("amixer", "-q", "-c", t.alsaCard, "sset", "ADCL PGA", step).Run()
	return exec.Command("amixer", "-q", "-c", t.alsaCard, "sset", "ADCR PGA", step).Run()
}

// SetALC toggles ES8389 hardware Automatic Level Control (off recommended for calibrated dBFS).
func (t *LinuxTransport) SetALC(enabled bool) error {
	t.mu.Lock()
	t.alcEnabled = enabled
	t.mu.Unlock()
	if _, err := exec.LookPath("amixer"); err != nil {
		return nil
	}
	state := "off"
	if enabled {
		state = "on"
	}
	return exec.Command("amixer", "-q", "-c", t.alsaCard, "sset", "ALC", state).Run()
}

func (t *LinuxTransport) setBackendLabel(lbl string) {
	t.mu.Lock()
	t.backendLabel = lbl
	t.mu.Unlock()
}

type procReadCloser struct {
	rc     io.ReadCloser
	cmd    *exec.Cmd
	cancel context.CancelFunc
	once   sync.Once
}

func (p *procReadCloser) Read(b []byte) (int, error) {
	return p.rc.Read(b)
}

func (p *procReadCloser) Close() error {
	var err error
	p.once.Do(func() {
		p.cancel()
		_ = p.rc.Close()
		err = p.cmd.Wait()
	})
	return err
}

type procDuplexOut struct {
	wc     io.WriteCloser
	cmd    *exec.Cmd
	cancel context.CancelFunc
	once   sync.Once
	rawBuf []byte
}

func (p *procDuplexOut) WriteStereoS16(pcm []int16) error {
	need := len(pcm) * 2
	if cap(p.rawBuf) < need {
		p.rawBuf = make([]byte, need)
	}
	buf := p.rawBuf[:need]
	for i, s := range pcm {
		binary.LittleEndian.PutUint16(buf[i*2:], uint16(s))
	}
	_, err := p.wc.Write(buf)
	return err
}

func (p *procDuplexOut) Close() error {
	var err error
	p.once.Do(func() {
		p.cancel()
		_ = p.wc.Close()
		err = p.cmd.Wait()
	})
	return err
}
