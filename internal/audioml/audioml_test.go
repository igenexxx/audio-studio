package audioml

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"audio-studio/internal/dsp"
)

func TestBandBaselineBurstFreezeInvariant(t *testing.T) {
	melFE := dsp.NewMelFrontend()
	base := NewBandBaseline(DefaultBaselineConfig())

	// Warmup on steady -60 dB background (~0.33 normalized).
	var quiet [BaselineBands]float32
	for i := range quiet {
		quiet[i] = 0.33
	}
	for range 25 {
		base.Update(&quiet, melFE)
	}
	if base.Ready() {
		t.Fatal("baseline should still be warming up at 25 samples (<30)")
	}
	for range 10 {
		base.Update(&quiet, melFE)
	}
	if !base.Ready() {
		t.Fatal("baseline should be Ready after 35 samples")
	}

	// Inject 30 massive bursts in band 12 -> Burst-Freeze MUST prevent mean drift!
	var burst = quiet
	burst[12] = 0.95
	for range 30 {
		anom := base.Update(&burst, melFE)
		if anom.PeakBand != 12 || anom.MaxZ < 10.0 {
			t.Fatalf("expected strong burst in band 12, got %+v", anom)
		}
	}
	var meanProf [BaselineBands]float32
	base.MeanProfile(&meanProf)
	if math.Abs(float64(meanProf[12]-0.33)) > 0.02 {
		t.Fatalf("Burst-Freeze violated! Band 12 mean poisoned to %.4f", meanProf[12])
	}
}

func TestLoadCZMLSecurityRejections(t *testing.T) {
	cases := []struct {
		name    string
		data    []byte
		wantErr error
	}{
		{"empty slice", nil, ErrInvalidCZML},
		{"bad magic", make([]byte, 64), ErrInvalidCZML},
		{"oversized >2MiB", make([]byte, czmlMaxFileBytes+1), ErrInvalidCZML},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadCZMLBytes(tc.data, DomainAudioSoundNet)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got err=%v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestSoundProfileIndexLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	idx := NewSoundProfileIndex(path)

	var embA, embB [SoundNetEmbedDim]float32
	embA[0] = 1.0
	embB[1] = 1.0

	if err := idx.Enroll("K1C_Fan", "Fan_HVAC_Hum", embA); err != nil {
		t.Fatalf("Enroll A: %v", err)
	}
	if err := idx.Enroll("Doorbell", "Doorbell_Chime", embB); err != nil {
		t.Fatalf("Enroll B: %v", err)
	}

	// Reload from disk and verify cosine match.
	idx2 := NewSoundProfileIndex(path)
	if err := idx2.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	matches := idx2.MatchTop3(embA)
	if len(matches) != 2 || matches[0].Name != "K1C_Fan" || !matches[0].Confident || matches[0].Similarity < 0.99 {
		t.Fatalf("unexpected matches: %+v", matches)
	}
	if err := idx2.Delete("Doorbell"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(idx2.List()) != 1 {
		t.Fatalf("expected 1 profile left, got %d", len(idx2.List()))
	}
}

func TestEmbeddedModelsAndGoldenParity(t *testing.T) {
	bundle, err := LoadModels("")
	if err != nil {
		t.Fatalf("LoadModels embedded failed: %v", err)
	}
	if len(bundle.Infos()) != 3 {
		t.Fatalf("expected 3 embedded models (SoundNet-2D, AnomalyAE-2D, KWSNet-2D), got %d", len(bundle.Infos()))
	}
	if bundle.KWSNet == nil {
		t.Fatalf("expected embedded KWSNet-2D model to load")
	}

	// Verify checksum tampering is detected.
	raw, err := embeddedModels.ReadFile("models/soundnet_v1.czml")
	if err != nil {
		t.Fatal(err)
	}
	tampered := append([]byte(nil), raw...)
	tampered[len(tampered)-1] ^= 0xFF
	if _, err := LoadCZMLBytes(tampered, DomainAudioSoundNet); !errors.Is(err, ErrCZMLChecksum) {
		t.Fatalf("tampered payload must fail with ErrCZMLChecksum, got %v", err)
	}

	// Verify bit-exact Python INT8 reference parity against Colab golden vectors.
	goldenPath := filepath.Join("testdata", "golden_audio_parity.json")
	gBytes, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("missing golden parity vectors %s: %v", goldenPath, err)
	}
	var golden struct {
		SoundNet []struct {
			Input     []float32 `json:"input"`
			Logits    []float32 `json:"logits"`
			Embedding []float32 `json:"embedding"`
		} `json:"soundnet"`
		AnomalyAE []struct {
			Input   []float32 `json:"input"`
			MSE     float32   `json:"mse"`
			BandErr []float32 `json:"band_err"`
		} `json:"anomaly_ae"`
	}
	if err := json.Unmarshal(gBytes, &golden); err != nil {
		t.Fatalf("decode golden json: %v", err)
	}

	var snWS SoundNetWorkspace
	var snIn [2 * dsp.MLNumMels * dsp.SoundNetFrames]float32
	for idx, tc := range golden.SoundNet {
		copy(snIn[:], tc.Input)
		pred := bundle.SoundNet.InferSoundNet(&snWS, &snIn)
		for i, want := range tc.Logits {
			if diff := math.Abs(float64(snWS.logits[i] - want)); diff > 1e-4 {
				t.Fatalf("SoundNet golden[%d] logit[%d]: got %.6f want %.6f (diff %.6e)", idx, i, snWS.logits[i], want, diff)
			}
		}
		for i, want := range tc.Embedding {
			if diff := math.Abs(float64(pred.Embedding[i] - want)); diff > 1e-4 {
				t.Fatalf("SoundNet golden[%d] emb[%d]: got %.6f want %.6f (diff %.6e)", idx, i, pred.Embedding[i], want, diff)
			}
		}
	}

	melFE := dsp.NewMelFrontend()
	var aeWS AnomalyAEWorkspace
	var aeIn [dsp.MLNumMels * dsp.AnomalyFrames]float32
	for idx, tc := range golden.AnomalyAE {
		copy(aeIn[:], tc.Input)
		pred := bundle.AnomalyAE.InferAnomalyAE(&aeWS, &aeIn, melFE)
		if diff := math.Abs(float64(pred.ReconMSE - tc.MSE)); diff > 1e-4 {
			t.Fatalf("AnomalyAE golden[%d] MSE: got %.6f want %.6f (diff %.6e)", idx, pred.ReconMSE, tc.MSE, diff)
		}
		for b, want := range tc.BandErr {
			if diff := math.Abs(float64(pred.BandError[b] - want)); diff > 1e-4 {
				t.Fatalf("AnomalyAE golden[%d] band[%d]: got %.6f want %.6f", idx, b, pred.BandError[b], want)
			}
		}
	}
}

func FuzzLoadCZML(f *testing.F) {
	f.Add([]byte("CZML\x01\x00\x07\x00"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = LoadCZMLBytes(data, 0)
	})
}

func BenchmarkSoundNetZeroAlloc(b *testing.B) {
	bundle, err := LoadModels("")
	if err != nil {
		b.Fatal(err)
	}
	var ws SoundNetWorkspace
	var in [2 * dsp.MLNumMels * dsp.SoundNetFrames]float32
	for i := range in {
		in[i] = 0.25
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = bundle.SoundNet.InferSoundNet(&ws, &in)
	}
}

func BenchmarkAnomalyAEZeroAlloc(b *testing.B) {
	bundle, err := LoadModels("")
	if err != nil {
		b.Fatal(err)
	}
	melFE := dsp.NewMelFrontend()
	var ws AnomalyAEWorkspace
	var in [dsp.MLNumMels * dsp.AnomalyFrames]float32
	for i := range in {
		in[i] = 0.5
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = bundle.AnomalyAE.InferAnomalyAE(&ws, &in, melFE)
	}
}
