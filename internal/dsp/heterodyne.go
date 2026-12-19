package dsp

import "math"

const (
	// HeterodyneMinLOHz is the minimum tunable local oscillator frequency (18 kHz).
	HeterodyneMinLOHz = 18000.0
	// HeterodyneMaxLOHz is the maximum tunable local oscillator frequency (44 kHz).
	HeterodyneMaxLOHz = 44000.0
	// HeterodyneDefaultLOHz is the default ultrasonic listening frequency (24 kHz).
	HeterodyneDefaultLOHz = 24000.0
	// HeterodyneBandHalfHz is the audible low-pass cutoff (+/- 4.5 kHz around LO).
	HeterodyneBandHalfHz = 4500.0
	// HeterodyneHPFHz strips audible speech/music (< 17.5 kHz) before mixing to prevent feedback.
	HeterodyneHPFHz = 17500.0
)

// HeterodyneReading reports real-time ultrasonic frequency-shifter parameters & shifted audible level.
type HeterodyneReading struct {
	Active      bool    `json:"active"`
	LOFreqHz    float64 `json:"lo_freq_hz"`
	Gain        float32 `json:"gain"`
	OutRMSDBFS  float32 `json:"out_rms_dbfs"`
	WindowLoHz  float64 `json:"window_lo_hz"`
	WindowHiHz  float64 `json:"window_hi_hz"`
}

// biquad is a zero-allocation Direct Form II Transposed 2nd-order IIR filter.
type biquad struct {
	b0, b1, b2 float64
	a1, a2     float64
	z1, z2     float64
}

func (b *biquad) reset() { b.z1, b.z2 = 0, 0 }

func (b *biquad) step(x float64) float64 {
	y := b.b0*x + b.z1
	b.z1 = b.b1*x - b.a1*y + b.z2
	b.z2 = b.b2*x - b.a2*y
	return y
}

func designButterworthLPF(fc, sr float64) biquad {
	if sr <= 0 || fc >= sr*0.48 {
		return biquad{b0: 1}
	}
	k := math.Tan(math.Pi * fc / sr)
	k2 := k * k
	sqrt2 := math.Sqrt2
	norm := 1.0 / (1.0 + sqrt2*k + k2)
	return biquad{
		b0: k2 * norm,
		b1: 2 * k2 * norm,
		b2: k2 * norm,
		a1: 2 * (k2 - 1) * norm,
		a2: (1 - sqrt2*k + k2) * norm,
	}
}

func designButterworthHPF(fc, sr float64) biquad {
	if sr <= 0 || fc >= sr*0.48 {
		return biquad{b0: 1}
	}
	k := math.Tan(math.Pi * fc / sr)
	k2 := k * k
	sqrt2 := math.Sqrt2
	norm := 1.0 / (1.0 + sqrt2*k + k2)
	return biquad{
		b0: norm,
		b1: -2 * norm,
		b2: norm,
		a1: 2 * (k2 - 1) * norm,
		a2: (1 - sqrt2*k + k2) * norm,
	}
}

// HeterodyneShifter translates 18-48 kHz ultrasound into audible 0-4.5 kHz audio in real time (0 allocs).
type HeterodyneShifter struct {
	loHz    float64
	gain    float32
	phase   float64
	lastSR  int
	hpf     biquad
	lpf     biquad
	latest  HeterodyneReading
}

// NewHeterodyneShifter builds a zero-allocation real-time ultrasonic heterodyne listener.
func NewHeterodyneShifter() *HeterodyneShifter {
	h := &HeterodyneShifter{
		loHz: HeterodyneDefaultLOHz,
		gain: 4.0,
	}
	h.syncReading(false, float32(DBFloor))
	return h
}

// SetConfig updates local oscillator frequency (18..44 kHz) and boost gain (1..16x).
func (h *HeterodyneShifter) SetConfig(loHz float64, gain float32) {
	h.loHz = max(HeterodyneMinLOHz, min(HeterodyneMaxLOHz, loHz))
	h.gain = max(float32(1.0), min(float32(16.0), gain))
	h.syncReading(h.latest.Active, h.latest.OutRMSDBFS)
}

// Config returns current local oscillator frequency and gain.
func (h *HeterodyneShifter) Config() (float64, float32) { return h.loHz, h.gain }

// Latest returns the most recent HeterodyneReading snapshot.
func (h *HeterodyneShifter) Latest() HeterodyneReading { return h.latest }

// Reset clears filter state and oscillator phase.
func (h *HeterodyneShifter) Reset() {
	h.phase = 0
	h.hpf.reset()
	h.lpf.reset()
	h.syncReading(false, float32(DBFloor))
}

// ProcessToStereo shifts mono float32 capture samples into ear-safe stereo S16_LE audible output (0 allocs).
// dstStereo must have length >= 2*len(src).
func (h *HeterodyneShifter) ProcessToStereo(src []float32, sampleRate int, dstStereo []int16) HeterodyneReading {
	if sampleRate < 48000 || len(src) == 0 || len(dstStereo) < len(src)*2 {
		h.syncReading(false, float32(DBFloor))
		return h.latest
	}
	if h.lastSR != sampleRate {
		h.lastSR = sampleRate
		h.hpf = designButterworthHPF(HeterodyneHPFHz, float64(sampleRate))
		h.lpf = designButterworthLPF(HeterodyneBandHalfHz, float64(sampleRate))
	}
	lo := min(h.loHz, float64(sampleRate)*0.46)
	step := 2.0 * math.Pi * lo / float64(sampleRate)
	gain := float64(h.gain)
	var sumSq float64

	for i, x := range src {
		// 1. Strip audible speech/music below 17.5 kHz.
		us := h.hpf.step(float64(x))
		// 2. Mix down by f_LO -> shifts f_LO +/- 4.5 kHz into audible 0..4.5 kHz.
		mixed := us * 2.0 * math.Cos(h.phase)
		h.phase += step
		if h.phase >= 2.0*math.Pi {
			h.phase -= 2.0 * math.Pi
		}
		// 3. Low-pass audible band & apply smooth ear-safe tanh limiter (cap <= 0.65).
		aud := h.lpf.step(mixed)
		out := 0.65 * math.Tanh(aud*gain)
		sumSq += out * out
		s16 := int16(math.Round(out * 32767.0))
		dstStereo[2*i] = s16
		dstStereo[2*i+1] = s16
	}
	rms := math.Sqrt(sumSq / float64(len(src)))
	rmsDB := max(float32(DBFloor), float32(20.0*math.Log10(max(1e-6, rms))))
	h.syncReading(true, rmsDB)
	return h.latest
}

func (h *HeterodyneShifter) syncReading(active bool, rmsDB float32) {
	h.latest = HeterodyneReading{
		Active:     active,
		LOFreqHz:   h.loHz,
		Gain:       h.gain,
		OutRMSDBFS: rmsDB,
		WindowLoHz: max(18000, h.loHz-HeterodyneBandHalfHz),
		WindowHiHz: min(48000, h.loHz+HeterodyneBandHalfHz),
	}
}
