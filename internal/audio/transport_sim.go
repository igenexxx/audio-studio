package audio

import (
	"context"
	"encoding/binary"
	"io"
	"math"
	"sync"
	"time"
)

// SimTransport generates deterministic, realistic live acoustic scenes for desktop --sim,
// unit tests, and 320x170 screenshot rendering without physical audio hardware.
type SimTransport struct {
	mu         sync.Mutex
	scene      SimScene
	gainDB     int
	speakerVol int
	alcEnabled bool
	fastMode   bool // When true (tests/shots), skips real-time pacing sleeps
	lastPlayed int
}

// NewSimTransport constructs a simulated audio hardware transport.
func NewSimTransport(fastMode bool) *SimTransport {
	return &SimTransport{
		scene:      SceneTone440,
		gainDB:     36,
		speakerVol: 85,
		fastMode:   fastMode,
	}
}

// IsSim returns true.
func (t *SimTransport) IsSim() bool { return true }

// SetScene switches the active synthetic acoustic generator immediately.
func (t *SimTransport) SetScene(scene SimScene) {
	t.mu.Lock()
	t.scene = scene
	t.mu.Unlock()
}

// Scene returns the active synthetic acoustic scene.
func (t *SimTransport) Scene() SimScene {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.scene
}

// LastPlayedSamples returns sample count of the most recent PlayPCM16 call (for testing).
func (t *SimTransport) LastPlayedSamples() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lastPlayed
}

// OpenCapture opens a deterministic stereo S16_LE synthetic PCM stream.
func (t *SimTransport) OpenCapture(ctx context.Context, cfg CaptureConfig) (*CaptureStream, error) {
	sr := cfg.SampleRate
	if sr != 16000 && sr != 48000 && sr != 96000 {
		sr = 48000
	}
	r := &simStreamReader{
		parent: t,
		ctx:    ctx,
		sr:     sr,
		rng:    0x243f6a8885a308d3,
	}
	return &CaptureStream{
		Reader:       r,
		SampleRate:   sr,
		Channels:     2,
		BackendLabel: "SIM",
		UltrasonicOK: sr >= 96000,
	}, nil
}

// OpenDuplexOut returns a non-blocking simulated DuplexOut stream for unit tests & --sim.
func (t *SimTransport) OpenDuplexOut(_ context.Context, _ int) (DuplexOut, error) {
	return &simDuplexOut{parent: t}, nil
}

type simDuplexOut struct {
	parent *SimTransport
}

func (s *simDuplexOut) WriteStereoS16(pcm []int16) error {
	s.parent.mu.Lock()
	s.parent.lastPlayed += len(pcm)
	s.parent.mu.Unlock()
	return nil
}

func (s *simDuplexOut) Close() error { return nil }

// PlayPCM16 simulates playback cleanly (brief cancelable delay unless fastMode).
func (t *SimTransport) PlayPCM16(ctx context.Context, sampleRate int, samples []int16) error {
	t.mu.Lock()
	t.lastPlayed = len(samples)
	fast := t.fastMode
	t.mu.Unlock()
	if fast || sampleRate <= 0 {
		return nil
	}
	dur := time.Duration(float64(len(samples))/float64(sampleRate)*1000) * time.Millisecond
	if dur > 300*time.Millisecond {
		dur = 300 * time.Millisecond
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(dur):
		return nil
	}
}

// PlayWAV simulates WAV file playback cleanly.
func (t *SimTransport) PlayWAV(ctx context.Context, _ string) error {
	return t.PlayPCM16(ctx, 48000, make([]int16, 4800))
}

// MixerState reports simulated mixer values.
func (t *SimTransport) MixerState() MixerState {
	t.mu.Lock()
	defer t.mu.Unlock()
	return MixerState{
		GainDB:        t.gainDB,
		SpeakerVolume: t.speakerVol,
		ALCEnabled:    t.alcEnabled,
		BackendLabel:  "SIM",
		SimMode:       true,
	}
}

// SetGainDB stores simulated PGA gain.
func (t *SimTransport) SetGainDB(db int) error {
	t.mu.Lock()
	t.gainDB = max(0, min(42, (db/3)*3))
	t.mu.Unlock()
	return nil
}

// SetSpeakerVolume stores simulated speaker output volume (0..100%).
func (t *SimTransport) SetSpeakerVolume(pct int) error {
	t.mu.Lock()
	t.speakerVol = max(0, min(100, pct))
	t.mu.Unlock()
	return nil
}

// SetALC stores simulated ALC flag.
func (t *SimTransport) SetALC(enabled bool) error {
	t.mu.Lock()
	t.alcEnabled = enabled
	t.mu.Unlock()
	return nil
}

type simStreamReader struct {
	parent    *SimTransport
	ctx       context.Context
	sr        int
	sampleIdx uint64
	rng       uint64
	closed    bool
}

func (r *simStreamReader) Close() error {
	r.closed = true
	return nil
}

func (r *simStreamReader) Read(p []byte) (int, error) {
	if r.closed {
		return 0, io.EOF
	}
	select {
	case <-r.ctx.Done():
		return 0, r.ctx.Err()
	default:
	}
	frames := len(p) / 4
	if frames == 0 {
		return 0, nil
	}
	if frames > 2048 {
		frames = 2048
	}
	r.parent.mu.Lock()
	scene := r.parent.scene
	fast := r.parent.fastMode
	gainScale := math.Pow(10.0, float64(r.parent.gainDB-24)/20.0)
	r.parent.mu.Unlock()

	for i := range frames {
		t := float64(r.sampleIdx) / float64(r.sr)
		r.sampleIdx++
		val := r.synthSample(scene, t) * gainScale
		val = max(-0.98, min(0.98, val))
		s16 := uint16(int16(math.Round(val * 32767.0)))
		off := i * 4
		binary.LittleEndian.PutUint16(p[off:off+2], s16)
		binary.LittleEndian.PutUint16(p[off+2:off+4], s16)
	}
	if !fast {
		wait := time.Duration(float64(frames)/float64(r.sr)*1e9) * time.Nanosecond
		select {
		case <-r.ctx.Done():
			return 0, r.ctx.Err()
		case <-time.After(wait):
		}
	}
	return frames * 4, nil
}

func (r *simStreamReader) synthSample(scene SimScene, t float64) float64 {
	noise := r.nextNoise() * 0.004
	switch scene {
	case SceneMachineFault:
		// 120 Hz fan hum + 3.4 kHz bearing race squeal + 12 Hz periodic knock
		fan := 0.16*math.Sin(2*math.Pi*120*t) + 0.07*math.Sin(2*math.Pi*240*t)
		squeal := 0.22 * math.Sin(2*math.Pi*(3420+80*math.Sin(2*math.Pi*9*t))*t)
		knockPhase := math.Mod(t*12.0, 1.0)
		knock := 0.35 * math.Exp(-knockPhase*28.0) * math.Sin(2*math.Pi*1450*t)
		return fan + squeal + knock + noise*3
	case SceneDTMF1337:
		// Cycles digits 1, 3, 3, 7 every 0.35s
		slot := int(t/0.35) % 4
		rows := [4]float64{697, 697, 697, 852}
		cols := [4]float64{1209, 1477, 1477, 1209}
		return 0.28*(math.Sin(2*math.Pi*rows[slot]*t)+math.Sin(2*math.Pi*cols[slot]*t)) + noise
	case SceneUltrasonic:
		// 21.5 kHz ultrasonic tracking beacon + 32.4 kHz SMPS coil whine + 50 Hz mains hum
		us1 := 0.32 * math.Sin(2*math.Pi*21500*t)
		us2 := 0.20 * math.Sin(2*math.Pi*32400*t)
		hum := 0.12*math.Sin(2*math.Pi*50*t) + 0.06*math.Sin(2*math.Pi*100*t)
		return us1 + us2 + hum + noise
	case SceneDopplerWave:
		// 19.5 kHz ultrasonic carrier + oscillating approaching/receding hand reflection (+/- 65 Hz)
		carrier := 0.25 * math.Sin(2*math.Pi*19500*t)
		shift := 65.0 * math.Sin(2*math.Pi*0.7*t)
		echo := 0.055 * math.Sin(2*math.Pi*(19500+shift)*t)
		return carrier + echo + noise
	case SceneSmokeAlarmT3:
		cyc := math.Mod(t, 1.0)
		if cyc < 0.45 || (cyc >= 0.55 && cyc < 0.90) {
			return 0.45*math.Sin(2*math.Pi*3150*t) + 0.08*math.Sin(2*math.Pi*6300*t) + noise
		}
		return noise
	case SceneQuietRoom:
		return r.nextNoise() * 0.0012
	case SceneBeltPluck:
		// Realistic Creality K1C / Voron GT2 belt pluck at 110.4 Hz every 1.25 s.
		cyc := math.Mod(t, 1.25)
		if cyc < 0.72 {
			env := math.Exp(-cyc * 4.2)
			return 0.42*env*(math.Sin(2*math.Pi*110.4*cyc)+0.45*math.Sin(2*math.Pi*220.8*cyc)+0.18*math.Sin(2*math.Pi*331.2*cyc)) + noise
		}
		return noise
	default:
		// Clean A4 440 Hz tone + gentle 2nd/3rd harmonics
		return 0.36*math.Sin(2*math.Pi*440.0*t) + 0.06*math.Sin(2*math.Pi*880.0*t) + 0.02*math.Sin(2*math.Pi*1320.0*t) + noise
	}
}

func (r *simStreamReader) nextNoise() float64 {
	x := r.rng
	x ^= x << 13
	x ^= x >> 7
	x ^= x << 17
	r.rng = x
	return (float64(x>>11)/float64(uint64(1)<<53))*2.0 - 1.0
}
