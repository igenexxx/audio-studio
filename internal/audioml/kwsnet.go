package audioml

import (
	"fmt"

	"audio-studio/internal/dsp"
)

const (
	// KWSClasses is the canonical 16-class Speech Commands v2 taxonomy (indices 2..15 are commands).
	KWSClasses = 16
	// KWSEmbedDim is the 32D SupCon voice-keyword embedding width.
	KWSEmbedDim = 32

	kwsLayerCount = 12
	kwsMaxBuf     = 24 * 16 * 24 // 9216 float32
	kwsMaxPool    = 256
	kwsMaxFC      = 128
)

// KWSBuiltinWords lists the 14 built-in Speech Commands v2 command words (SSOT).
var KWSBuiltinWords = []string{
	"yes", "no", "up", "down", "left", "right",
	"on", "off", "stop", "go", "forward", "backward", "follow", "marvin",
}

// KWSTopWord holds one ranked Speech Command prediction.
type KWSTopWord struct {
	ClassID    int     `json:"class_id"`
	Word       string  `json:"word"`
	Confidence float32 `json:"confidence"`
}

// KWSPrediction is one zero-allocation KWSNet-2D inference result.
type KWSPrediction struct {
	ClassID    int                  `json:"class_id"`
	Word       string               `json:"word"`
	Confidence float32              `json:"confidence"`
	IsCommand  bool                 `json:"is_command"`
	Top3       [3]KWSTopWord        `json:"top3"`
	Embedding  [KWSEmbedDim]float32 `json:"embedding"`
}

// KWSWorkspace holds reusable stack/heap buffers for 0-alloc KWSNet-2D inference.
type KWSWorkspace struct {
	bufA   [kwsMaxBuf]float32
	bufB   [kwsMaxBuf]float32
	qBuf   [kwsMaxBuf]int8
	pooled [kwsMaxPool]float32
	fc1    [kwsMaxFC]float32
	logits [KWSClasses]float32
	probs  [KWSClasses]float32
	embRaw [KWSEmbedDim]float32
	emb    [KWSEmbedDim]float32
}

// ValidateKWSNet verifies that m conforms to the 12-layer KWSNet-2D .czml Domain 9 layout.
func ValidateKWSNet(m *CZMLModel) error {
	if m == nil || m.Domain != DomainAudioKWS {
		return fmt.Errorf("%w: expected DomainAudioKWS (%d)", ErrCZMLDomainMismatch, DomainAudioKWS)
	}
	if len(m.Layers) != kwsLayerCount {
		return fmt.Errorf("%w: expected %d layers, got %d", ErrInvalidCZML, kwsLayerCount, len(m.Layers))
	}
	if int(m.Layers[0].OutChannels)*16*24 > kwsMaxBuf {
		return fmt.Errorf("%w: stem channels %d exceed KWS workspace", ErrInvalidCZML, m.Layers[0].OutChannels)
	}
	if int(m.Layers[8].OutChannels)*2 > kwsMaxPool || int(m.Layers[9].OutChannels) > kwsMaxFC {
		return fmt.Errorf("%w: KWS pooled/fc dimensions exceed workspace", ErrInvalidCZML)
	}
	if int(m.Layers[10].OutChannels) != KWSClasses || len(m.Labels) != KWSClasses {
		return fmt.Errorf("%w: expected %d KWS classes", ErrInvalidCZML, KWSClasses)
	}
	if int(m.Layers[11].OutChannels) != KWSEmbedDim {
		return fmt.Errorf("%w: expected %dD KWS embedding head", ErrInvalidCZML, KWSEmbedDim)
	}
	return nil
}

// InferKWSNet classifies a [2][32][48] Log-Mel + Delta tensor into 16 Speech Commands + 32D voice embedding (0 allocs).
func (m *CZMLModel) InferKWSNet(ws *KWSWorkspace, input *[2 * dsp.MLNumMels * dsp.SoundNetFrames]float32) KWSPrediction {
	if m == nil {
		return KWSPrediction{}
	}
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
	l2Normalize(ws.emb[:], ws.embRaw[:], KWSEmbedDim)

	bestIdx, bestProb := softmaxTemperature(ws.probs[:], ws.logits[:], KWSClasses, m.TempFine)
	return KWSPrediction{
		ClassID:    bestIdx,
		Word:       m.Labels[bestIdx],
		Confidence: bestProb,
		IsCommand:  bestIdx >= 2 && bestProb >= 0.65,
		Top3:       extractKWSTop3(ws.probs[:], m.Labels),
		Embedding:  ws.emb,
	}
}

func extractKWSTop3(probs []float32, labels []string) [3]KWSTopWord {
	var top [3]KWSTopWord
	topIdx := [3]int{-1, -1, -1}
	for i, p := range probs {
		for slot := range 3 {
			if topIdx[slot] == -1 || p > top[slot].Confidence {
				for shift := 2; shift > slot; shift-- {
					top[shift] = top[shift-1]
					topIdx[shift] = topIdx[shift-1]
				}
				topIdx[slot] = i
				top[slot] = KWSTopWord{
					ClassID:    i,
					Word:       labels[i],
					Confidence: p,
				}
				break
			}
		}
	}
	return top
}
