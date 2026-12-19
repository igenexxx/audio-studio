package audio

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"audio-studio/internal/audioml"
	"audio-studio/internal/config"
	"audio-studio/internal/dsp"
	"audio-studio/internal/trigger"
	"audio-studio/internal/wavfile"
)

const (
	frameChannelBuf = 4
	maxAnomalyLogs  = 32
)

// Engine runs continuous off-UI-thread audio capture, DSP, on-device INT8 ML inference,
// pre-trigger anomaly ring recording, and Half-Duplex playback arbitration.
type Engine struct {
	transport Transport
	models    *audioml.ModelBundle
	profiles  *audioml.SoundProfileIndex
	library   *wavfile.Library
	triggers  *trigger.Dispatcher
	labs      *labState

	mu                  sync.Mutex
	settings            config.Settings
	scaleMode           dsp.ScaleMode
	latest              AcousticFrame
	anomalyLogs         []AnomalyEventLog
	baseline            *audioml.BandBaseline
	belt                *dsp.BeltAnalyzer
	fusion              audioml.HybridAnomalyFusion
	ring                *wavfile.PreTriggerRing
	manualRec           []int16
	recording           bool
	postRemain          int
	postBuf             []int16
	lastAutoSave        time.Time
	activeRate          int
	learnDeadline       time.Time
	playbackMuted       atomic.Bool
	triggerScreenActive atomic.Bool

	framesCh    chan AcousticFrame
	reconfigCh  chan struct{}
	cancelLoop  context.CancelFunc
	loopDone    chan struct{}
	startedOnce sync.Once
}

// NewEngine wires all pure-Go DSP, ML, WAV library, and Transport dependencies via DI.
func NewEngine(
	tr Transport,
	models *audioml.ModelBundle,
	profiles *audioml.SoundProfileIndex,
	lib *wavfile.Library,
	cfg config.Settings,
) *Engine {
	cfg.Sanitize()
	return &Engine{
		transport:  tr,
		models:     models,
		profiles:   profiles,
		library:    lib,
		labs:       newLabState(),
		settings:   cfg,
		scaleMode:  dsp.ScaleLogRTA,
		latest:     DefaultEmptyFrame(cfg.SampleRate),
		baseline:   audioml.NewBandBaseline(audioml.DefaultBaselineConfig()),
		belt:       dsp.NewBeltAnalyzer(),
		ring:       wavfile.NewPreTriggerRing(wavfile.MaxRingSamples),
		activeRate: cfg.SampleRate,
		framesCh:   make(chan AcousticFrame, frameChannelBuf),
		reconfigCh: make(chan struct{}, 1),
	}
}

// Start launches the background capture/DSP/ML worker goroutine.
func (e *Engine) Start(ctx context.Context) {
	e.startedOnce.Do(func() {
		_ = e.transport.SetGainDB(e.settings.GainDB)
		_ = e.transport.SetSpeakerVolume(e.settings.SpeakerVolume)
		_ = e.transport.SetALC(e.settings.ALCEnabled)
		lctx, cancel := context.WithCancel(ctx)
		e.cancelLoop = cancel
		e.loopDone = make(chan struct{})
		go e.runLoop(lctx)
	})
}

// Stop cancels the background audio worker and waits cleanly for exit.
func (e *Engine) Stop() {
	e.SetUltraLabMode(UltraModeScan)
	if e.cancelLoop != nil {
		e.cancelLoop()
		<-e.loopDone
	}
	if e.triggers != nil {
		e.triggers.WaitIdle()
	}
}

// SetTriggerDispatcher injects the async script-trigger Dispatcher (nil disables triggers).
func (e *Engine) SetTriggerDispatcher(d *trigger.Dispatcher) {
	e.mu.Lock()
	e.triggers = d
	e.mu.Unlock()
}

// Triggers returns the configured script-trigger Dispatcher, if any.
func (e *Engine) Triggers() *trigger.Dispatcher {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.triggers
}

// SetTriggerScreenActive arms or disarms automatic script triggers based on whether Sound Match (32D) is open.
func (e *Engine) SetTriggerScreenActive(active bool) {
	prev := e.triggerScreenActive.Swap(active)
	if prev && !active {
		if d := e.Triggers(); d != nil {
			d.ResetStreaks()
		}
	}
}

// TriggerScreenActive reports whether Sound Match (32D) is currently arming script triggers.
func (e *Engine) TriggerScreenActive() bool {
	return e.triggerScreenActive.Load()
}

// Frames returns a non-blocking stream of live AcousticFrame snapshots for the UI.
func (e *Engine) Frames() <-chan AcousticFrame { return e.framesCh }

// Latest returns the most recent AcousticFrame snapshot safely.
func (e *Engine) Latest() AcousticFrame {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.latest
}

// Transport exposes the underlying Transport for SIM scene switching or mixer inspection.
func (e *Engine) Transport() Transport { return e.transport }

// Models exposes loaded .czml models for UI/MCP inspection.
func (e *Engine) Models() *audioml.ModelBundle { return e.models }

// Profiles exposes the 32D Few-Shot custom profile index.
func (e *Engine) Profiles() *audioml.SoundProfileIndex { return e.profiles }

// Library exposes the sandboxed .wav recordings library.
func (e *Engine) Library() *wavfile.Library { return e.library }

// AnomalyLogs returns recent confirmed anomaly log entries (newest-first copy).
func (e *Engine) AnomalyLogs() []AnomalyEventLog {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]AnomalyEventLog, len(e.anomalyLogs))
	copy(out, e.anomalyLogs)
	return out
}

// ClearAnomalyLogs empties the in-memory anomaly event log and resets fusion hysteresis.
func (e *Engine) ClearAnomalyLogs() {
	e.mu.Lock()
	e.anomalyLogs = nil
	e.fusion.Reset()
	e.mu.Unlock()
}

// SetScaleMode switches FFT display scale (LOG / LIN / MEL).
func (e *Engine) SetScaleMode(mode dsp.ScaleMode) {
	e.mu.Lock()
	e.scaleMode = mode
	e.mu.Unlock()
}

// SetBeltTarget configures the 3D-printer GT2 belt tuning target frequency in Hz.
func (e *Engine) SetBeltTarget(hz float32) {
	e.mu.Lock()
	e.belt.SetTargetHz(hz)
	e.mu.Unlock()
}

// ResetBeltPlucks clears the locked pluck reading and 5-pluck median history.
func (e *Engine) ResetBeltPlucks() {
	e.mu.Lock()
	e.belt.ResetPlucks()
	e.mu.Unlock()
}

// StartBaselineLearn triggers a 5-second room/machine calibration pass.
func (e *Engine) StartBaselineLearn(duration time.Duration) {
	if duration <= 0 {
		duration = 5 * time.Second
	}
	e.mu.Lock()
	e.baseline.StartLearning()
	e.fusion.Reset()
	e.learnDeadline = time.Now().Add(duration)
	e.mu.Unlock()
}

// ApplySettings updates capture rate, channel route, mixer PGA/ALC, and sensitivity.
func (e *Engine) ApplySettings(s config.Settings) {
	s.Sanitize()
	e.mu.Lock()
	rateChanged := s.SampleRate != e.settings.SampleRate
	gainChanged := s.GainDB != e.settings.GainDB
	volChanged := s.SpeakerVolume != e.settings.SpeakerVolume
	alcChanged := s.ALCEnabled != e.settings.ALCEnabled
	e.settings = s
	if rateChanged {
		e.ring.Reset()
		e.baseline.Reset()
		e.fusion.Reset()
	}
	e.mu.Unlock()

	if gainChanged {
		_ = e.transport.SetGainDB(s.GainDB)
	}
	if volChanged {
		_ = e.transport.SetSpeakerVolume(s.SpeakerVolume)
	}
	if alcChanged {
		_ = e.transport.SetALC(s.ALCEnabled)
	}
	if rateChanged {
		select {
		case e.reconfigCh <- struct{}{}:
		default:
		}
	}
}

// StartManualRecording begins capturing mono PCM16 into an in-RAM buffer (capped at 10 s).
func (e *Engine) StartManualRecording() {
	e.mu.Lock()
	e.manualRec = e.manualRec[:0]
	e.recording = true
	e.mu.Unlock()
}

// StopAndSaveRecording finishes manual recording and writes a .wav clip + sidecar metadata.
func (e *Engine) StopAndSaveRecording(prefix string) (wavfile.ClipMeta, error) {
	e.mu.Lock()
	e.recording = false
	samples := make([]int16, len(e.manualRec))
	copy(samples, e.manualRec)
	e.manualRec = e.manualRec[:0]
	sr := e.activeRate
	snap := e.latest
	if len(samples) == 0 {
		// Fall back to the last 2 seconds from the pre-trigger ring buffer.
		samples = e.ring.Snapshot(sr * 2)
	}
	e.mu.Unlock()

	if len(samples) == 0 {
		return wavfile.ClipMeta{}, fmt.Errorf("audio: no samples buffered to save")
	}
	if prefix == "" {
		prefix = "clip"
	}
	name := fmt.Sprintf("%s_%s", prefix, time.Now().Format("150405"))
	meta := wavfile.ClipMeta{
		TopClass:     snap.Sound.Label,
		Confidence:   snap.Sound.Confidence,
		PeakFreqHz:   snap.Features.PeakFreqHz,
		RMSDBFS:      snap.Features.RMSDBFS,
		AnomalyScore: snap.Fused.FusedScore,
		Source:       "manual",
	}
	return e.library.Save(name, sr, samples, meta)
}

// PlayWAVSafe enforces the Half-Duplex Speaker Safety Invariant by muting anomaly triggers during playback,
// and applies clean bounded playback normalization (up to +24 dB, targeting -1.4 dBFS) in RAM so quiet
// microphone recordings are clearly audible on CardputerZero's speaker without modifying the .wav file.
func (e *Engine) PlayWAVSafe(ctx context.Context, path string) error {
	e.playbackMuted.Store(true)
	defer e.playbackMuted.Store(false)
	if clip, err := wavfile.ReadFile(path); err == nil && len(clip.Samples) > 0 && clip.SampleRate > 0 {
		boosted := normalizeForSpeaker(clip.Samples)
		return e.transport.PlayPCM16(ctx, clip.SampleRate, boosted)
	}
	return e.transport.PlayWAV(ctx, path)
}

func normalizeForSpeaker(samples []int16) []int16 {
	var peak int32
	for _, s := range samples {
		v := int32(s)
		if v < 0 {
			v = -v
		}
		if v > peak {
			peak = v
		}
	}
	// Do not amplify near-silence (< -46 dBFS) or already-loud (> -2.5 dBFS) clips.
	if peak < 160 || peak >= 24500 {
		return samples
	}
	gain := min(16.0, 27850.0/float64(peak)) // cap at +24 dB, target 85% full scale
	out := make([]int16, len(samples))
	for i, s := range samples {
		v := int32(float64(s) * gain)
		if v > 32767 {
			v = 32767
		} else if v < -32768 {
			v = -32768
		}
		out[i] = int16(v)
	}
	return out
}

// PlayToneSafe synthesizes and plays a bounded speaker test tone while muting anomaly triggers.
func (e *Engine) PlayToneSafe(ctx context.Context, spec dsp.ToneSpec) error {
	e.playbackMuted.Store(true)
	defer e.playbackMuted.Store(false)
	pcm := dsp.SynthesizePCM16(spec)
	return e.transport.PlayPCM16(ctx, spec.SampleRate, pcm)
}


