package dsp

import "math"

const (
	// MLSampleRate is the canonical 16 kHz frontend rate for SoundNet-2D and AnomalyAE-2D.
	MLSampleRate = 16000
	// MLFFTSize is the STFT window length matching ml-lab/audio_ml/taxonomy.py.
	MLFFTSize = 512
	// MLHopSize is the STFT hop length (16 ms at 16 kHz).
	MLHopSize = 256
	// MLNumMels is the canonical Mel filterbank height.
	MLNumMels = 32
	// MLFMinHz and MLFMaxHz bound the HTK Mel filterbank.
	MLFMinHz = 60.0
	MLFMaxHz = 7800.0
	// SoundNetFrames is the temporal width of SoundNet-2D input [2][32][48].
	SoundNetFrames = 48
	// AnomalyFrames is the temporal width of AnomalyAE-2D input [1][32][32].
	AnomalyFrames = 32

	mlNumBins = MLFFTSize/2 + 1 // 257
)

// HzToMel converts frequency in Hz to the HTK Mel scale.
func HzToMel(hz float64) float64 {
	return 2595.0 * math.Log10(1.0+hz/700.0)
}

// MelToHz converts HTK Mel value back to Hz.
func MelToHz(mel float64) float64 {
	return 700.0 * (math.Pow(10.0, mel/2595.0) - 1.0)
}

// MelFrontend computes bit-exact Log-Mel frames matching ml-lab/audio_ml/dsp_parity.py
// with zero heap allocations on the hot path.
type MelFrontend struct {
	fft     *FFTPlan
	weights [MLNumMels][mlNumBins]float32
	powBuf  [mlNumBins]float32
	ring    [SoundNetFrames][MLNumMels]float32
	ringPos int
	filled  int
	center  [MLNumMels]float32
}

// NewMelFrontend builds the normalized triangular HTK Mel filterbank.
func NewMelFrontend() *MelFrontend {
	m := &MelFrontend{
		fft: NewFFTPlan(MLFFTSize, WindowHann),
	}
	mMin := HzToMel(MLFMinHz)
	mMax := HzToMel(MLFMaxHz)
	var hzPts [MLNumMels + 2]float64
	for i := range MLNumMels + 2 {
		mel := mMin + (mMax-mMin)*float64(i)/float64(MLNumMels+1)
		hzPts[i] = MelToHz(mel)
	}
	binHz := float64(MLSampleRate) / float64(MLFFTSize)
	for band := range MLNumMels {
		fLeft, fCenter, fRight := hzPts[band], hzPts[band+1], hzPts[band+2]
		m.center[band] = float32(fCenter)
		var sum float64
		for b := range mlNumBins {
			f := float64(b) * binHz
			var w float64
			if f >= fLeft && f <= fCenter && fCenter > fLeft {
				w = (f - fLeft) / (fCenter - fLeft)
			} else if f > fCenter && f <= fRight && fRight > fCenter {
				w = (fRight - f) / (fRight - fCenter)
			}
			m.weights[band][b] = float32(w)
			sum += float64(m.weights[band][b])
		}
		if sum > 1e-8 {
			inv := float32(1.0 / sum)
			for b := range mlNumBins {
				m.weights[band][b] *= inv
			}
		}
	}
	return m
}

// CenterFreqHz returns the center frequency in Hz of Mel band index [0..31].
func (m *MelFrontend) CenterFreqHz(band int) float32 {
	if band < 0 || band >= MLNumMels {
		return 0
	}
	return m.center[band]
}

// Reset clears the sliding Mel ring buffer.
func (m *MelFrontend) Reset() {
	clear(m.ring[:])
	m.ringPos = 0
	m.filled = 0
}

// ReadySoundNet reports whether at least 48 frames have been pushed.
func (m *MelFrontend) ReadySoundNet() bool { return m.filled >= SoundNetFrames }

// ReadyAnomaly reports whether at least 32 frames have been pushed.
func (m *MelFrontend) ReadyAnomaly() bool { return m.filled >= AnomalyFrames }

// ComputeFrame evaluates one 512-sample 16 kHz frame into calibrated Log-Mel [0, 1] (0 allocs).
func (m *MelFrontend) ComputeFrame(samples512 []float32, out *[MLNumMels]float32) {
	m.fft.PowerSpectrum(samples512, m.powBuf[:])
	for band := range MLNumMels {
		var energy float32
		wRow := &m.weights[band]
		for b := range mlNumBins {
			energy += wRow[b] * m.powBuf[b]
		}
		if energy < 1e-10 {
			energy = 1e-10
		}
		db := float32(10.0 * math.Log10(float64(energy)))
		norm := (db - float32(DBFloor)) / float32(-DBFloor)
		out[band] = clamp01(norm)
	}
}

// PushFrame computes and appends one 512-sample 16 kHz window into the sliding ring buffer.
func (m *MelFrontend) PushFrame(samples512 []float32) [MLNumMels]float32 {
	var frame [MLNumMels]float32
	m.ComputeFrame(samples512, &frame)
	m.ring[m.ringPos] = frame
	m.ringPos = (m.ringPos + 1) % SoundNetFrames
	if m.filled < SoundNetFrames {
		m.filled++
	}
	return frame
}

// ExtractSoundNetTensor fills dst with [2][32][48] (Ch0=Log-Mel, Ch1=Delta) in chronological order (0 allocs).
func (m *MelFrontend) ExtractSoundNetTensor(dst *[2 * MLNumMels * SoundNetFrames]float32) {
	const plane = MLNumMels * SoundNetFrames
	start := m.ringPos
	if m.filled < SoundNetFrames {
		start = 0
	}
	for t := range SoundNetFrames {
		var src [MLNumMels]float32
		if t < m.filled {
			idx := (start + t) % SoundNetFrames
			src = m.ring[idx]
		}
		for band := range MLNumMels {
			v := src[band]
			dst[band*SoundNetFrames+t] = v
			if t == 0 {
				dst[plane+band*SoundNetFrames+t] = 0
			} else {
				prev := dst[band*SoundNetFrames+(t-1)]
				dst[plane+band*SoundNetFrames+t] = clampSigned((v - prev) * 4.0)
			}
		}
	}
}

// ExtractAnomalyPatch fills dst with [1][32][32] gain-invariant mean-centered Log-Mel (0 allocs).
func (m *MelFrontend) ExtractAnomalyPatch(dst *[MLNumMels * AnomalyFrames]float32) {
	var sum float64
	for t := range AnomalyFrames {
		var src [MLNumMels]float32
		if m.filled > 0 {
			offset := m.filled - AnomalyFrames + t
			if offset >= 0 {
				base := m.ringPos - m.filled
				if base < 0 {
					base += SoundNetFrames
				}
				src = m.ring[(base+offset)%SoundNetFrames]
			}
		}
		for band := range MLNumMels {
			v := src[band]
			dst[band*AnomalyFrames+t] = v
			sum += float64(v)
		}
	}
	meanV := float32(sum / float64(MLNumMels*AnomalyFrames))
	for i := range dst {
		dst[i] = clamp01((dst[i]-meanV)*2.5 + 0.5)
	}
}

// DecimateTo16k downsamples 48 kHz (3:1) or 96 kHz (6:1) mono PCM to 16 kHz using boxcar anti-alias averaging.
// Returns the number of 16 kHz samples written into dst (0 allocs).
func DecimateTo16k(src []float32, srcRate int, dst []float32) int {
	if srcRate <= MLSampleRate || srcRate%MLSampleRate != 0 {
		n := min(len(src), len(dst))
		copy(dst[:n], src[:n])
		return n
	}
	factor := srcRate / MLSampleRate
	outN := min(len(src)/factor, len(dst))
	inv := float32(1.0 / float64(factor))
	for i := range outN {
		var acc float32
		base := i * factor
		for k := range factor {
			acc += src[base+k]
		}
		dst[i] = acc * inv
	}
	return outN
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampSigned(v float32) float32 {
	if v < -1 {
		return -1
	}
	if v > 1 {
		return 1
	}
	return v
}
