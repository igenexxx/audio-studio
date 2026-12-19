package mcpserver

import (
	"context"
	"sync"
	"time"

	"audio-studio/internal/audio"
	"audio-studio/internal/audioml"
	"audio-studio/internal/config"
	"audio-studio/internal/dsp"
	"audio-studio/internal/trigger"
	"audio-studio/internal/wavfile"
)

// Backend isolates MCP tool handlers from concrete audio hardware and storage via a mutex-safe ACL.
type Backend interface {
	Settings() config.Settings
	MixerState() audio.MixerState
	ModelInfos() []audioml.ModelInfo
	LatestFrame() audio.AcousticFrame
	WaitFreshFrame(ctx context.Context, dur time.Duration) audio.AcousticFrame
	SetSampleRate(sr int)
	SetScaleMode(mode dsp.ScaleMode)
	SetBeltTarget(hz float32)
	ResetBeltPlucks()
	StartBaselineLearn(dur time.Duration)
	AnomalyLogs() []audio.AnomalyEventLog
	ListRecordings() ([]wavfile.ClipMeta, error)
	AnalyzeRecording(filename string) (audio.AcousticFrame, error)
	DeleteRecording(filename string) error
	EnrollLiveProfile(name string) error
	ListProfiles() []audioml.SoundProfile
	SetProfileTrigger(name string, rule audioml.TriggerRule) error
	TestProfileTrigger(ctx context.Context, name string) (trigger.Event, error)
	ListTriggerLogs(limit int, profile string) []trigger.Event
	ClearTriggerLogs() error
	CalibrateBackground(ctx context.Context, dur time.Duration) (int, int)
	EnrollSequence(ctx context.Context, name string, dur time.Duration) error
	EnrollKeyword(ctx context.Context, name, builtinWord string, dur time.Duration) error
	AutoThreshold(name string) (thresh, minPos, maxBg float32, err error)
	ListenKWS(ctx context.Context, dur time.Duration) audio.AcousticFrame
	ProbeDoppler(ctx context.Context, carrierHz float64, dur time.Duration) dsp.DopplerReading
	PlayTone(ctx context.Context, spec dsp.ToneSpec) error
}

// EngineBackend adapts *audio.Engine cleanly to Backend with serialized access.
type EngineBackend struct {
	mu     sync.Mutex
	engine *audio.Engine
	cfg    config.Settings
}

// NewEngineBackend creates a mutex-protected MCP adapter around engine.
func NewEngineBackend(engine *audio.Engine, cfg config.Settings) *EngineBackend {
	return &EngineBackend{engine: engine, cfg: cfg}
}

func (b *EngineBackend) Settings() config.Settings {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg
}

func (b *EngineBackend) MixerState() audio.MixerState {
	if b.engine == nil || b.engine.Transport() == nil {
		return audio.MixerState{}
	}
	return b.engine.Transport().MixerState()
}

func (b *EngineBackend) ModelInfos() []audioml.ModelInfo {
	if b.engine == nil || b.engine.Models() == nil {
		return nil
	}
	return b.engine.Models().Infos()
}

func (b *EngineBackend) LatestFrame() audio.AcousticFrame {
	if b.engine == nil {
		return audio.AcousticFrame{}
	}
	return b.engine.Latest()
}

func (b *EngineBackend) WaitFreshFrame(ctx context.Context, dur time.Duration) audio.AcousticFrame {
	if b.engine == nil {
		return audio.AcousticFrame{}
	}
	if dur < 100*time.Millisecond {
		dur = 100 * time.Millisecond
	}
	timer := time.NewTimer(dur)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
	return b.engine.Latest()
}

func (b *EngineBackend) SetSampleRate(sr int) {
	b.mu.Lock()
	b.cfg.SampleRate = sr
	b.cfg.Sanitize()
	cfg := b.cfg
	b.mu.Unlock()
	if b.engine != nil {
		b.engine.ApplySettings(cfg)
	}
}

func (b *EngineBackend) SetScaleMode(mode dsp.ScaleMode) {
	if b.engine != nil {
		b.engine.SetScaleMode(mode)
	}
}

func (b *EngineBackend) SetBeltTarget(hz float32) {
	if b.engine != nil {
		b.engine.SetBeltTarget(hz)
	}
}

func (b *EngineBackend) ResetBeltPlucks() {
	if b.engine != nil {
		b.engine.ResetBeltPlucks()
	}
}

func (b *EngineBackend) StartBaselineLearn(dur time.Duration) {
	if b.engine != nil {
		b.engine.StartBaselineLearn(dur)
	}
}

func (b *EngineBackend) AnomalyLogs() []audio.AnomalyEventLog {
	if b.engine == nil {
		return nil
	}
	return b.engine.AnomalyLogs()
}

func (b *EngineBackend) ListRecordings() ([]wavfile.ClipMeta, error) {
	if b.engine == nil || b.engine.Library() == nil {
		return nil, nil
	}
	return b.engine.Library().List()
}

func (b *EngineBackend) AnalyzeRecording(filename string) (audio.AcousticFrame, error) {
	p, err := b.engine.Library().ResolveSafePath(filename)
	if err != nil {
		return audio.AcousticFrame{}, err
	}
	clip, err := wavfile.ReadFile(p)
	if err != nil {
		return audio.AcousticFrame{}, err
	}
	return b.engine.AnalyzeClip(clip), nil
}

func (b *EngineBackend) DeleteRecording(filename string) error {
	return b.engine.Library().Delete(filename)
}

func (b *EngineBackend) EnrollLiveProfile(name string) error {
	f := b.engine.Latest()
	return b.engine.Profiles().Enroll(name, f.Sound.Label, f.Sound.Embedding)
}

func (b *EngineBackend) ListProfiles() []audioml.SoundProfile {
	if b.engine == nil || b.engine.Profiles() == nil {
		return nil
	}
	return b.engine.Profiles().List()
}

func (b *EngineBackend) SetProfileTrigger(name string, rule audioml.TriggerRule) error {
	if b.engine == nil || b.engine.Profiles() == nil {
		return context.Canceled
	}
	return b.engine.Profiles().SetTrigger(name, rule)
}

func (b *EngineBackend) TestProfileTrigger(ctx context.Context, name string) (trigger.Event, error) {
	if b.engine == nil || b.engine.Profiles() == nil || b.engine.Triggers() == nil {
		return trigger.Event{}, context.Canceled
	}
	p, ok := b.engine.Profiles().Get(name)
	if !ok {
		return trigger.Event{}, errProfileNotFound(name)
	}
	if p.Trigger.ScriptPath == "" {
		return trigger.Event{}, errNoScriptBound(name)
	}
	return b.engine.Triggers().FireTest(ctx, p), nil
}

func (b *EngineBackend) ListTriggerLogs(limit int, profile string) []trigger.Event {
	if b.engine == nil || b.engine.Triggers() == nil {
		return nil
	}
	return b.engine.Triggers().Logs().List(limit, profile)
}

func (b *EngineBackend) ClearTriggerLogs() error {
	if b.engine == nil || b.engine.Triggers() == nil {
		return nil
	}
	return b.engine.Triggers().Logs().Clear()
}

func (b *EngineBackend) CalibrateBackground(ctx context.Context, dur time.Duration) (int, int) {
	if b.engine == nil || b.engine.Profiles() == nil {
		return 0, 0
	}
	b.engine.StartBackgroundCalib(dur)
	b.WaitFreshFrame(ctx, dur+350*time.Millisecond)
	return b.engine.Profiles().BackgroundCount()
}

func (b *EngineBackend) EnrollSequence(ctx context.Context, name string, dur time.Duration) error {
	if b.engine == nil || b.engine.Profiles() == nil {
		return context.Canceled
	}
	b.engine.StartSequenceRecord(name, dur)
	b.WaitFreshFrame(ctx, dur+400*time.Millisecond)
	if _, ok := b.engine.Profiles().Get(name); !ok {
		return errProfileNotFound(name)
	}
	return nil
}

func (b *EngineBackend) EnrollKeyword(ctx context.Context, name, builtinWord string, dur time.Duration) error {
	if b.engine == nil || b.engine.Profiles() == nil {
		return context.Canceled
	}
	var emb [audioml.KWSEmbedDim]float32
	if builtinWord == "" {
		b.engine.RequestKWSActive(dur + 400*time.Millisecond)
		f := b.WaitFreshFrame(ctx, dur)
		emb = f.KWS.Embedding
	}
	return b.engine.Profiles().EnrollKeyword(name, builtinWord, emb)
}

func (b *EngineBackend) AutoThreshold(name string) (thresh, minPos, maxBg float32, err error) {
	if b.engine == nil || b.engine.Profiles() == nil {
		return 0, 0, 0, context.Canceled
	}
	return b.engine.Profiles().AutoCalibrateThreshold(name)
}

func (b *EngineBackend) ListenKWS(ctx context.Context, dur time.Duration) audio.AcousticFrame {
	if b.engine == nil {
		return audio.AcousticFrame{}
	}
	b.engine.RequestKWSActive(dur + 400*time.Millisecond)
	return b.WaitFreshFrame(ctx, dur)
}

func (b *EngineBackend) ProbeDoppler(ctx context.Context, carrierHz float64, dur time.Duration) dsp.DopplerReading {
	if b.engine == nil {
		return dsp.DopplerReading{}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.engine.SetDopplerCarrierHz(carrierHz)
	b.engine.SetUltraLabMode(audio.UltraModeDoppler)
	defer b.engine.SetUltraLabMode(audio.UltraModeScan)
	f := b.WaitFreshFrame(ctx, dur)
	return f.Doppler
}

func (b *EngineBackend) PlayTone(ctx context.Context, spec dsp.ToneSpec) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.engine.PlayToneSafe(ctx, spec)
}
