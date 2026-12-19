package audio

import (
	"encoding/binary"
	"time"

	"audio-studio/internal/audioml"
	"audio-studio/internal/dsp"
	"audio-studio/internal/wavfile"
)

// AnalyzeClip runs offline DSP + SoundNet-2D + AnomalyAE-2D over a saved WAV Clip.
func (e *Engine) AnalyzeClip(clip wavfile.Clip) AcousticFrame {
	f32 := clip.ToFloat32()
	dc := dsp.NewDCBlocker()
	dc.ProcessInPlace(f32)

	fftN := 1024
	if clip.SampleRate >= 96000 {
		fftN = 2048
	}
	plan := dsp.NewFFTPlan(fftN, dsp.WindowHann)
	pow := make([]float32, plan.Bins())
	db := make([]float32, plan.Bins())
	win := f32
	if len(win) > fftN {
		win = win[len(win)/2-fftN/2 : len(win)/2+fftN/2]
	}
	plan.PowerSpectrum(win, pow)
	plan.MagnitudeDB(win, db)

	var frame AcousticFrame
	frame.Timestamp = time.Now().UTC()
	frame.SampleRate = clip.SampleRate
	frame.BackendLabel = "WAV"
	frame.UltrasonicOK = clip.SampleRate >= 96000
	frame.Features = dsp.ComputeSpectralFeatures(pow, nil, clip.SampleRate)
	frame.Features.RMSDBFS, frame.Features.PeakDBFS, frame.Features.CrestFactor, frame.Features.ZCR, frame.Features.ClippingFlag =
		dsp.ComputeTimeFeatures(win)
	dsp.MapSpectrumToColumns(db, clip.SampleRate, dsp.ScaleLogRTA, 40, float64(clip.SampleRate)/2, frame.SpectrumCols[:])
	if clip.SampleRate >= 48000 {
		dsp.MapSpectrumToColumns(db, clip.SampleRate, dsp.ScaleLinear, 18000, float64(clip.SampleRate)/2, frame.UltraCols[:])
	}
	downsampleWaveform(win, &frame.Waveform)

	dec16 := make([]float32, max(len(f32), 16000))
	n16 := dsp.DecimateTo16k(f32, clip.SampleRate, dec16)
	dec16 = dec16[:n16]

	yin := dsp.NewYINDetector()
	if len(dec16) >= 1024 {
		frame.Pitch = yin.Detect(dec16[:1024], dsp.MLSampleRate)
	}
	frame.Signals = dsp.InspectSignals(win, db, clip.SampleRate)

	melFE := dsp.NewMelFrontend()
	for off := 0; off+dsp.MLFFTSize <= len(dec16); off += dsp.MLHopSize {
		melFE.PushFrame(dec16[off : off+dsp.MLFFTSize])
	}
	if e.models != nil {
		var snIn [2 * dsp.MLNumMels * dsp.SoundNetFrames]float32
		var snWS audioml.SoundNetWorkspace
		melFE.ExtractSoundNetTensor(&snIn)
		frame.Sound = e.models.SoundNet.InferSoundNet(&snWS, &snIn)
		if e.profiles != nil {
			frame.ProfileMatch = e.profiles.MatchTop3(frame.Sound.Embedding)
		}
		var aeIn [dsp.MLNumMels * dsp.AnomalyFrames]float32
		var aeWS audioml.AnomalyAEWorkspace
		melFE.ExtractAnomalyPatch(&aeIn)
		frame.AnomalyAE = e.models.AnomalyAE.InferAnomalyAE(&aeWS, &aeIn, melFE)
	}
	return frame
}

func readFullChunk(r interface{ Read([]byte) (int, error) }, dst []byte) (int, error) {
	got := 0
	for got < len(dst) {
		n, err := r.Read(dst[got:])
		got += n
		if err != nil {
			return got, err
		}
		if n == 0 {
			break
		}
	}
	return got, nil
}

func extractMonoChannel(raw []byte, channels int, mode string, dst []float32) {
	if channels < 2 {
		for i := range dst {
			s := int16(binary.LittleEndian.Uint16(raw[i*2 : i*2+2]))
			dst[i] = float32(s) / 32768.0
		}
		return
	}
	var sumL, sumR float64
	if mode == "auto" {
		for i := range dst {
			off := i * 4
			l := float64(int16(binary.LittleEndian.Uint16(raw[off : off+2])))
			r := float64(int16(binary.LittleEndian.Uint16(raw[off+2 : off+4])))
			sumL += l * l
			sumR += r * r
		}
	}
	useRight := mode == "right" || (mode == "auto" && sumR > sumL*1.15)
	useLeft := mode == "left" || (mode == "auto" && !useRight && sumL > sumR*1.15)

	for i := range dst {
		off := i * 4
		l := float32(int16(binary.LittleEndian.Uint16(raw[off:off+2]))) / 32768.0
		r := float32(int16(binary.LittleEndian.Uint16(raw[off+2:off+4]))) / 32768.0
		switch {
		case useRight:
			dst[i] = r
		case useLeft:
			dst[i] = l
		default:
			dst[i] = 0.5 * (l + r)
		}
	}
}

func downsampleWaveform(src []float32, dst *[WavePoints]float32) {
	n := len(src)
	if n == 0 {
		clear(dst[:])
		return
	}
	start := 0
	limit := n / 3
	for i := 1; i < limit; i++ {
		if src[i-1] < 0 && src[i] >= 0 {
			start = i
			break
		}
	}
	span := n - start
	for i := range WavePoints {
		idx := start + (i*span)/WavePoints
		if idx >= n {
			idx = n - 1
		}
		dst[i] = src[idx]
	}
}
