package audioml

import "math"

const (
	// EmbeddingRingCap holds up to 16 recent 32D embeddings (~3.2 s at ~5 Hz ML tick).
	EmbeddingRingCap = 16
	// MinSequenceFrames is the minimum number of 32D embeddings for a temporal pattern.
	MinSequenceFrames = 4
	// MaxSequenceFrames is the maximum stored embeddings per sequence profile.
	MaxSequenceFrames = 12
	// dtwBandRadius restricts Sakoe-Chiba warping path deviation to +/-2 frames.
	dtwBandRadius = 2
)

// EmbeddingRing is a fixed zero-allocation circular buffer of recent L2-normalized 32D embeddings.
type EmbeddingRing struct {
	buf    [EmbeddingRingCap][SoundNetEmbedDim]float32
	head   int
	filled int
}

// Reset clears the ring buffer.
func (r *EmbeddingRing) Reset() {
	clear(r.buf[:])
	r.head = 0
	r.filled = 0
}

// Len returns the number of valid embeddings currently buffered.
func (r *EmbeddingRing) Len() int { return r.filled }

// Push appends one L2-normalized 32D embedding (0 allocs).
func (r *EmbeddingRing) Push(emb [SoundNetEmbedDim]float32) {
	r.buf[r.head] = normalizeVec32(emb)
	r.head = (r.head + 1) % EmbeddingRingCap
	if r.filled < EmbeddingRingCap {
		r.filled++
	}
}

// At returns the chronological i-th embedding (0 = oldest, Len()-1 = newest).
func (r *EmbeddingRing) At(i int) [SoundNetEmbedDim]float32 {
	if i < 0 || i >= r.filled {
		return [SoundNetEmbedDim]float32{}
	}
	start := (r.head - r.filled + EmbeddingRingCap) % EmbeddingRingCap
	return r.buf[(start+i)%EmbeddingRingCap]
}

// SubsequenceDTWSim computes end-aligned subsequence DTW cosine similarity in [0, 1]
// between the live EmbeddingRing tail and a stored multi-frame pattern with 0 heap allocations.
func SubsequenceDTWSim(ring *EmbeddingRing, pattern [][SoundNetEmbedDim]float32) float32 {
	m := len(pattern)
	if ring == nil || m < MinSequenceFrames || m > MaxSequenceFrames || ring.filled < m {
		return 0
	}
	// Evaluate tail window of length L = min(ring.filled, m + dtwBandRadius) ending at newest frame.
	n := min(ring.filled, m+dtwBandRadius)
	baseIdx := ring.filled - n

	const inf = float32(1e9)
	var dp [EmbeddingRingCap + 1][MaxSequenceFrames + 1]float32
	for i := range n + 1 {
		for j := range m + 1 {
			dp[i][j] = inf
		}
	}
	// Allow subsequence to start at any offset within the first (n - m + 1) tail frames.
	maxStart := n - m
	for i := range maxStart + 1 {
		dp[i][0] = 0
	}

	for i := 1; i <= n; i++ {
		liveVec := ring.At(baseIdx + i - 1)
		for j := 1; j <= m; j++ {
			cost := float32(1.0) - CosineSim32(liveVec, pattern[j-1])
			if cost < 0 {
				cost = 0
			}
			bestPrev := dp[i-1][j-1]
			if dp[i-1][j] < bestPrev {
				bestPrev = dp[i-1][j]
			}
			if dp[i][j-1] < bestPrev {
				bestPrev = dp[i][j-1]
			}
			if bestPrev < inf*0.5 {
				dp[i][j] = cost + bestPrev
			}
		}
	}

	// End-aligned at the newest frame (i = n, j = m) so trigger fires immediately on pattern end.
	finalDist := dp[n][m]
	if finalDist >= inf*0.5 {
		return 0
	}
	normDist := finalDist / float32(m)
	sim := float32(1.0) - normDist
	if sim < 0 {
		return 0
	}
	if sim > 1 {
		return 1
	}
	return sim
}

// SequenceBackgroundSim computes the mean worst-case cosine similarity of a pattern against room background.
func SequenceBackgroundSim(pattern, bg [][SoundNetEmbedDim]float32) float32 {
	if len(pattern) == 0 || len(bg) == 0 {
		return 0
	}
	var sum float32
	for _, p := range pattern {
		var worst float32
		for _, b := range bg {
			if s := CosineSim32(p, b); s > worst {
				worst = s
			}
		}
		sum += worst
	}
	return sum / float32(len(pattern))
}

// TrimSilenceSequence trims leading/trailing near-silence frames and caps length to MaxSequenceFrames.
func TrimSilenceSequence(frames [][SoundNetEmbedDim]float32, rmsDB []float32, floorDB float32) [][SoundNetEmbedDim]float32 {
	n := len(frames)
	if n == 0 {
		return nil
	}
	first, last := 0, n-1
	if len(rmsDB) == n {
		found := false
		for i := range n {
			if rmsDB[i] >= floorDB {
				if !found {
					first = i
					found = true
				}
				last = i
			}
		}
		if !found {
			// Keep middle frames if everything was quiet.
			first = 0
			last = n - 1
		}
	}
	sub := frames[first : last+1]
	// Ensure at least MinSequenceFrames if original capture had enough frames.
	if len(sub) < MinSequenceFrames && n >= MinSequenceFrames {
		center := (first + last) / 2
		start := max(0, min(n-MinSequenceFrames, center-MinSequenceFrames/2))
		sub = frames[start : start+MinSequenceFrames]
	}
	if len(sub) > MaxSequenceFrames {
		// Downsample uniformly to MaxSequenceFrames.
		out := make([][SoundNetEmbedDim]float32, MaxSequenceFrames)
		for i := range MaxSequenceFrames {
			idx := int(math.Round(float64(i) * float64(len(sub)-1) / float64(MaxSequenceFrames-1)))
			out[i] = normalizeVec32(sub[idx])
		}
		return out
	}
	out := make([][SoundNetEmbedDim]float32, len(sub))
	for i := range sub {
		out[i] = normalizeVec32(sub[i])
	}
	return out
}
