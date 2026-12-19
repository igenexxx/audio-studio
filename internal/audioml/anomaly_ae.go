package audioml

import (
	"fmt"

	"audio-studio/internal/dsp"
)

const (
	anomalyAELayerCount = 12
	anomalyBottleneck   = 32
	anomalyMaxBuf       = 16 * 32 * 32 // 16384 float32 (largest upsampled decoder tensor)
)

// AnomalyVerdict represents the hysteresis-smoothed acoustic watch status.
type AnomalyVerdict uint8

const (
	VerdictNormal AnomalyVerdict = iota
	VerdictWatch
	VerdictAnomaly
)

// String returns an uppercase English status badge for AnomalyVerdict.
func (v AnomalyVerdict) String() string {
	switch v {
	case VerdictWatch:
		return "WATCH"
	case VerdictAnomaly:
		return "ANOMALY"
	default:
		return "NORMAL"
	}
}

// AnomalyPrediction holds one zero-allocation AnomalyAE-2D reconstruction analysis.
type AnomalyPrediction struct {
	ReconMSE    float32                    `json:"recon_mse"`
	NeuralZ     float32                    `json:"neural_z"`
	NeuralScore float32                    `json:"neural_score"` // 0..100 normalized severity
	PeakBand    int                        `json:"peak_band"`
	PeakFreqHz  float32                    `json:"peak_freq_hz"`
	BandError   [dsp.MLNumMels]float32     `json:"band_error"`
}

// FusedAnomaly combines BandBaseline Z-score + AnomalyAE neural reconstruction + SpectralFlux.
type FusedAnomaly struct {
	FusedScore  float32                `json:"fused_score"` // 0..100
	Verdict     AnomalyVerdict         `json:"verdict"`
	BaselineZ   float32                `json:"baseline_z"`
	NeuralScore float32                `json:"neural_score"`
	PeakBand    int                    `json:"peak_band"`
	PeakFreqHz  float32                `json:"peak_freq_hz"`
	BandHeat    [dsp.MLNumMels]float32 `json:"band_heat"` // 0..1 combined per-band anomaly intensity
}

// AnomalyAEWorkspace holds pre-allocated buffers for 0-alloc AnomalyAE-2D inference.
type AnomalyAEWorkspace struct {
	bufA   [anomalyMaxBuf]float32
	bufB   [anomalyMaxBuf]float32
	qBuf   [anomalyMaxBuf]int8
	latent [anomalyBottleneck]float32
	recon  [dsp.MLNumMels * dsp.AnomalyFrames]float32
}

// ValidateAnomalyAE checks that m matches the canonical 12-layer AnomalyAE-2D topology.
func ValidateAnomalyAE(m *CZMLModel) error {
	if m == nil || m.Domain != DomainAudioAnomalyAE {
		return fmt.Errorf("%w: expected DomainAudioAnomalyAE (%d)", ErrCZMLDomainMismatch, DomainAudioAnomalyAE)
	}
	if len(m.Layers) != anomalyAELayerCount {
		return fmt.Errorf("%w: expected %d layers, got %d", ErrInvalidCZML, anomalyAELayerCount, len(m.Layers))
	}
	if int(m.Layers[5].OutChannels) != anomalyBottleneck || int(m.Layers[11].OutChannels) != 1 {
		return fmt.Errorf("%w: unexpected AnomalyAE bottleneck or output channel count", ErrInvalidCZML)
	}
	return nil
}

// InferAnomalyAE reconstructs a [1][32][32] gain-invariant Log-Mel patch with 0 allocs.
func (m *CZMLModel) InferAnomalyAE(
	ws *AnomalyAEWorkspace,
	patch *[dsp.MLNumMels * dsp.AnomalyFrames]float32,
	melFE *dsp.MelFrontend,
) AnomalyPrediction {
	// Encoder: [1,32,32] -> [16,16,16] -> [24,8,8] -> [16,4,4] -> 256 -> 32
	h, w := runLayer2D(ws.bufA[:], patch[:], ws.qBuf[:], dsp.MLNumMels, dsp.AnomalyFrames, &m.Layers[0])
	h, w = runLayer2D(ws.bufB[:], ws.bufA[:], ws.qBuf[:], h, w, &m.Layers[1])
	h, w = runLayer2D(ws.bufA[:], ws.bufB[:], ws.qBuf[:], h, w, &m.Layers[2])
	h, w = runLayer2D(ws.bufB[:], ws.bufA[:], ws.qBuf[:], h, w, &m.Layers[3])
	h, w = runLayer2D(ws.bufA[:], ws.bufB[:], ws.qBuf[:], h, w, &m.Layers[4])
	runLinear(ws.latent[:], ws.bufA[:16*h*w], ws.qBuf[:], &m.Layers[5])

	// Decoder: 32 -> 256 -> [16,4,4] -> up [16,8,8] -> [24,8,8] -> up [24,16,16] -> [16,16,16] -> up [16,32,32] -> [1,32,32]
	runLinear(ws.bufA[:], ws.latent[:], ws.qBuf[:], &m.Layers[6])
	h, w = upsampleNearest2x(ws.bufB[:], ws.bufA[:], 16, 4, 4)
	h, w = runLayer2D(ws.bufA[:], ws.bufB[:], ws.qBuf[:], h, w, &m.Layers[7])
	h, w = runLayer2D(ws.bufB[:], ws.bufA[:], ws.qBuf[:], h, w, &m.Layers[8])
	h, w = upsampleNearest2x(ws.bufA[:], ws.bufB[:], 24, h, w)
	h, w = runLayer2D(ws.bufB[:], ws.bufA[:], ws.qBuf[:], h, w, &m.Layers[9])
	h, w = runLayer2D(ws.bufA[:], ws.bufB[:], ws.qBuf[:], h, w, &m.Layers[10])
	h, w = upsampleNearest2x(ws.bufB[:], ws.bufA[:], 16, h, w)
	runLayer2D(ws.recon[:], ws.bufB[:], ws.qBuf[:], h, w, &m.Layers[11])

	return scoreReconstruction(ws.recon[:], patch[:], m.TempFine, m.TempCoarse, melFE)
}

func scoreReconstruction(recon, orig []float32, calMean, calStd float32, melFE *dsp.MelFrontend) AnomalyPrediction {
	var out AnomalyPrediction
	var totalSq float64
	var bestBandErr float32

	for b := range dsp.MLNumMels {
		var rowSq float64
		off := b * dsp.AnomalyFrames
		for t := range dsp.AnomalyFrames {
			rv := recon[off+t]
			if rv < 0 {
				rv = 0
			} else if rv > 1 {
				rv = 1
			}
			d := float64(rv - orig[off+t])
			rowSq += d * d
		}
		bErr := float32(rowSq / float64(dsp.AnomalyFrames))
		out.BandError[b] = bErr
		totalSq += rowSq
		if bErr > bestBandErr {
			bestBandErr = bErr
			out.PeakBand = b
		}
	}
	out.ReconMSE = float32(totalSq / float64(dsp.MLNumMels*dsp.AnomalyFrames))
	if calStd < 1e-5 {
		calStd = 0.01
	}
	out.NeuralZ = (out.ReconMSE - calMean) / calStd
	score := (out.NeuralZ + 1.0) * 18.0
	if score < 0 {
		score = 0
	} else if score > 100 {
		score = 100
	}
	out.NeuralScore = score
	if melFE != nil {
		out.PeakFreqHz = melFE.CenterFreqHz(out.PeakBand)
	}
	return out
}

// HybridAnomalyFusion tracks hysteresis-smoothed combined statistical + neural acoustic anomaly state.
type HybridAnomalyFusion struct {
	smoothed    float32
	verdict     AnomalyVerdict
	streakAnom  int
	streakClear int
}

// Reset zeroes hysteresis state.
func (f *HybridAnomalyFusion) Reset() {
	f.smoothed = 0
	f.verdict = VerdictNormal
	f.streakAnom = 0
	f.streakClear = 0
}

// Evaluate fuses BandBaseline, AnomalyAE, and SpectralFlux against alertThreshold (0..100).
func (f *HybridAnomalyFusion) Evaluate(
	base BandAnomaly,
	ae AnomalyPrediction,
	flux float32,
	alertThreshold float32,
	melFE *dsp.MelFrontend,
) FusedAnomaly {
	baseScore := clamp100((base.MaxZ - 1.2) * 18.0)
	fluxBoost := clamp100(flux * 80.0)
	var raw float32
	if base.Ready {
		raw = clamp100(0.50*baseScore + 0.40*ae.NeuralScore + 0.10*fluxBoost)
	} else {
		raw = clamp100(0.80*ae.NeuralScore + 0.20*fluxBoost)
	}
	f.smoothed = 0.60*f.smoothed + 0.40*raw
	f.updateVerdict(alertThreshold, base.Ready)

	var heat [dsp.MLNumMels]float32
	bestBand := ae.PeakBand
	var bestHeat float32
	for b := range dsp.MLNumMels {
		bh := clamp01(base.BandZ[b]/5.0)*0.55 + clamp01(ae.BandError[b]/0.04)*0.45
		heat[b] = bh
		if bh > bestHeat {
			bestHeat = bh
			bestBand = b
		}
	}
	var peakHz float32
	if melFE != nil {
		peakHz = melFE.CenterFreqHz(bestBand)
	}
	return FusedAnomaly{
		FusedScore:  f.smoothed,
		Verdict:     f.verdict,
		BaselineZ:   base.MaxZ,
		NeuralScore: ae.NeuralScore,
		PeakBand:    bestBand,
		PeakFreqHz:  peakHz,
		BandHeat:    heat,
	}
}

func (f *HybridAnomalyFusion) updateVerdict(thresh float32, baselineReady bool) {
	watchThresh := thresh * 0.68
	switch {
	case f.smoothed >= thresh:
		f.streakAnom++
		f.streakClear = 0
		if baselineReady && f.streakAnom >= 4 {
			f.verdict = VerdictAnomaly
		} else if f.verdict == VerdictNormal {
			f.verdict = VerdictWatch
		}
	case f.smoothed >= watchThresh:
		f.streakAnom = 0
		f.streakClear = 0
		if f.verdict == VerdictNormal {
			f.verdict = VerdictWatch
		}
	default:
		f.streakAnom = 0
		f.streakClear++
		if f.streakClear >= 3 {
			f.verdict = VerdictNormal
		}
	}
}

func clamp100(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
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
