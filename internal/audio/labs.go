package audio

import (
	"context"
	"fmt"
	"sync"
	"time"

	"audio-studio/internal/audioml"
	"audio-studio/internal/dsp"
)

// UltraLabMode selects passive scanning vs active 96 kHz full-duplex Ultrasonic Doppler or Heterodyne hearing.
type UltraLabMode uint8

const (
	UltraModeScan UltraLabMode = iota
	UltraModeDoppler
	UltraModeHear
)

// labState encapsulates active ultrasonic full-duplex TX, background contrast calibration, and sequence capture.
type labState struct {
	mu          sync.Mutex
	ultraMode   UltraLabMode
	doppler     *dsp.DopplerAnalyzer
	heterodyne  *dsp.HeterodyneShifter
	duplexOut   DuplexOut
	duplexSR    int
	txStereoBuf []int16

	// Room background calibration (SoundNet + KWSNet prototypes).
	bgDeadline time.Time
	bgEnvVecs  [][audioml.SoundNetEmbedDim]float32
	bgKWSVecs  [][audioml.KWSEmbedDim]float32

	// Sequence pattern recording (2.0-3.0s multi-frame 32D DTW capture).
	seqDeadline time.Time
	seqName     string
	seqBase     string
	seqVecs     [][audioml.SoundNetEmbedDim]float32
	seqRMS      []float32
	seqDoneCh   chan string

	// On-demand KWS evaluation flag (e.g. during MCP audio_kws_listen or enrollment).
	kwsForceUntil time.Time
}

func newLabState() *labState {
	return &labState{
		doppler:    dsp.NewDopplerAnalyzer(),
		heterodyne: dsp.NewHeterodyneShifter(),
		seqDoneCh:  make(chan string, 2),
	}
}

// SetUltraLabMode switches between passive SCAN, active DOPPLER radar, and real-time HEAR heterodyne.
// Switching back to UltraModeScan immediately closes full-duplex playback output.
func (e *Engine) SetUltraLabMode(mode UltraLabMode) {
	e.labs.mu.Lock()
	prev := e.labs.ultraMode
	e.labs.ultraMode = mode
	if mode == UltraModeScan {
		e.labs.closeDuplexLocked()
		e.labs.doppler.Reset()
		e.labs.heterodyne.Reset()
	} else if prev != mode {
		e.labs.doppler.Reset()
		e.labs.heterodyne.Reset()
	}
	e.labs.mu.Unlock()
}

// UltraLabMode returns the active Ultrasonic & Signals operating mode.
func (e *Engine) UltraLabMode() UltraLabMode {
	e.labs.mu.Lock()
	defer e.labs.mu.Unlock()
	return e.labs.ultraMode
}

// SetDopplerCarrierHz tunes the ultrasonic Doppler carrier frequency (18.5..21.5 kHz).
func (e *Engine) SetDopplerCarrierHz(hz float64) {
	e.labs.mu.Lock()
	e.labs.doppler.SetCarrierHz(hz)
	e.labs.mu.Unlock()
}

// DopplerCarrierHz returns the configured ultrasonic Doppler carrier in Hz.
func (e *Engine) DopplerCarrierHz() float64 {
	e.labs.mu.Lock()
	defer e.labs.mu.Unlock()
	return e.labs.doppler.CarrierHz()
}

// SetHeterodyneConfig tunes the Heterodyne local oscillator (18..44 kHz) and boost gain (1..16x).
func (e *Engine) SetHeterodyneConfig(loHz float64, gain float32) {
	e.labs.mu.Lock()
	e.labs.heterodyne.SetConfig(loHz, gain)
	e.labs.mu.Unlock()
}

// HeterodyneConfig returns current Heterodyne LO frequency and gain.
func (e *Engine) HeterodyneConfig() (float64, float32) {
	e.labs.mu.Lock()
	defer e.labs.mu.Unlock()
	return e.labs.heterodyne.Config()
}

// StartBackgroundCalib captures duration of ambient room embeddings for Background Contrast rejection.
func (e *Engine) StartBackgroundCalib(dur time.Duration) {
	if dur <= 0 {
		dur = 3 * time.Second
	}
	now := time.Now()
	e.labs.mu.Lock()
	e.labs.bgEnvVecs = e.labs.bgEnvVecs[:0]
	e.labs.bgKWSVecs = e.labs.bgKWSVecs[:0]
	e.labs.bgDeadline = now.Add(dur)
	e.labs.kwsForceUntil = now.Add(dur + 500*time.Millisecond)
	e.labs.mu.Unlock()
}

// StartSequenceRecord begins capturing a multi-frame 32D temporal pattern for DTW matching.
func (e *Engine) StartSequenceRecord(name string, dur time.Duration) {
	if dur <= 0 {
		dur = 2500 * time.Millisecond
	}
	if name == "" {
		name = fmt.Sprintf("Pattern_%s", time.Now().Format("150405"))
	}
	e.labs.mu.Lock()
	e.labs.seqName = name
	e.labs.seqBase = ""
	e.labs.seqVecs = e.labs.seqVecs[:0]
	e.labs.seqRMS = e.labs.seqRMS[:0]
	e.labs.seqDeadline = time.Now().Add(dur)
	e.labs.mu.Unlock()
}

// SequenceCompleted returns a non-blocking channel notified with enrolled sequence profile name upon completion.
func (e *Engine) SequenceCompleted() <-chan string { return e.labs.seqDoneCh }

// RequestKWSActive temporarily forces KWSNet-2D inference on live frames (for UI voice learn / MCP).
func (e *Engine) RequestKWSActive(dur time.Duration) {
	if dur <= 0 {
		dur = 2 * time.Second
	}
	e.labs.mu.Lock()
	until := time.Now().Add(dur)
	if until.After(e.labs.kwsForceUntil) {
		e.labs.kwsForceUntil = until
	}
	e.labs.mu.Unlock()
}

func (l *labState) closeDuplexLocked() {
	if l.duplexOut != nil {
		_ = l.duplexOut.Close()
		l.duplexOut = nil
		l.duplexSR = 0
	}
}

func (e *Engine) stepUltraLabs(ctx context.Context, mono []float32, sr int) (dsp.DopplerReading, dsp.HeterodyneReading, bool) {
	e.labs.mu.Lock()
	defer e.labs.mu.Unlock()

	mode := e.labs.ultraMode
	if mode == UltraModeScan {
		if e.labs.duplexOut != nil {
			e.labs.closeDuplexLocked()
		}
		hetSnap := e.labs.heterodyne.Latest()
		hetSnap.Active = false
		return e.labs.doppler.ProcessMono(nil, sr, false), hetSnap, false
	}

	// Ensure clock-locked full-duplex output stream matches active capture sample rate.
	if e.labs.duplexOut == nil || e.labs.duplexSR != sr {
		e.labs.closeDuplexLocked()
		if out, err := e.transport.OpenDuplexOut(ctx, sr); err == nil {
			e.labs.duplexOut = out
			e.labs.duplexSR = sr
		}
	}

	need := len(mono) * 2
	if cap(e.labs.txStereoBuf) < need {
		e.labs.txStereoBuf = make([]int16, need)
	}
	tx := e.labs.txStereoBuf[:need]

	switch mode {
	case UltraModeDoppler:
		e.labs.doppler.SynthesizeCarrierStereo(tx, sr, 0.45)
		if e.labs.duplexOut != nil {
			if err := e.labs.duplexOut.WriteStereoS16(tx); err != nil {
				e.labs.closeDuplexLocked()
			}
		}
		dop := e.labs.doppler.ProcessMono(mono, sr, true)
		return dop, dsp.HeterodyneReading{}, true

	case UltraModeHear:
		het := e.labs.heterodyne.ProcessToStereo(mono, sr, tx)
		if e.labs.duplexOut != nil {
			if err := e.labs.duplexOut.WriteStereoS16(tx); err != nil {
				e.labs.closeDuplexLocked()
			}
		}
		return dsp.DopplerReading{CarrierHz: e.labs.doppler.CarrierHz(), State: "IDLE"}, het, true
	}
	return dsp.DopplerReading{}, dsp.HeterodyneReading{}, false
}

func (e *Engine) shouldRunKWS() bool {
	if e.models == nil || e.models.KWSNet == nil {
		return false
	}
	if e.triggerScreenActive.Load() && e.profiles != nil && e.profiles.HasKeywordProfiles() {
		return true
	}
	e.labs.mu.Lock()
	active := time.Now().Before(e.labs.kwsForceUntil) || !e.labs.bgDeadline.IsZero()
	e.labs.mu.Unlock()
	return active
}

func (e *Engine) stepBackgroundAndSequence(
	sound audioml.SoundPrediction,
	kws audioml.KWSPrediction,
	rmsDB float32,
) (bgRemainMs, seqRemainMs int) {
	now := time.Now()
	var finishBgEnv [][audioml.SoundNetEmbedDim]float32
	var finishBgKWS [][audioml.KWSEmbedDim]float32
	doFinishBg := false

	var finishSeqName, finishSeqBase string
	var finishSeqVecs [][audioml.SoundNetEmbedDim]float32
	var finishSeqRMS []float32
	doFinishSeq := false

	e.labs.mu.Lock()
	if !e.labs.bgDeadline.IsZero() {
		e.labs.bgEnvVecs = append(e.labs.bgEnvVecs, sound.Embedding)
		if kws.Word != "" {
			e.labs.bgKWSVecs = append(e.labs.bgKWSVecs, kws.Embedding)
		}
		rem := e.labs.bgDeadline.Sub(now)
		if rem <= 0 {
			finishBgEnv = append([][audioml.SoundNetEmbedDim]float32(nil), e.labs.bgEnvVecs...)
			finishBgKWS = append([][audioml.KWSEmbedDim]float32(nil), e.labs.bgKWSVecs...)
			e.labs.bgEnvVecs = e.labs.bgEnvVecs[:0]
			e.labs.bgKWSVecs = e.labs.bgKWSVecs[:0]
			e.labs.bgDeadline = time.Time{}
			doFinishBg = true
		} else {
			bgRemainMs = int(rem.Milliseconds())
		}
	}
	if !e.labs.seqDeadline.IsZero() {
		e.labs.seqVecs = append(e.labs.seqVecs, sound.Embedding)
		e.labs.seqRMS = append(e.labs.seqRMS, rmsDB)
		if sound.Label != "" && sound.Label != "Quiet_Room" {
			e.labs.seqBase = sound.Label
		}
		rem := e.labs.seqDeadline.Sub(now)
		if rem <= 0 || len(e.labs.seqVecs) >= audioml.MaxSequenceFrames+4 {
			finishSeqName = e.labs.seqName
			finishSeqBase = e.labs.seqBase
			if finishSeqBase == "" {
				finishSeqBase = sound.Label
			}
			finishSeqVecs = append([][audioml.SoundNetEmbedDim]float32(nil), e.labs.seqVecs...)
			finishSeqRMS = append([]float32(nil), e.labs.seqRMS...)
			e.labs.seqVecs = e.labs.seqVecs[:0]
			e.labs.seqRMS = e.labs.seqRMS[:0]
			e.labs.seqDeadline = time.Time{}
			doFinishSeq = true
		} else {
			seqRemainMs = int(rem.Milliseconds())
		}
	}
	e.labs.mu.Unlock()

	if doFinishBg && e.profiles != nil {
		_ = e.profiles.SetBackground(finishBgEnv, finishBgKWS)
	}
	if doFinishSeq && e.profiles != nil {
		trimmed := audioml.TrimSilenceSequence(finishSeqVecs, finishSeqRMS, -60.0)
		if len(trimmed) >= audioml.MinSequenceFrames {
			if err := e.profiles.EnrollSequence(finishSeqName, finishSeqBase, trimmed); err == nil {
				select {
				case e.labs.seqDoneCh <- finishSeqName:
				default:
				}
			}
		}
	}
	return bgRemainMs, seqRemainMs
}
