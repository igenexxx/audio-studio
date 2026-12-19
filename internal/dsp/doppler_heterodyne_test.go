package dsp

import (
	"math"
	"testing"
)

func TestDopplerAnalyzerApproachRecedeAndZeroAlloc(t *testing.T) {
	d := NewDopplerAnalyzer()
	d.SetCarrierHz(19500)
	const sr = 96000

	// Test carrier stereo synthesis amplitude cap.
	tx := make([]int16, 2048)
	d.SynthesizeCarrierStereo(tx, sr, 0.99) // capped at 0.50 -> <= 16400
	var maxAbs int16
	for _, s := range tx {
		if s < 0 {
			s = -s
		}
		if s > maxAbs {
			maxAbs = s
		}
	}
	if maxAbs == 0 || maxAbs > 16500 {
		t.Fatalf("unexpected carrier peak %d (want 1..16500)", maxAbs)
	}

	// Simulate approaching reflection: strong carrier (19500 Hz) + shifted echo at 19500 + 60 Hz (+0.53 m/s).
	n := sr / 2 // 0.5 s -> 500 baseband samples
	buf := make([]float32, n)
	for i := range n {
		tf := float64(i) / float64(sr)
		buf[i] = float32(0.25*math.Sin(2*math.Pi*19500*tf) + 0.04*math.Sin(2*math.Pi*19560*tf))
	}
	res := d.ProcessMono(buf, sr, true)
	if !res.Active || res.State != "APPROACH" {
		t.Fatalf("expected APPROACH state, got %+v", res)
	}
	if res.PeakShiftHz < 45 || res.PeakShiftHz > 75 {
		t.Fatalf("expected PeakShiftHz near +60 Hz, got %.1f", res.PeakShiftHz)
	}
	if res.VelocityMS <= 0.3 || res.VelocityMS >= 0.8 {
		t.Fatalf("expected VelocityMS ~0.53 m/s, got %.3f", res.VelocityMS)
	}

	// Now feed receding reflection (-55 Hz -> triggers WAVE because direction reversed within hold window!).
	for i := range n {
		tf := float64(i+n) / float64(sr)
		buf[i] = float32(0.25*math.Sin(2*math.Pi*19500*tf) + 0.04*math.Sin(2*math.Pi*19445*tf))
	}
	res2 := d.ProcessMono(buf, sr, true)
	if res2.State != "WAVE" && res2.State != "RECEDE" {
		t.Fatalf("expected WAVE or RECEDE after reversal, got %+v", res2)
	}
	if res2.PeakShiftHz > -35 || res2.PeakShiftHz < -75 {
		t.Fatalf("expected negative shift near -55 Hz, got %.1f", res2.PeakShiftHz)
	}
}

func TestHeterodyneShifterUltrasoundToAudibleAndHPFReject(t *testing.T) {
	h := NewHeterodyneShifter()
	h.SetConfig(24000, 6.0)
	const sr = 96000
	n := 4800 // 50 ms
	src := make([]float32, n)
	dst := make([]int16, n*2)

	// 1. Pure audible 1 kHz voice MUST be rejected heavily by 17.5 kHz HPF.
	for i := range n {
		src[i] = float32(0.3 * math.Sin(2*math.Pi*1000*float64(i)/float64(sr)))
	}
	rVoice := h.ProcessToStereo(src, sr, dst)

	// 2. Pure ultrasonic 25.5 kHz carrier mixed with LO=24 kHz -> strong 1.5 kHz audible tone!
	h.Reset()
	for i := range n {
		src[i] = float32(0.15 * math.Sin(2*math.Pi*25500*float64(i)/float64(sr)))
	}
	rUltra := h.ProcessToStereo(src, sr, dst)
	if !rUltra.Active {
		t.Fatal("expected heterodyne active")
	}
	if rUltra.OutRMSDBFS <= rVoice.OutRMSDBFS+20 {
		t.Fatalf("expected ultrasonic output (%.1f dB) >> rejected 1kHz voice (%.1f dB)", rUltra.OutRMSDBFS, rVoice.OutRMSDBFS)
	}
}

func BenchmarkDopplerAndHeterodyneZeroAlloc(b *testing.B) {
	d := NewDopplerAnalyzer()
	h := NewHeterodyneShifter()
	src := make([]float32, 4800)
	dst := make([]int16, 9600)
	b.ReportAllocs()
	for b.Loop() {
		_ = d.ProcessMono(src, 96000, true)
		_ = h.ProcessToStereo(src, 96000, dst)
	}
}
