package dsp

import "math"

const (
	yinMaxLag   = 400 // Supports down to 40 Hz at 16 kHz
	yinMinLag   = 4   // Supports up to 4000 Hz at 16 kHz
	yinThresh   = 0.18
	yinMinRMS   = 0.008
	a4FreqHz    = 440.0
	a4MIDINote  = 69.0
)

var chromaticNotes = [12]string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}

// PitchResult holds one YIN fundamental frequency and chromatic tuning measurement.
type PitchResult struct {
	FreqHz   float32 `json:"freq_hz"`
	NoteName string  `json:"note"`
	Octave   int     `json:"octave"`
	CentsOff int     `json:"cents_off"`
	Clarity  float32 `json:"clarity"`
	Voiced   bool    `json:"voiced"`
}

// YINDetector performs zero-allocation YIN CMNDF fundamental pitch detection on 16 kHz audio.
type YINDetector struct {
	diff  [yinMaxLag + 2]float32
	cmndf [yinMaxLag + 2]float32
}

// NewYINDetector creates a reusable YIN pitch workspace.
func NewYINDetector() *YINDetector {
	return &YINDetector{}
}

// Detect estimates F0 in [50..4000 Hz] from a mono PCM slice (recommended len >= 1024 at 16 kHz).
// Runs with 0 heap allocations.
func (y *YINDetector) Detect(samples []float32, sampleRate int) PitchResult {
	if sampleRate <= 0 || len(samples) < 64 {
		return PitchResult{}
	}
	var sumSq float64
	for _, s := range samples {
		sumSq += float64(s) * float64(s)
	}
	if math.Sqrt(sumSq/float64(len(samples))) < yinMinRMS {
		return PitchResult{}
	}

	maxLag := min(yinMaxLag, len(samples)/2-1)
	minLag := max(yinMinLag, sampleRate/4000)
	if maxLag <= minLag+2 {
		return PitchResult{}
	}
	win := len(samples) - maxLag
	y.computeCMNDF(samples, win, maxLag)

	tau := y.findBestLag(minLag, maxLag)
	if tau <= 0 {
		return PitchResult{}
	}
	refined := y.parabolicRefine(tau, maxLag)
	if refined <= 0 {
		return PitchResult{}
	}
	freq := float64(sampleRate) / refined
	note, oct, cents := FreqToNote(freq)
	clarity := max(float32(0), min(float32(1), 1.0-y.cmndf[tau]))
	return PitchResult{
		FreqHz:   float32(freq),
		NoteName: note,
		Octave:   oct,
		CentsOff: cents,
		Clarity:  clarity,
		Voiced:   true,
	}
}

func (y *YINDetector) computeCMNDF(samples []float32, win, maxLag int) {
	y.diff[0] = 0
	y.cmndf[0] = 1
	var running float32
	for tau := 1; tau <= maxLag; tau++ {
		var sum float32
		for j := range win {
			d := samples[j] - samples[j+tau]
			sum += d * d
		}
		y.diff[tau] = sum
		running += sum
		if running > 1e-12 {
			y.cmndf[tau] = sum * float32(tau) / running
		} else {
			y.cmndf[tau] = 1
		}
	}
}

func (y *YINDetector) findBestLag(minLag, maxLag int) int {
	for tau := minLag; tau < maxLag; tau++ {
		if y.cmndf[tau] < yinThresh {
			for tau+1 < maxLag && y.cmndf[tau+1] < y.cmndf[tau] {
				tau++
			}
			return tau
		}
	}
	return 0
}

func (y *YINDetector) parabolicRefine(tau, maxLag int) float64 {
	if tau <= 1 || tau >= maxLag {
		return float64(tau)
	}
	s0, s1, s2 := float64(y.cmndf[tau-1]), float64(y.cmndf[tau]), float64(y.cmndf[tau+1])
	denom := 2.0 * (2.0*s1 - s2 - s0)
	if math.Abs(denom) < 1e-9 {
		return float64(tau)
	}
	shift := max(-0.5, min(0.5, (s2-s0)/denom))
	return float64(tau) + shift
}

// FreqToNote converts a frequency in Hz to nearest 12-TET note name, octave, and cents error.
func FreqToNote(hz float64) (note string, octave, cents int) {
	if hz <= 0 || math.IsNaN(hz) || math.IsInf(hz, 0) {
		return "--", 0, 0
	}
	midi := a4MIDINote + 12.0*math.Log2(hz/a4FreqHz)
	nearest := int(math.Round(midi))
	cents = int(math.Round((midi - float64(nearest)) * 100.0))
	idx := ((nearest % 12) + 12) % 12
	octave = (nearest / 12) - 1
	return chromaticNotes[idx], octave, cents
}
