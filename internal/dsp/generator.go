package dsp

import "math"

// WaveformKind selects the synthesized output signal for Tone & Sweep Gen.
type WaveformKind uint8

const (
	WaveSine WaveformKind = iota
	WaveSquare
	WaveWhiteNoise
	WavePinkNoise
	WaveLogChirp
)

// String returns a short English label for WaveformKind.
func (w WaveformKind) String() string {
	switch w {
	case WaveSquare:
		return "SQUARE"
	case WaveWhiteNoise:
		return "WHITE"
	case WavePinkNoise:
		return "PINK"
	case WaveLogChirp:
		return "CHIRP"
	default:
		return "SINE"
	}
}

// ToneSpec describes one speaker synthesis request (volume strictly clamped <= 0.70 for ear safety).
type ToneSpec struct {
	Kind        WaveformKind
	FreqHz      float64
	EndFreqHz   float64 // Used by WaveLogChirp
	SampleRate  int
	DurationSec float64
	Amplitude   float64 // Clamped to [0.05, 0.70]
}

// SynthesizePCM16 renders ToneSpec into mono S16_LE PCM samples with smooth 10 ms fade-in/out.
func SynthesizePCM16(spec ToneSpec) []int16 {
	sr := spec.SampleRate
	if sr <= 0 {
		sr = 48000
	}
	dur := max(0.05, min(10.0, spec.DurationSec))
	amp := max(0.05, min(0.70, spec.Amplitude))
	freq := max(20.0, min(float64(sr)/2.0-100.0, spec.FreqHz))
	endFreq := spec.EndFreqHz
	if endFreq <= freq {
		endFreq = min(float64(sr)/2.0-500.0, max(freq*4.0, 12000.0))
	}

	n := int(math.Round(dur * float64(sr)))
	out := make([]int16, n)
	fade := min(n/4, sr/100) // 10 ms anti-click ramp

	var rngState uint64 = 0x9e3779b97f4a7c15
	var b0, b1, b2, b3, b4, b5, b6 float64
	kChirp := math.Log(endFreq/freq) / dur

	for i := range n {
		t := float64(i) / float64(sr)
		var v float64
		switch spec.Kind {
		case WaveSquare:
			if math.Sin(2.0*math.Pi*freq*t) >= 0 {
				v = 0.75
			} else {
				v = -0.75
			}
		case WaveWhiteNoise:
			v = nextUniform(&rngState)
		case WavePinkNoise:
			w := nextUniform(&rngState)
			b0 = 0.99886*b0 + w*0.0555179
			b1 = 0.99332*b1 + w*0.0750759
			b2 = 0.96900*b2 + w*0.1538520
			b3 = 0.86650*b3 + w*0.3104856
			b4 = 0.55000*b4 + w*0.5329522
			b5 = -0.7616*b5 - w*0.0168980
			v = (b0 + b1 + b2 + b3 + b4 + b5 + b6 + w*0.5362) * 0.14
			b6 = w * 0.115926
		case WaveLogChirp:
			phi := 2.0 * math.Pi * freq * (math.Exp(kChirp*t) - 1.0) / kChirp
			v = math.Sin(phi)
		default:
			v = math.Sin(2.0 * math.Pi * freq * t)
		}

		env := 1.0
		if fade > 0 {
			if i < fade {
				env = float64(i) / float64(fade)
			} else if i >= n-fade {
				env = float64(n-1-i) / float64(fade)
			}
		}
		sample := max(-0.99, min(0.99, v*amp*env))
		out[i] = int16(math.Round(sample * 32767.0))
	}
	return out
}

func nextUniform(state *uint64) float64 {
	x := *state
	x ^= x << 13
	x ^= x >> 7
	x ^= x << 17
	*state = x
	return (float64(x>>11)/float64(uint64(1)<<53))*2.0 - 1.0
}
