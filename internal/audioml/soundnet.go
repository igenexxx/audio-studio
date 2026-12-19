package audioml

import (
	"fmt"

	"audio-studio/internal/dsp"
)

const (
	// SoundNetClasses is the canonical 28-class Audio Studio sound taxonomy.
	SoundNetClasses = 28
	// SoundNetEmbedDim is the 32D SupCon metric embedding width for on-device Few-Shot Enroll.
	SoundNetEmbedDim = 32

	soundNetLayerCount = 12
	soundNetMaxBuf     = 24 * 16 * 24 // 9216 float32 (supports both v1 16..96 and v2 24..128)
	soundNetMaxPool    = 256          // 2 * max(lastConvChannels=128)
	soundNetMaxFC      = 128          // max(fc1 outChannels)
)

// CoarseCategory names the 5 high-level semantic sound buckets.
var CoarseCategories = [5]string{
	"Safety",
	"Machine_Tech",
	"Human_Media",
	"Environment",
	"Signal_Diag",
}

var fineToCoarse = [SoundNetClasses]int{
	0, 0, 0, 0, 0,
	1, 1, 1, 1, 1, 1, 1, 1,
	2, 2, 2, 2, 2,
	3, 3, 3, 3, 3, 3,
	4, 4, 4, 4,
}

// TopClass holds one ranked class probability from SoundNet-2D.
type TopClass struct {
	ClassID    int     `json:"class_id"`
	Label      string  `json:"label"`
	Coarse     string  `json:"coarse"`
	Confidence float32 `json:"confidence"`
}

// SoundPrediction is one zero-allocation SoundNet-2D inference result.
type SoundPrediction struct {
	ClassID    int                       `json:"class_id"`
	Label      string                    `json:"label"`
	Coarse     string                    `json:"coarse"`
	Confidence float32                   `json:"confidence"`
	IsAlert    bool                      `json:"is_alert"`
	Top3       [3]TopClass               `json:"top3"`
	Embedding  [SoundNetEmbedDim]float32 `json:"embedding"`
}

// SoundNetWorkspace holds reusable buffers for 0-alloc SoundNet-2D inference (v1 & v2).
type SoundNetWorkspace struct {
	bufA   [soundNetMaxBuf]float32
	bufB   [soundNetMaxBuf]float32
	qBuf   [soundNetMaxBuf]int8
	pooled [soundNetMaxPool]float32
	fc1    [soundNetMaxFC]float32
	logits [SoundNetClasses]float32
	probs  [SoundNetClasses]float32
	embRaw [SoundNetEmbedDim]float32
	emb    [SoundNetEmbedDim]float32
}

// ValidateSoundNet verifies that m conforms to the canonical 12-layer SoundNet-2D topology.
func ValidateSoundNet(m *CZMLModel) error {
	if m == nil || m.Domain != DomainAudioSoundNet {
		return fmt.Errorf("%w: expected DomainAudioSoundNet (%d)", ErrCZMLDomainMismatch, DomainAudioSoundNet)
	}
	if len(m.Layers) != soundNetLayerCount {
		return fmt.Errorf("%w: expected %d layers, got %d", ErrInvalidCZML, soundNetLayerCount, len(m.Layers))
	}
	if int(m.Layers[0].OutChannels)*16*24 > soundNetMaxBuf {
		return fmt.Errorf("%w: stem channels %d exceed workspace", ErrInvalidCZML, m.Layers[0].OutChannels)
	}
	if int(m.Layers[8].OutChannels)*2 > soundNetMaxPool || int(m.Layers[9].OutChannels) > soundNetMaxFC {
		return fmt.Errorf("%w: pooled/fc dimensions exceed workspace", ErrInvalidCZML)
	}
	if int(m.Layers[10].OutChannels) != SoundNetClasses || len(m.Labels) != SoundNetClasses {
		return fmt.Errorf("%w: expected %d sound classes", ErrInvalidCZML, SoundNetClasses)
	}
	if int(m.Layers[11].OutChannels) != SoundNetEmbedDim {
		return fmt.Errorf("%w: expected %dD embedding head", ErrInvalidCZML, SoundNetEmbedDim)
	}
	return nil
}

// InferSoundNet classifies a [2][32][48] Log-Mel + Delta tensor with 0 heap allocations.
func (m *CZMLModel) InferSoundNet(ws *SoundNetWorkspace, input *[2 * dsp.MLNumMels * dsp.SoundNetFrames]float32) SoundPrediction {
	h, w := runLayer2D(ws.bufA[:], input[:], ws.qBuf[:], dsp.MLNumMels, dsp.SoundNetFrames, &m.Layers[0])
	h, w = runLayer2D(ws.bufB[:], ws.bufA[:], ws.qBuf[:], h, w, &m.Layers[1])
	h, w = runLayer2D(ws.bufA[:], ws.bufB[:], ws.qBuf[:], h, w, &m.Layers[2])
	h, w = runLayer2D(ws.bufB[:], ws.bufA[:], ws.qBuf[:], h, w, &m.Layers[3])
	h, w = runLayer2D(ws.bufA[:], ws.bufB[:], ws.qBuf[:], h, w, &m.Layers[4])
	h, w = runLayer2D(ws.bufB[:], ws.bufA[:], ws.qBuf[:], h, w, &m.Layers[5])
	h, w = runLayer2D(ws.bufA[:], ws.bufB[:], ws.qBuf[:], h, w, &m.Layers[6])
	h, w = runLayer2D(ws.bufB[:], ws.bufA[:], ws.qBuf[:], h, w, &m.Layers[7])
	h, w = runLayer2D(ws.bufA[:], ws.bufB[:], ws.qBuf[:], h, w, &m.Layers[8])

	lastC := int(m.Layers[8].OutChannels)
	fcDim := int(m.Layers[9].OutChannels)
	globalAvgMaxPool(ws.pooled[:lastC*2], ws.bufA[:lastC*h*w], lastC, h*w)
	runLinear(ws.fc1[:fcDim], ws.pooled[:lastC*2], ws.qBuf[:], &m.Layers[9])
	runLinear(ws.logits[:], ws.fc1[:fcDim], ws.qBuf[:], &m.Layers[10])
	runLinear(ws.embRaw[:], ws.fc1[:fcDim], ws.qBuf[:], &m.Layers[11])
	l2Normalize(ws.emb[:], ws.embRaw[:], SoundNetEmbedDim)

	bestIdx, bestProb := softmaxTemperature(ws.probs[:], ws.logits[:], SoundNetClasses, m.TempFine)
	coarseIdx := fineToCoarse[bestIdx]
	pred := SoundPrediction{
		ClassID:    bestIdx,
		Label:      m.Labels[bestIdx],
		Coarse:     CoarseCategories[coarseIdx],
		Confidence: bestProb,
		IsAlert:    coarseIdx == 0 && bestProb >= 0.55,
		Top3:       extractTop3(ws.probs[:], m.Labels),
		Embedding:  ws.emb,
	}
	return pred
}

func extractTop3(probs []float32, labels []string) [3]TopClass {
	var top [3]TopClass
	topIdx := [3]int{-1, -1, -1}
	for i, p := range probs {
		for slot := range 3 {
			if topIdx[slot] == -1 || p > top[slot].Confidence {
				for shift := 2; shift > slot; shift-- {
					top[shift] = top[shift-1]
					topIdx[shift] = topIdx[shift-1]
				}
				topIdx[slot] = i
				top[slot] = TopClass{
					ClassID:    i,
					Label:      labels[i],
					Coarse:     CoarseCategories[fineToCoarse[i]],
					Confidence: p,
				}
				break
			}
		}
	}
	return top
}
