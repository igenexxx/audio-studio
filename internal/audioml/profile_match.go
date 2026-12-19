package audioml

import (
	"cmp"
	"math"
	"slices"
	"strings"
)

// MatchTop3 scores single-frame 32D SoundNet profiles (legacy convenience wrapper around MatchLive).
func (idx *SoundProfileIndex) MatchTop3(emb [SoundNetEmbedDim]float32) []ProfileMatch {
	return idx.MatchLive(emb, nil, KWSPrediction{})
}

// MatchLive scores all Single 32D, Sequence DTW, and KWS Keyword profiles with Background Contrast rejection.
func (idx *SoundProfileIndex) MatchLive(
	envEmb [SoundNetEmbedDim]float32,
	envRing *EmbeddingRing,
	kws KWSPrediction,
) []ProfileMatch {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if len(idx.profiles) == 0 {
		return nil
	}
	qEnv := normalizeVec32(envEmb)
	qKWS := normalizeVec32(kws.Embedding)
	envBgSim := maxCosineToSet(qEnv, idx.background)
	kwsBgSim := maxCosineToSet(qKWS, idx.kwsBackground)
	hasEnvBg := len(idx.background) > 0
	hasKWSBg := len(idx.kwsBackground) > 0

	matches := make([]ProfileMatch, 0, len(idx.profiles))
	for _, p := range idx.profiles {
		matches = append(matches, idx.scoreProfileLocked(p, qEnv, envRing, kws, qKWS, envBgSim, kwsBgSim, hasEnvBg, hasKWSBg))
	}
	slices.SortFunc(matches, func(a, b ProfileMatch) int {
		if a.Confident != b.Confident {
			if a.Confident {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.Similarity, a.Similarity)
	})
	if len(matches) > 3 {
		matches = matches[:3]
	}
	return matches
}

func (idx *SoundProfileIndex) scoreProfileLocked(
	p SoundProfile,
	qEnv [SoundNetEmbedDim]float32,
	envRing *EmbeddingRing,
	kws KWSPrediction,
	qKWS [KWSEmbedDim]float32,
	envBgSim, kwsBgSim float32,
	hasEnvBg, hasKWSBg bool,
) ProfileMatch {
	kind := p.EffectiveKind()
	thresh := p.Trigger.EffectiveMinSimilarity()
	var sim, bgSim float32
	var useContrast bool

	switch kind {
	case KindSequence:
		sim = SubsequenceDTWSim(envRing, p.Sequence)
		if hasEnvBg {
			bgSim = SequenceBackgroundSim(p.Sequence, idx.background)
			useContrast = true
		}
	case KindKeyword:
		if p.BuiltinWord != "" {
			if strings.EqualFold(kws.Word, p.BuiltinWord) {
				sim = kws.Confidence
			}
		} else if kws.Word != "_silence_" && qKWS != ([KWSEmbedDim]float32{}) {
			sim = CosineSim32(qKWS, p.Embedding)
			if hasKWSBg {
				bgSim = kwsBgSim
				useContrast = true
			}
		}
	default:
		sim = CosineSim32(qEnv, p.Embedding)
		if hasEnvBg {
			bgSim = envBgSim
			useContrast = true
		}
	}

	margin := sim - bgSim
	confident := sim >= thresh
	if confident && useContrast && margin < DefaultContrastMargin {
		confident = false
	}
	return ProfileMatch{
		Name:          p.Name,
		Kind:          kind,
		BaseClass:     p.BaseClass,
		Similarity:    sim,
		BackgroundSim: bgSim,
		Margin:        margin,
		MinSimilarity: thresh,
		Confident:     confident,
		TriggerActive: p.Trigger.Active(),
	}
}

// CosineSim32 returns the dot product of two L2-normalized 32D embeddings in [-1, 1].
func CosineSim32(a, b [SoundNetEmbedDim]float32) float32 {
	var dot float32
	for i := range SoundNetEmbedDim {
		dot += a[i] * b[i]
	}
	return max(float32(-1), min(float32(1), dot))
}

func maxCosineToSet(q [SoundNetEmbedDim]float32, set [][SoundNetEmbedDim]float32) float32 {
	var best float32
	for _, b := range set {
		if s := CosineSim32(q, b); s > best {
			best = s
		}
	}
	return best
}

func capNormalizedVecs(in [][SoundNetEmbedDim]float32, capN int) [][SoundNetEmbedDim]float32 {
	if len(in) == 0 {
		return nil
	}
	if len(in) > capN {
		in = in[len(in)-capN:]
	}
	out := make([][SoundNetEmbedDim]float32, 0, len(in))
	for _, v := range in {
		nv := normalizeVec32(v)
		if nv != ([SoundNetEmbedDim]float32{}) {
			out = append(out, nv)
		}
	}
	return out
}

func normalizeVec32(v [SoundNetEmbedDim]float32) [SoundNetEmbedDim]float32 {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	norm := math.Sqrt(sum)
	if norm <= 1e-8 {
		return [SoundNetEmbedDim]float32{}
	}
	var out [SoundNetEmbedDim]float32
	inv := float32(1.0 / norm)
	for i, x := range v {
		out[i] = x * inv
	}
	return out
}

func sanitizeProfileName(name string) string {
	s := strings.TrimSpace(name)
	if len(s) > 28 {
		s = s[:28]
	}
	return s
}
