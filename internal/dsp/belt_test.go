package dsp

import (
	"math"
	"testing"
)

func genBeltPluck16k(freqHz float64, amp float32, secondHarmRatio float64, n int) []float32 {
	out := make([]float32, n)
	for i := range n {
		t := float64(i) / float64(MLSampleRate)
		env := math.Exp(-t * 2.2)
		v := math.Sin(2*math.Pi*freqHz*t) + secondHarmRatio*math.Sin(2*math.Pi*2*freqHz*t) + 0.20*math.Sin(2*math.Pi*3*freqHz*t)
		out[i] = amp * float32(env*v)
	}
	return out
}

func TestBeltAnalyzerPrecisionAndHarmonicRejection(t *testing.T) {
	cases := []struct {
		name       string
		freqHz     float64
		targetHz   float32
		harm2Ratio float64
		wantAdvice string
	}{
		{"K1C/Voron 110 Hz on target", 110.0, 110.0, 0.45, "OK"},
		{"Prusa 85 Hz slightly loose -> TIGHTEN", 78.5, 85.0, 0.40, "TIGHTEN"},
		{"Over-tightened 122 Hz vs 110 -> LOOSEN", 122.0, 110.0, 0.35, "LOOSEN"},
		// Strong 2nd harmonic (1.4x louder than fundamental!) MUST still lock onto 110 Hz, NOT 220 Hz!
		{"Strong 2nd harmonic rejection", 110.0, 110.0, 1.40, "OK"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ba := NewBeltAnalyzer()
			ba.SetTargetHz(tc.targetHz)
			pluck := genBeltPluck16k(tc.freqHz, 0.45, tc.harm2Ratio, MLSampleRate) // 1.0 s
			for off := 0; off+800 <= len(pluck); off += 800 {
				ba.Push16k(pluck[off : off+800])
				_ = ba.Evaluate()
			}
			// Feed brief silence so pluck commits into history median.
			silence := make([]float32, 800)
			var final BeltReading
			for range 12 {
				ba.Push16k(silence)
				final = ba.Evaluate()
			}
			if final.LockedHz <= 0 {
				t.Fatalf("expected locked belt frequency, got %+v", final)
			}
			if diff := math.Abs(float64(final.LockedHz) - tc.freqHz); diff > 1.2 {
				t.Fatalf("got LockedHz=%.2f Hz, want %.2f Hz (+/-1.2 Hz)", final.LockedHz, tc.freqHz)
			}
			if final.Advice != tc.wantAdvice {
				t.Fatalf("got Advice=%q (delta=%.2f), want %q", final.Advice, final.DeltaHz, tc.wantAdvice)
			}
			if final.PluckCount != 1 {
				t.Fatalf("got PluckCount=%d, want 1", final.PluckCount)
			}
		})
	}
}

func TestBeltAnalyzerSilenceAndReset(t *testing.T) {
	ba := NewBeltAnalyzer()
	quiet := make([]float32, 800)
	for range 15 {
		ba.Push16k(quiet)
	}
	r := ba.Evaluate()
	if r.LiveActive || r.LockedHz != 0 || r.Advice != "PLUCK" {
		t.Fatalf("silence must remain idle: %+v", r)
	}

	ba.Push16k(genBeltPluck16k(110.0, 0.4, 0.3, MLSampleRate))
	_ = ba.Evaluate()
	ba.ResetPlucks()
	if r2 := ba.Evaluate(); r2.PluckCount != 0 {
		t.Fatalf("ResetPlucks did not clear history: %+v", r2)
	}
}

func BenchmarkBeltAnalyzerZeroAlloc(b *testing.B) {
	ba := NewBeltAnalyzer()
	chunk := genBeltPluck16k(110.0, 0.4, 0.4, 800)
	for range 12 {
		ba.Push16k(chunk)
	}
	b.ReportAllocs()
	for b.Loop() {
		ba.Push16k(chunk)
		_ = ba.Evaluate()
	}
}
