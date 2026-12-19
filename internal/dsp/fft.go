package dsp

import "math"

const (
	// MaxFFTSize is the maximum supported Radix-2 FFT length (2048 at 96 kHz = 46.875 Hz/bin).
	MaxFFTSize = 2048
	// DisplayBins is the canonical number of frequency columns for 320x170 LCD spectrum/waterfall views.
	DisplayBins = 64
	// DBFloor is the canonical acoustic floor in dBFS.
	DBFloor = -90.0
)

// WindowKind selects the time-domain FFT tapering window.
type WindowKind uint8

const (
	WindowHann WindowKind = iota
	WindowBlackmanHarris
)

// ScaleMode selects the frequency-axis mapping for spectrum & waterfall displays.
type ScaleMode uint8

const (
	ScaleLogRTA ScaleMode = iota
	ScaleLinear
	ScaleMel
)

// String returns a concise English badge label for ScaleMode.
func (s ScaleMode) String() string {
	switch s {
	case ScaleLinear:
		return "LIN"
	case ScaleMel:
		return "MEL"
	default:
		return "LOG"
	}
}

// FFTPlan precomputes bit-reversal, twiddle factors, and window coefficients for 0-alloc transforms.
type FFTPlan struct {
	n      int
	bits   int
	window [MaxFFTSize]float32
	bitRev [MaxFFTSize]int
	cosTab [MaxFFTSize / 2]float64
	sinTab [MaxFFTSize / 2]float64
	re     [MaxFFTSize]float64
	im     [MaxFFTSize]float64
}

// NewFFTPlan constructs a precomputed Radix-2 plan for n in {512, 1024, 2048}.
func NewFFTPlan(n int, kind WindowKind) *FFTPlan {
	if n != 512 && n != 1024 && n != 2048 {
		n = 1024
	}
	p := &FFTPlan{n: n}
	for (1 << p.bits) < n {
		p.bits++
	}
	for i := range n {
		p.bitRev[i] = reverseBits(i, p.bits)
		p.window[i] = windowCoeff(i, n, kind)
	}
	for k := range n / 2 {
		ang := -2.0 * math.Pi * float64(k) / float64(n)
		p.cosTab[k] = math.Cos(ang)
		p.sinTab[k] = math.Sin(ang)
	}
	return p
}

// Size returns the FFT length N.
func (p *FFTPlan) Size() int { return p.n }

// Bins returns the number of one-sided positive frequency bins (N/2 + 1).
func (p *FFTPlan) Bins() int { return p.n/2 + 1 }

// PowerSpectrum computes Parseval-normalized power |FFT(x * window)|^2 / N^2 into dst[0..N/2].
// Runs with 0 heap allocations.
func (p *FFTPlan) PowerSpectrum(src []float32, dst []float32) {
	n := p.n
	limit := min(len(src), n)
	for i := range n {
		var v float64
		if i < limit {
			v = float64(src[i]) * float64(p.window[i])
		}
		j := p.bitRev[i]
		p.re[j] = v
		p.im[j] = 0
	}
	p.executeRadix2()
	invN2 := 1.0 / float64(n*n)
	bins := min(len(dst), n/2+1)
	for k := range bins {
		r, im := p.re[k], p.im[k]
		dst[k] = float32((r*r + im*im) * invN2)
	}
}

// MagnitudeDB computes one-sided Hann-calibrated dBFS spectrum clamped to [DBFloor, 0] into dst[0..N/2] with 0 allocs.
// A full-scale 0 dBFS sine wave maps to ~0 dBFS instead of -12 dBFS (coherent gain compensation).
func (p *FFTPlan) MagnitudeDB(src []float32, dst []float32) {
	p.PowerSpectrum(src, dst)
	bins := min(len(dst), p.n/2+1)
	for k := range bins {
		gain := 16.0 // One-sided (2x) + Hann coherent gain (2x) squared = 16x (+12.04 dB)
		if k == 0 || k == p.n/2 {
			gain = 4.0
		}
		v := float64(dst[k]) * gain
		if v < 1e-10 {
			v = 1e-10
		}
		db := 10.0 * math.Log10(v)
		if db < DBFloor {
			db = DBFloor
		} else if db > 0 {
			db = 0
		}
		dst[k] = float32(db)
	}
}

func (p *FFTPlan) executeRadix2() {
	n := p.n
	for size := 2; size <= n; size <<= 1 {
		half := size >> 1
		step := n / size
		for base := 0; base < n; base += size {
			for k := range half {
				tw := k * step
				wr, wi := p.cosTab[tw], p.sinTab[tw]
				uIdx := base + k
				vIdx := uIdx + half
				tr := wr*p.re[vIdx] - wi*p.im[vIdx]
				ti := wr*p.im[vIdx] + wi*p.re[vIdx]
				p.re[vIdx] = p.re[uIdx] - tr
				p.im[vIdx] = p.im[uIdx] - ti
				p.re[uIdx] += tr
				p.im[uIdx] += ti
			}
		}
	}
}

// MapSpectrumToColumns projects dB bins onto outCols display columns using ScaleMode.
// fMinHz and fMaxHz bound the rendered frequency span; runs with 0 allocs.
func MapSpectrumToColumns(dbBins []float32, sampleRate int, mode ScaleMode, fMinHz, fMaxHz float64, out []float32) {
	nCols := len(out)
	nBins := len(dbBins)
	if nCols == 0 || nBins < 2 || sampleRate <= 0 {
		return
	}
	nyq := float64(sampleRate) / 2.0
	fLo := max(20.0, min(fMinHz, nyq-100.0))
	fHi := max(fLo+100.0, min(fMaxHz, nyq))
	binHz := nyq / float64(nBins-1)

	for c := range nCols {
		f0 := columnFreq(c, nCols, mode, fLo, fHi)
		f1 := columnFreq(c+1, nCols, mode, fLo, fHi)
		b0 := max(0, min(nBins-1, int(math.Floor(f0/binHz))))
		b1 := max(b0, min(nBins-1, int(math.Ceil(f1/binHz))))
		peak := float32(DBFloor)
		for b := b0; b <= b1; b++ {
			if dbBins[b] > peak {
				peak = dbBins[b]
			}
		}
		out[c] = peak
	}
}

// ColumnCenterFreqHz returns the center frequency in Hz for display column col of total cols.
func ColumnCenterFreqHz(col, total int, mode ScaleMode, fLo, fHi float64) float64 {
	if total <= 0 {
		return fLo
	}
	f0 := columnFreq(col, total, mode, fLo, fHi)
	f1 := columnFreq(col+1, total, mode, fLo, fHi)
	return 0.5 * (f0 + f1)
}

func columnFreq(idx, total int, mode ScaleMode, fLo, fHi float64) float64 {
	t := float64(idx) / float64(total)
	switch mode {
	case ScaleLinear:
		return fLo + (fHi-fLo)*t
	case ScaleMel:
		m0 := HzToMel(fLo)
		m1 := HzToMel(fHi)
		return MelToHz(m0 + (m1-m0)*t)
	default:
		return fLo * math.Pow(fHi/fLo, t)
	}
}

func reverseBits(v, bits int) int {
	var r int
	for range bits {
		r = (r << 1) | (v & 1)
		v >>= 1
	}
	return r
}

func windowCoeff(i, n int, kind WindowKind) float32 {
	if n <= 1 {
		return 1
	}
	x := 2.0 * math.Pi * float64(i) / float64(n-1)
	if kind == WindowBlackmanHarris {
		return float32(0.35875 - 0.48829*math.Cos(x) + 0.14128*math.Cos(2*x) - 0.01168*math.Cos(3*x))
	}
	return float32(0.5 * (1.0 - math.Cos(x)))
}
