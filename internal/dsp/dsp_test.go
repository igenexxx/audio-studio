package dsp

import (
	"math"
	"testing"
)

func genSine(sr int, freq float64, amp float32, n int) []float32 {
	out := make([]float32, n)
	for i := range n {
		out[i] = amp * float32(math.Sin(2.0*math.Pi*freq*float64(i)/float64(sr)))
	}
	return out
}

func TestFFTPureSineAccuracy(t *testing.T) {
	const sr = 48000
	plan := NewFFTPlan(1024, WindowHann)
	sig := genSine(sr, 3000.0, 0.8, 1024)
	pow := make([]float32, plan.Bins())
	plan.PowerSpectrum(sig, pow)

	feats := ComputeSpectralFeatures(pow, nil, sr)
	if math.Abs(float64(feats.PeakFreqHz-3000.0)) > 25.0 {
		t.Fatalf("got PeakFreqHz=%.2f, want ~3000 Hz", feats.PeakFreqHz)
	}
	if feats.Flatness > 0.10 {
		t.Fatalf("pure sine should have low spectral flatness, got %.3f", feats.Flatness)
	}
	if feats.THDPct > 5.0 {
		t.Fatalf("pure sine should have low THD, got %.2f%%", feats.THDPct)
	}
}

func TestDCBlockerRemovesBias(t *testing.T) {
	dc := NewDCBlocker()
	buf := make([]float32, 4096)
	for i := range buf {
		buf[i] = 0.65
	}
	dc.ProcessInPlace(buf)
	if math.Abs(float64(buf[len(buf)-1])) > 1e-3 {
		t.Fatalf("DC offset not removed: tail=%.5f", buf[len(buf)-1])
	}
}

func TestYINPitchTunerTable(t *testing.T) {
	yin := NewYINDetector()
	cases := []struct {
		name     string
		freq     float64
		wantNote string
		wantOct  int
	}{
		{"A4 440Hz", 440.0, "A", 4},
		{"C4 261.63Hz", 261.6256, "C", 4},
		{"E2 Guitar 82.41Hz", 82.4069, "E", 2},
		{"C6 1046.5Hz", 1046.502, "C", 6},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sig := genSine(16000, tc.freq, 0.5, 1024)
			res := yin.Detect(sig, 16000)
			if !res.Voiced {
				t.Fatalf("expected voiced pitch for %s", tc.name)
			}
			if res.NoteName != tc.wantNote || res.Octave != tc.wantOct {
				t.Fatalf("got %s%d (%.2f Hz), want %s%d", res.NoteName, res.Octave, res.FreqHz, tc.wantNote, tc.wantOct)
			}
			if math.Abs(float64(res.CentsOff)) > 10 {
				t.Fatalf("cents error too high: %d", res.CentsOff)
			}
		})
	}

	// Silence must return Voiced=false.
	if res := yin.Detect(make([]float32, 1024), 16000); res.Voiced {
		t.Fatalf("silence must not detect pitch: %+v", res)
	}
}

func TestDTMFAll16KeysAndRejection(t *testing.T) {
	const sr = 16000
	for r, rf := range dtmfRowFreqs {
		for c, cf := range dtmfColFreqs {
			want := dtmfKeys[r][c]
			buf := make([]float32, 1024)
			for i := range buf {
				tt := float64(i) / float64(sr)
				buf[i] = float32(0.35*math.Sin(2*math.Pi*rf*tt) + 0.35*math.Sin(2*math.Pi*cf*tt))
			}
			got, snr, ok := DetectDTMF(buf, sr)
			if !ok || got != want {
				t.Fatalf("DTMF (%d,%d): got (%q, snr=%.1f, ok=%v), want %q", r, c, got, snr, ok, want)
			}
		}
	}

	// Single pure tone MUST NOT false-trigger DTMF.
	if _, _, ok := DetectDTMF(genSine(sr, 697.0, 0.5, 1024), sr); ok {
		t.Fatal("single row tone falsely detected as DTMF")
	}
	// Empty / short slices must never panic or match.
	if _, _, ok := DetectDTMF(nil, sr); ok {
		t.Fatal("nil slice falsely matched DTMF")
	}
}

func TestUltrasonicAndMainsHumInspection(t *testing.T) {
	const sr = 96000
	plan := NewFFTPlan(2048, WindowBlackmanHarris)
	// 100 ms @ 96 kHz = 9600 samples (5 full cycles of 50 Hz + ultrasonic 21.5 kHz carrier).
	sig := make([]float32, 9600)
	for i := range sig {
		tt := float64(i) / float64(sr)
		sig[i] = float32(0.35*math.Sin(2*math.Pi*21500.0*tt) + 0.22*math.Sin(2*math.Pi*50.0*tt) + 0.08*math.Sin(2*math.Pi*100.0*tt))
	}
	db := make([]float32, plan.Bins())
	plan.MagnitudeDB(sig[:2048], db)

	ins := InspectSignals(sig, db, sr)
	if !ins.UltrasonicActive || ins.UltrasonicKind != "Ultrasonic_Beacon" {
		t.Fatalf("expected Ultrasonic_Beacon @ 21.5kHz, got %+v", ins)
	}
	if math.Abs(float64(ins.UltrasonicFreqHz-21500.0)) > 120.0 {
		t.Fatalf("ultrasonic freq=%.1f, want ~21500", ins.UltrasonicFreqHz)
	}
	if ins.MainsHumHz != 50.0 {
		t.Fatalf("expected 50 Hz mains hum, got %.1f", ins.MainsHumHz)
	}

	// Verify 3.15 kHz smoke alarm band & Mel + Log/Lin column mapping + decimation + all waveform generators.
	alarmSig := genSine(48000, 3150.0, 0.7, 1024)
	p48 := NewFFTPlan(1024, WindowHann)
	db48 := make([]float32, p48.Bins())
	p48.MagnitudeDB(alarmSig, db48)
	alIns := InspectSignals(alarmSig, db48, 48000)
	if !alIns.AlarmDetected {
		t.Fatalf("expected Smoke_T3_3kHz detection, got %+v", alIns)
	}

	var cols [DisplayBins]float32
	for _, mode := range []ScaleMode{ScaleLogRTA, ScaleLinear, ScaleMel} {
		MapSpectrumToColumns(db48, 48000, mode, 40, 24000, cols[:])
		if mode.String() == "" || ColumnCenterFreqHz(10, DisplayBins, mode, 40, 24000) <= 40 {
			t.Fatalf("unexpected column center freq for mode %v", mode)
		}
	}

	dec := make([]float32, 3200)
	if n := DecimateTo16k(sig, 96000, dec); n != 1600 {
		t.Fatalf("DecimateTo16k(96k->16k) got %d, want 1600", n)
	}

	melFE := NewMelFrontend()
	for range SoundNetFrames {
		melFE.PushFrame(alarmSig[:MLFFTSize])
	}
	if !melFE.ReadySoundNet() || !melFE.ReadyAnomaly() || melFE.CenterFreqHz(0) <= 0 {
		t.Fatal("MelFrontend readiness/center freq check failed")
	}
	var sn [2 * MLNumMels * SoundNetFrames]float32
	var ae [MLNumMels * AnomalyFrames]float32
	melFE.ExtractSoundNetTensor(&sn)
	melFE.ExtractAnomalyPatch(&ae)

	for _, wk := range []WaveformKind{WaveSine, WaveSquare, WaveWhiteNoise, WavePinkNoise, WaveLogChirp} {
		buf := SynthesizePCM16(ToneSpec{Kind: wk, FreqHz: 440, SampleRate: 16000, DurationSec: 0.1, Amplitude: 0.4})
		if len(buf) != 1600 || wk.String() == "" {
			t.Fatalf("SynthesizePCM16(%v) failed", wk)
		}
	}
}

func TestSynthesizePCM16SafetyCaps(t *testing.T) {
	// Deliberately pass unsafe amplitude=5.0 and duration=99s -> must clamp to <=0.70 and <=10s.
	pcm := SynthesizePCM16(ToneSpec{
		Kind:        WaveSine,
		FreqHz:      1000,
		SampleRate:  16000,
		DurationSec: 99.0,
		Amplitude:   5.0,
	})
	if len(pcm) != 160000 {
		t.Fatalf("duration not capped at 10s: got %d samples", len(pcm))
	}
	var maxAbs int16
	for _, s := range pcm {
		if s < 0 {
			s = -s
		}
		if s > maxAbs {
			maxAbs = s
		}
	}
	if maxAbs > int16(23265) {
		t.Fatalf("amplitude exceeded ear-safe 70%% cap: peak=%d", maxAbs)
	}
}

func FuzzDTMFDecode(f *testing.F) {
	f.Add([]byte{0, 1, 2, 3, 255, 128})
	f.Fuzz(func(t *testing.T, data []byte) {
		samples := make([]float32, len(data))
		for i, b := range data {
			samples[i] = (float32(b) - 128.0) / 128.0
		}
		_, _, _ = DetectDTMF(samples, 16000)
	})
}

func BenchmarkFFTAndMelZeroAlloc(b *testing.B) {
	plan := NewFFTPlan(1024, WindowHann)
	mel := NewMelFrontend()
	sig := genSine(16000, 440, 0.5, 1024)
	pow := make([]float32, plan.Bins())
	var melOut [MLNumMels]float32

	b.ReportAllocs()
	for b.Loop() {
		plan.PowerSpectrum(sig, pow)
		mel.ComputeFrame(sig[:512], &melOut)
	}
}
