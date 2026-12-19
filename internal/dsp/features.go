package dsp

import "math"

// DCBlocker removes ES8389 ADC bias offsets using y[n] = x[n] - x[n-1] + R*y[n-1].
type DCBlocker struct {
	r     float32
	prevX float32
	prevY float32
}

// NewDCBlocker returns a 1st-order DC-blocking high-pass filter (default R=0.995).
func NewDCBlocker() *DCBlocker {
	return &DCBlocker{r: 0.995}
}

// Reset zeroes the internal filter state.
func (d *DCBlocker) Reset() {
	d.prevX = 0
	d.prevY = 0
}

// ProcessInPlace removes DC offset from buf with 0 heap allocations.
func (d *DCBlocker) ProcessInPlace(buf []float32) {
	px, py, r := d.prevX, d.prevY, d.r
	for i, xi := range buf {
		yi := xi - px + r*py
		buf[i] = yi
		px = xi
		py = yi
	}
	d.prevX, d.prevY = px, py
}

// AcousticFeatures summarizes time-domain and spectral-domain diagnostics for one frame.
type AcousticFeatures struct {
	RMSDBFS      float32 `json:"rms_dbfs"`
	PeakDBFS     float32 `json:"peak_dbfs"`
	CrestFactor  float32 `json:"crest_factor"`
	ZCR          float32 `json:"zcr"`
	CentroidHz   float32 `json:"centroid_hz"`
	Flatness     float32 `json:"flatness"`
	Flux         float32 `json:"flux"`
	RolloffHz    float32 `json:"rolloff_hz"`
	PeakFreqHz   float32 `json:"peak_freq_hz"`
	PeakBinDBFS  float32 `json:"peak_bin_dbfs"`
	THDPct       float32 `json:"thd_pct"`
	ClippingFlag bool    `json:"clipping"`
}

// ComputeTimeFeatures calculates RMS/Peak dBFS, Crest Factor, ZCR, and clipping (0 allocs).
func ComputeTimeFeatures(samples []float32) (rmsDB, peakDB, crest, zcr float32, clipped bool) {
	n := len(samples)
	if n == 0 {
		return float32(DBFloor), float32(DBFloor), 0, 0, false
	}
	var sumSq float64
	var peak float32
	var crossings int
	prev := samples[0]
	for i, v := range samples {
		av := v
		if av < 0 {
			av = -av
		}
		if av > peak {
			peak = av
		}
		if av >= 0.98 {
			clipped = true
		}
		sumSq += float64(v) * float64(v)
		if i > 0 && ((prev >= 0 && v < 0) || (prev < 0 && v >= 0)) {
			crossings++
		}
		prev = v
	}
	rms := math.Sqrt(sumSq / float64(n))
	rmsDB = float32(max(DBFloor, 20.0*math.Log10(max(rms, 1e-5))))
	peakDB = float32(max(DBFloor, 20.0*math.Log10(max(float64(peak), 1e-5))))
	if rms > 1e-6 {
		crest = float32(float64(peak) / rms)
	}
	zcr = float32(crossings) / float32(n)
	return rmsDB, peakDB, crest, zcr, clipped
}

// ComputeSpectralFeatures computes Centroid, Flatness, Flux, Roll-off (85%), Peak Hz, and THD (0 allocs).
func ComputeSpectralFeatures(power, prevPower []float32, sampleRate int) AcousticFeatures {
	var out AcousticFeatures
	nBins := len(power)
	if nBins < 4 || sampleRate <= 0 {
		out.PeakBinDBFS = float32(DBFloor)
		return out
	}
	binHz := float64(sampleRate) / float64((nBins-1)*2)
	var sumP, weightedF, logSum, flux float64
	bestBin := 1
	bestP := float32(0)

	for b := 1; b < nBins; b++ {
		p := float64(power[b])
		if p < 1e-12 {
			p = 1e-12
		}
		sumP += p
		weightedF += p * float64(b) * binHz
		logSum += math.Log(p)
		if power[b] > bestP {
			bestP = power[b]
			bestBin = b
		}
		if b < len(prevPower) {
			d := float64(power[b] - prevPower[b])
			if d > 0 {
				flux += d
			}
		}
	}

	if sumP > 1e-10 {
		out.CentroidHz = float32(weightedF / sumP)
		geoMean := math.Exp(logSum / float64(nBins-1))
		arithMean := sumP / float64(nBins-1)
		out.Flatness = float32(min(1.0, geoMean/max(arithMean, 1e-12)))
		target := 0.85 * sumP
		var acc float64
		for b := 1; b < nBins; b++ {
			acc += float64(power[b])
			if acc >= target {
				out.RolloffHz = float32(float64(b) * binHz)
				break
			}
		}
	}
	out.Flux = float32(math.Sqrt(flux))
	out.PeakFreqHz = float32(parabolicPeakBin(power, bestBin) * binHz)
	out.PeakBinDBFS = float32(max(DBFloor, 10.0*math.Log10(max(float64(bestP), 1e-10))))
	out.THDPct = estimateTHD(power, bestBin)
	return out
}

func parabolicPeakBin(power []float32, idx int) float64 {
	if idx <= 1 || idx >= len(power)-1 {
		return float64(idx)
	}
	a := math.Log(max(float64(power[idx-1]), 1e-12))
	b := math.Log(max(float64(power[idx]), 1e-12))
	c := math.Log(max(float64(power[idx+1]), 1e-12))
	denom := a - 2*b + c
	if math.Abs(denom) < 1e-9 {
		return float64(idx)
	}
	delta := max(-0.5, min(0.5, 0.5*(a-c)/denom))
	return float64(idx) + delta
}

func estimateTHD(power []float32, fundBin int) float32 {
	if fundBin < 2 || fundBin >= len(power) {
		return 0
	}
	fPow := bandPeak(power, fundBin)
	if fPow < 1e-9 {
		return 0
	}
	var harmSum float64
	for h := 2; h <= 5; h++ {
		hb := fundBin * h
		if hb >= len(power)-1 {
			break
		}
		harmSum += float64(bandPeak(power, hb))
	}
	return float32(min(100.0, 100.0*math.Sqrt(harmSum/float64(fPow))))
}

func bandPeak(power []float32, center int) float32 {
	lo := max(1, center-1)
	hi := min(len(power)-1, center+1)
	var sum float32
	for b := lo; b <= hi; b++ {
		sum += power[b]
	}
	return sum
}
