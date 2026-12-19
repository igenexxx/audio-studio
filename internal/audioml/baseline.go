package audioml

import (
	"math"

	"audio-studio/internal/dsp"
)

const (
	// BaselineBands matches the 32 Mel bands used across acoustic monitoring.
	BaselineBands = dsp.MLNumMels

	defaultAlpha   = 0.04
	defaultMinStd  = 0.035 // In normalized [0,1] Log-Mel space (~3.1 dB)
	defaultFreezeZ = 3.0
	defaultAlertZ  = 3.6
	defaultWarmup  = 30 // ~1.5s warmup before auto-recording anomalies
)

// BaselineConfig configures per-band EWMA acoustic noise-floor modeling with burst-freeze.
type BaselineConfig struct {
	Alpha         float64
	MinStd        float64
	FreezeZ       float64
	AlertZ        float64
	WarmupSamples uint32
}

// DefaultBaselineConfig returns calibrated acoustic baseline defaults.
func DefaultBaselineConfig() BaselineConfig {
	return BaselineConfig{
		Alpha:         defaultAlpha,
		MinStd:        defaultMinStd,
		FreezeZ:       defaultFreezeZ,
		AlertZ:        defaultAlertZ,
		WarmupSamples: defaultWarmup,
	}
}

// BandAnomaly summarizes the strongest spectral deviation against BandBaseline.
type BandAnomaly struct {
	PeakBand    int                     `json:"peak_band"`
	PeakFreqHz  float32                 `json:"peak_freq_hz"`
	MaxZ        float32                 `json:"max_z"`
	ActiveBands int                     `json:"active_bands"`
	BandZ       [BaselineBands]float32  `json:"band_z"`
	Ready       bool                    `json:"ready"`
}

type bandStat struct {
	mean    float64
	m2      float64
	varEWMA float64
	samples uint32
}

// BandBaseline tracks online per-Mel-band acoustic background (mean + variance) with Burst-Freeze.
// All hot-path operations perform 0 heap allocations.
type BandBaseline struct {
	cfg      BaselineConfig
	bands    [BaselineBands]bandStat
	learning bool
}

// NewBandBaseline constructs a sanitized BandBaseline.
func NewBandBaseline(cfg BaselineConfig) *BandBaseline {
	if cfg.Alpha <= 0 || cfg.Alpha > 1 || math.IsNaN(cfg.Alpha) {
		cfg.Alpha = defaultAlpha
	}
	if cfg.MinStd <= 0 || math.IsNaN(cfg.MinStd) {
		cfg.MinStd = defaultMinStd
	}
	if cfg.FreezeZ <= 0 || math.IsNaN(cfg.FreezeZ) {
		cfg.FreezeZ = defaultFreezeZ
	}
	if cfg.AlertZ <= 0 || math.IsNaN(cfg.AlertZ) {
		cfg.AlertZ = defaultAlertZ
	}
	if cfg.WarmupSamples == 0 {
		cfg.WarmupSamples = defaultWarmup
	}
	return &BandBaseline{cfg: cfg}
}

// Reset clears all learned band statistics.
func (b *BandBaseline) Reset() {
	clear(b.bands[:])
	b.learning = false
}

// StartLearning resets statistics and forces rapid adaptation until StopLearning is called.
func (b *BandBaseline) StartLearning() {
	clear(b.bands[:])
	b.learning = true
}

// StopLearning freezes rapid calibration and returns to burst-freeze monitoring mode.
func (b *BandBaseline) StopLearning() {
	b.learning = false
}

// Learning reports whether explicit room/machine calibration is active.
func (b *BandBaseline) Learning() bool { return b.learning }

// Ready reports whether all bands have completed warmup samples.
func (b *BandBaseline) Ready() bool {
	return b.bands[0].samples >= b.cfg.WarmupSamples
}

// Samples returns the number of frames observed since last Reset.
func (b *BandBaseline) Samples() uint32 { return b.bands[0].samples }

// Update ingests one normalized [32]float32 Log-Mel frame and evaluates per-band Z-scores (0 allocs).
// Enforces the Burst-Freeze Invariant: bands with z >= FreezeZ never update the baseline outside explicit learning.
func (b *BandBaseline) Update(mel *[BaselineBands]float32, melFE *dsp.MelFrontend) BandAnomaly {
	var out BandAnomaly
	ready := b.Ready()
	out.Ready = ready

	for i := range BaselineBands {
		v := float64(mel[i])
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		st := &b.bands[i]
		z := 0.0
		if st.samples >= b.cfg.WarmupSamples {
			std := math.Max(math.Sqrt(st.varEWMA), b.cfg.MinStd)
			z = (v - st.mean) / std
		}
		out.BandZ[i] = float32(z)
		if ready && float32(z) > out.MaxZ {
			out.MaxZ = float32(z)
			out.PeakBand = i
		}
		if ready && z >= b.cfg.AlertZ {
			out.ActiveBands++
		}

		// Burst-Freeze Invariant: never poison baseline with active upward anomalies.
		if !b.learning && st.samples >= b.cfg.WarmupSamples && z >= b.cfg.FreezeZ {
			continue
		}
		b.updateBandStat(st, v)
	}
	if melFE != nil {
		out.PeakFreqHz = melFE.CenterFreqHz(out.PeakBand)
	}
	return out
}

// MeanProfile fills dst with the current baseline mean per Mel band (0 allocs).
func (b *BandBaseline) MeanProfile(dst *[BaselineBands]float32) {
	for i := range BaselineBands {
		dst[i] = float32(b.bands[i].mean)
	}
}

func (b *BandBaseline) updateBandStat(st *bandStat, v float64) {
	if st.samples < b.cfg.WarmupSamples || b.learning {
		st.samples++
		delta := v - st.mean
		st.mean += delta / float64(st.samples)
		delta2 := v - st.mean
		st.m2 += delta * delta2
		if st.samples > 1 {
			st.varEWMA = st.m2 / float64(st.samples-1)
		}
		return
	}
	alpha := b.cfg.Alpha
	diff := v - st.mean
	st.mean += alpha * diff
	st.varEWMA = (1.0-alpha)*st.varEWMA + alpha*(diff*diff)
}
