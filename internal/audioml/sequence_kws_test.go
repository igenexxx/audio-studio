package audioml

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"audio-studio/internal/dsp"
)

func makeUnitBasis(dim int) [SoundNetEmbedDim]float32 {
	var v [SoundNetEmbedDim]float32
	v[dim%SoundNetEmbedDim] = 1.0
	return v
}

func TestSubsequenceDTWAndBackgroundContrastAndAutoThreshold(t *testing.T) {
	dir := t.TempDir()
	idx := NewSoundProfileIndex(filepath.Join(dir, "profiles.json"))

	// Calibrate room background around basis dims 10, 11.
	bg := [][SoundNetEmbedDim]float32{makeUnitBasis(10), makeUnitBasis(11)}
	if err := idx.SetBackground(bg, bg); err != nil {
		t.Fatalf("SetBackground: %v", err)
	}
	if !idx.HasBackground() {
		t.Fatal("expected HasBackground=true")
	}

	// Enroll a single profile around dim 0 with 2 samples and check Auto-Threshold.
	v0 := makeUnitBasis(0)
	v0b := makeUnitBasis(0)
	v0b[1] = 0.25
	if err := idx.Enroll("Doorbell", "Doorbell_Chime", v0); err != nil {
		t.Fatal(err)
	}
	if err := idx.Enroll("Doorbell", "Doorbell_Chime", v0b); err != nil {
		t.Fatal(err)
	}
	th, minPos, maxBg, err := idx.AutoCalibrateThreshold("Doorbell")
	if err != nil {
		t.Fatalf("AutoCalibrateThreshold: %v", err)
	}
	if th < 0.62 || th > 0.94 || minPos <= maxBg {
		t.Fatalf("unexpected auto threshold: th=%.2f minPos=%.2f maxBg=%.2f", th, minPos, maxBg)
	}

	// Background Contrast MUST reject an input that matches background equally closely.
	noisy := normalizeVec32([SoundNetEmbedDim]float32{0: 0.72, 10: 0.70})
	mNoisy := idx.MatchLive(noisy, nil, KWSPrediction{})
	if len(mNoisy) == 0 || mNoisy[0].Confident {
		t.Fatalf("expected noisy background-like vector rejected by margin, got %+v", mNoisy)
	}

	// Clean target vector MUST pass both threshold and background contrast margin.
	mClean := idx.MatchLive(v0, nil, KWSPrediction{})
	if len(mClean) == 0 || !mClean[0].Confident || mClean[0].Margin < DefaultContrastMargin {
		t.Fatalf("expected clean match confident, got %+v", mClean)
	}

	// Sequence DTW pattern: dims 1 -> 2 -> 3 -> 4 -> 5.
	pat := [][SoundNetEmbedDim]float32{
		makeUnitBasis(1), makeUnitBasis(2), makeUnitBasis(3), makeUnitBasis(4), makeUnitBasis(5),
	}
	if err := idx.EnrollSequence("DoubleClap", "Clapping_Snap", pat); err != nil {
		t.Fatalf("EnrollSequence: %v", err)
	}
	var ring EmbeddingRing
	// Push unrelated noise followed by slightly time-stretched pattern (dim 3 repeated once).
	ring.Push(makeUnitBasis(10))
	ring.Push(makeUnitBasis(1))
	ring.Push(makeUnitBasis(2))
	ring.Push(makeUnitBasis(3))
	ring.Push(makeUnitBasis(3))
	ring.Push(makeUnitBasis(4))
	ring.Push(makeUnitBasis(5))

	sim := SubsequenceDTWSim(&ring, pat)
	if sim < 0.95 {
		t.Fatalf("expected warped sequence DTW sim >= 0.95, got %.3f", sim)
	}

	// Keyword profile (built-in "stop" + custom voice word).
	if err := idx.EnrollKeyword("StopCmd", "stop", [KWSEmbedDim]float32{}); err != nil {
		t.Fatalf("EnrollKeyword builtin: %v", err)
	}
	voiceVec := makeUnitBasis(7)
	if err := idx.EnrollKeyword("MyWakeWord", "", voiceVec); err != nil {
		t.Fatalf("EnrollKeyword custom: %v", err)
	}
	if !idx.HasKeywordProfiles() {
		t.Fatal("expected HasKeywordProfiles=true")
	}

	mKWS := idx.MatchLive(makeUnitBasis(10), &ring, KWSPrediction{
		Word: "stop", Confidence: 0.93, IsCommand: true, Embedding: voiceVec,
	})
	foundStop := false
	for _, m := range mKWS {
		if m.Name == "StopCmd" && m.Confident && m.Kind == KindKeyword {
			foundStop = true
		}
	}
	if !foundStop {
		t.Fatalf("expected StopCmd confident match in %+v", mKWS)
	}

	// Reload persisted v2 JSON store from disk and verify background + sequence + keyword survive.
	idx2 := NewSoundProfileIndex(filepath.Join(dir, "profiles.json"))
	if err := idx2.Load(); err != nil {
		t.Fatalf("Reload v2 store: %v", err)
	}
	if !idx2.HasBackground() || len(idx2.List()) != 4 {
		t.Fatalf("reloaded store mismatch: bg=%v len=%d", idx2.HasBackground(), len(idx2.List()))
	}
}

func BenchmarkSubsequenceDTWZeroAlloc(b *testing.B) {
	pat := [][SoundNetEmbedDim]float32{
		makeUnitBasis(1), makeUnitBasis(2), makeUnitBasis(3), makeUnitBasis(4), makeUnitBasis(5), makeUnitBasis(6),
	}
	var ring EmbeddingRing
	for i := range 10 {
		ring.Push(makeUnitBasis(i))
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = SubsequenceDTWSim(&ring, pat)
	}
}

func TestEmbeddedKWSNetGoldenParity(t *testing.T) {
	bundle, err := LoadModels("")
	if err != nil {
		t.Fatalf("LoadModels: %v", err)
	}
	if bundle.KWSNet == nil {
		t.Skip("kws_v1.czml not embedded yet")
	}
	raw, err := os.ReadFile("testdata/golden_kws_parity.json")
	if err != nil {
		t.Fatalf("read golden_kws_parity.json: %v", err)
	}
	var golden struct {
		SHA256  string  `json:"kws_sha256"`
		Temp    float32 `json:"temp_fine"`
		Samples []struct {
			LabelIdx  int       `json:"label_idx"`
			Label     string    `json:"label"`
			Input     []float32 `json:"input"`
			Logits    []float32 `json:"logits"`
			Embedding []float32 `json:"embedding"`
		} `json:"samples"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatalf("decode golden_kws_parity.json: %v", err)
	}
	if bundle.KWSNet.SHA256Hex != golden.SHA256 {
		t.Fatalf("KWSNet SHA mismatch: got %s want %s", bundle.KWSNet.SHA256Hex, golden.SHA256)
	}
	var ws KWSWorkspace
	for i, s := range golden.Samples {
		var in [2 * dsp.MLNumMels * dsp.SoundNetFrames]float32
		copy(in[:], s.Input)
		pred := bundle.KWSNet.InferKWSNet(&ws, &in)
		for k := range KWSClasses {
			if diff := math.Abs(float64(ws.logits[k] - s.Logits[k])); diff > 1e-4 {
				t.Fatalf("sample %d logit[%d] diff=%.6f (go=%.6f py=%.6f)", i, k, diff, ws.logits[k], s.Logits[k])
			}
		}
		for d := range KWSEmbedDim {
			if diff := math.Abs(float64(pred.Embedding[d] - s.Embedding[d])); diff > 1e-4 {
				t.Fatalf("sample %d emb[%d] diff=%.6f (go=%.6f py=%.6f)", i, d, diff, pred.Embedding[d], s.Embedding[d])
			}
		}
	}
}

func BenchmarkKWSNetZeroAlloc(b *testing.B) {
	bundle, err := LoadModels("")
	if err != nil || bundle.KWSNet == nil {
		b.Skip("kws_v1.czml not embedded yet")
	}
	var ws KWSWorkspace
	var in [2 * dsp.MLNumMels * dsp.SoundNetFrames]float32
	b.ReportAllocs()
	for b.Loop() {
		_ = bundle.KWSNet.InferKWSNet(&ws, &in)
	}
}
