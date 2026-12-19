package audio

import (
	"context"
	"io"
	"time"

	"audio-studio/internal/audioml"
	"audio-studio/internal/dsp"
	"audio-studio/internal/trigger"
)

const (
	// WavePoints is the fixed waveform display ribbon resolution for 320x170 LCD views.
	WavePoints = 148
	// StartupDiscardMs enforces the ES8389 ADC bias-settle transient discard + DCBlocker warmup invariant.
	StartupDiscardMs = 300
)

// DefaultEmptyFrame returns an AcousticFrame initialized to DBFloor (-90 dBFS) instead of 0 dBFS,
// preventing spectrum/waterfall bars from rendering at 100% maximum before the first live chunk arrives.
func DefaultEmptyFrame(sampleRate int) AcousticFrame {
	f := AcousticFrame{
		SampleRate: sampleRate,
		Features: dsp.AcousticFeatures{
			RMSDBFS:     float32(dsp.DBFloor),
			PeakDBFS:    float32(dsp.DBFloor),
			PeakBinDBFS: float32(dsp.DBFloor),
		},
	}
	for i := range f.SpectrumCols {
		f.SpectrumCols[i] = float32(dsp.DBFloor)
		f.LowBandCols[i] = float32(dsp.DBFloor)
		f.UltraCols[i] = float32(dsp.DBFloor)
	}
	return f
}

// SimScene selects a synthetic acoustic scene in SimTransport (--sim & tests).
type SimScene uint8

const (
	SceneTone440 SimScene = iota
	SceneMachineFault
	SceneDTMF1337
	SceneUltrasonic
	SceneSmokeAlarmT3
	SceneQuietRoom
	SceneBeltPluck
	SceneDopplerWave
)

// String returns a compact English label for SimScene.
func (s SimScene) String() string {
	switch s {
	case SceneMachineFault:
		return "FAN+FAULT"
	case SceneDTMF1337:
		return "DTMF"
	case SceneUltrasonic:
		return "ULTRA21K"
	case SceneSmokeAlarmT3:
		return "ALARM-T3"
	case SceneQuietRoom:
		return "QUIET"
	case SceneBeltPluck:
		return "BELT-110"
	case SceneDopplerWave:
		return "DOPPLER"
	default:
		return "TONE-440"
	}
}

// CaptureConfig specifies live PCM stream capture parameters.
type CaptureConfig struct {
	SampleRate       int
	ChannelMode      string // "auto", "right", "left", "mix"
	PreferDirectALSA bool
}

// CaptureStream delivers interleaved S16_LE PCM bytes and backend metadata.
type CaptureStream struct {
	Reader       io.ReadCloser
	SampleRate   int
	Channels     int
	BackendLabel string // e.g., "ES8389", "PW", "SIM"
	UltrasonicOK bool
}

// MixerState reports ES8389 hardware gain, speaker volume, and ALC status.
type MixerState struct {
	GainDB        int    `json:"gain_db"`
	SpeakerVolume int    `json:"speaker_volume"`
	ALCEnabled    bool   `json:"alc_enabled"`
	BackendLabel  string `json:"backend"`
	SimMode       bool   `json:"sim_mode"`
}

// DuplexOut streams clock-locked stereo S16_LE PCM output simultaneously with live capture
// (used by active 96 kHz Doppler Radar & real-time Heterodyne Ultrasound Hearing Aid).
type DuplexOut interface {
	WriteStereoS16(pcm []int16) error
	Close() error
}

// Transport isolates OS audio capture, speaker playback, and ES8389 mixer controls (ACL).
type Transport interface {
	OpenCapture(ctx context.Context, cfg CaptureConfig) (*CaptureStream, error)
	OpenDuplexOut(ctx context.Context, sampleRate int) (DuplexOut, error)
	PlayPCM16(ctx context.Context, sampleRate int, samples []int16) error
	PlayWAV(ctx context.Context, wavPath string) error
	MixerState() MixerState
	SetGainDB(db int) error
	SetSpeakerVolume(pct int) error
	SetALC(enabled bool) error
	IsSim() bool
}

// AnomalyEventLog records one confirmed acoustic anomaly event for UI/MCP inspection.
type AnomalyEventLog struct {
	Timestamp  time.Time `json:"timestamp"`
	Score      float32   `json:"score"`
	PeakFreqHz float32   `json:"peak_freq_hz"`
	TopClass   string    `json:"top_class"`
	ClipName   string    `json:"clip_name,omitempty"`
}

// AcousticFrame is an immutable snapshot pushed from the background audio engine to UI/MCP consumers.
type AcousticFrame struct {
	Timestamp     time.Time                  `json:"timestamp"`
	SampleRate    int                        `json:"sample_rate"`
	BackendLabel  string                     `json:"backend"`
	UltrasonicOK  bool                       `json:"ultrasonic_ok"`
	PlaybackMuted bool                       `json:"playback_muted"`
	Waveform      [WavePoints]float32        `json:"-"`
	SpectrumCols  [dsp.DisplayBins]float32   `json:"spectrum_cols"`
	LowBandCols   [dsp.DisplayBins]float32   `json:"low_band_cols"`
	UltraCols     [dsp.DisplayBins]float32   `json:"ultra_cols"`
	Features      dsp.AcousticFeatures       `json:"features"`
	Pitch         dsp.PitchResult            `json:"pitch"`
	Belt          dsp.BeltReading            `json:"belt"`
	Signals       dsp.SignalInspection       `json:"signals"`
	Sound           audioml.SoundPrediction    `json:"sound"`
	KWS             audioml.KWSPrediction      `json:"kws"`
	Baseline        audioml.BandAnomaly        `json:"baseline"`
	AnomalyAE       audioml.AnomalyPrediction  `json:"anomaly_ae"`
	Fused           audioml.FusedAnomaly       `json:"fused"`
	Doppler         dsp.DopplerReading         `json:"doppler"`
	Heterodyne      dsp.HeterodyneReading      `json:"heterodyne"`
	ProfileMatch    []audioml.ProfileMatch     `json:"profile_match,omitempty"`
	LastTrigger     *trigger.Event             `json:"last_trigger,omitempty"`
	TriggerSeq      uint64                     `json:"trigger_seq,omitempty"`
	BgCalibRemainMs int                        `json:"bg_calib_remain_ms,omitempty"`
	SeqRecRemainMs  int                        `json:"seq_rec_remain_ms,omitempty"`
	Learning        bool                       `json:"learning"`
	Recording       bool                       `json:"recording"`
	LastAutoClip    string                     `json:"last_auto_clip,omitempty"`
}
