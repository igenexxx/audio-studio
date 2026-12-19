package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"audio-studio/internal/dsp"
)

func (s *Server) registerAnalyzeTools() {
	s.handlers["audio_status"] = s.toolStatus
	s.handlers["audio_listen_classify"] = s.toolListenClassify
	s.handlers["audio_spectrum_snapshot"] = s.toolSpectrumSnapshot
	s.handlers["audio_belt_measure"] = s.toolBeltMeasure
	s.handlers["audio_anomaly_check"] = s.toolAnomalyCheck
	s.handlers["audio_decode_signals"] = s.toolDecodeSignals
	s.handlers["audio_generate_tone"] = s.toolGenerateTone
}

func (s *Server) toolStatus(_ context.Context, _ json.RawMessage) (any, error) {
	f := s.backend.LatestFrame()
	return map[string]any{
		"settings":          s.backend.Settings(),
		"mixer":             s.backend.MixerState(),
		"models":            s.backend.ModelInfos(),
		"sample_rate":       f.SampleRate,
		"ultrasonic_ok":     f.UltrasonicOK,
		"rms_dbfs":          f.Features.RMSDBFS,
		"top_class":         f.Sound.Label,
		"confidence":        f.Sound.Confidence,
		"trigger_log_count": len(s.backend.ListTriggerLogs(200, "")),
	}, nil
}

func (s *Server) toolListenClassify(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		DurationMS int `json:"duration_ms"`
	}
	_ = json.Unmarshal(raw, &args)
	if args.DurationMS <= 0 {
		args.DurationMS = 1200
	}
	dur := time.Duration(max(500, min(5000, args.DurationMS))) * time.Millisecond
	f := s.backend.WaitFreshFrame(ctx, dur)
	return map[string]any{
		"sample_rate":   f.SampleRate,
		"sound":         f.Sound,
		"features":      f.Features,
		"pitch":         f.Pitch,
		"profile_match": f.ProfileMatch,
	}, nil
}

func (s *Server) toolSpectrumSnapshot(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		SampleRate int    `json:"sample_rate"`
		Scale      string `json:"scale"`
		Band       string `json:"band"`
	}
	_ = json.Unmarshal(raw, &args)
	scaleMode := dsp.ScaleLogRTA
	switch strings.ToLower(args.Scale) {
	case "lin":
		scaleMode = dsp.ScaleLinear
		s.backend.SetScaleMode(scaleMode)
	case "mel":
		scaleMode = dsp.ScaleMel
		s.backend.SetScaleMode(scaleMode)
	case "log":
		s.backend.SetScaleMode(scaleMode)
	}
	if args.SampleRate == 16000 || args.SampleRate == 48000 || args.SampleRate == 96000 {
		s.backend.SetSampleRate(args.SampleRate)
	}
	f := s.backend.WaitFreshFrame(ctx, 400*time.Millisecond)
	cols := f.SpectrumCols
	fLo, fHi := 40.0, float64(max(16000, f.SampleRate))/2.0
	band := "full"
	if strings.EqualFold(args.Band, "bass_500hz") {
		band = "bass_500hz"
		cols = f.LowBandCols
		fLo, fHi = dsp.LowBandMinHz, dsp.LowBandMaxHz
		scaleMode = dsp.ScaleLinear
	}
	type barEntry struct {
		Bar    int     `json:"bar"`
		FreqHz float64 `json:"freq_hz"`
		DB     float32 `json:"db"`
	}
	bars := make([]barEntry, dsp.DisplayBins)
	for i := range dsp.DisplayBins {
		bars[i] = barEntry{
			Bar:    i + 1,
			FreqHz: dsp.ColumnCenterFreqHz(i, dsp.DisplayBins, scaleMode, fLo, fHi),
			DB:     cols[i],
		}
	}
	return map[string]any{
		"sample_rate":   f.SampleRate,
		"band":          band,
		"ultrasonic_ok": f.UltrasonicOK,
		"peak_freq_hz":  f.Features.PeakFreqHz,
		"peak_bin_dbfs": f.Features.PeakBinDBFS,
		"bars":          bars,
		"ultra_cols":    f.UltraCols,
		"signals":       f.Signals,
	}, nil
}

func (s *Server) toolBeltMeasure(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		TargetHz   float32 `json:"target_hz"`
		DurationMS int     `json:"duration_ms"`
		Reset      bool    `json:"reset"`
	}
	_ = json.Unmarshal(raw, &args)
	if args.Reset {
		s.backend.ResetBeltPlucks()
	}
	if args.TargetHz >= 50 && args.TargetHz <= 300 {
		s.backend.SetBeltTarget(args.TargetHz)
	}
	if args.DurationMS <= 0 {
		args.DurationMS = 800
	}
	dur := time.Duration(max(300, min(5000, args.DurationMS))) * time.Millisecond
	f := s.backend.WaitFreshFrame(ctx, dur)
	return map[string]any{
		"sample_rate": f.SampleRate,
		"belt":        f.Belt,
	}, nil
}

func (s *Server) toolAnomalyCheck(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		LearnSec int `json:"learn_sec"`
	}
	_ = json.Unmarshal(raw, &args)
	if args.LearnSec > 0 {
		sec := min(15, args.LearnSec)
		s.backend.StartBaselineLearn(time.Duration(sec) * time.Second)
		return map[string]any{
			"status":    "learning_started",
			"learn_sec": sec,
		}, nil
	}
	f := s.backend.WaitFreshFrame(ctx, 300*time.Millisecond)
	return map[string]any{
		"learning":   f.Learning,
		"fused":      f.Fused,
		"baseline":   f.Baseline,
		"anomaly_ae": f.AnomalyAE,
		"logs":       s.backend.AnomalyLogs(),
	}, nil
}

func (s *Server) toolDecodeSignals(ctx context.Context, _ json.RawMessage) (any, error) {
	f := s.backend.WaitFreshFrame(ctx, 350*time.Millisecond)
	return map[string]any{
		"sample_rate":   f.SampleRate,
		"ultrasonic_ok": f.UltrasonicOK,
		"signals":       f.Signals,
		"pitch":         f.Pitch,
	}, nil
}

func (s *Server) toolGenerateTone(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Wave         string  `json:"wave"`
		FreqHz       float64 `json:"freq_hz"`
		DurationSec  float64 `json:"duration_sec"`
		LevelPct     int     `json:"level_pct"`
		ConfirmAudio bool    `json:"confirm_audio"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if !args.ConfirmAudio {
		return nil, fmt.Errorf("speaker output blocked: set confirm_audio=true explicitly")
	}
	kind := dsp.WaveSine
	switch strings.ToLower(args.Wave) {
	case "square":
		kind = dsp.WaveSquare
	case "white":
		kind = dsp.WaveWhiteNoise
	case "pink":
		kind = dsp.WavePinkNoise
	case "chirp":
		kind = dsp.WaveLogChirp
	}
	if args.FreqHz <= 0 {
		args.FreqHz = 440
	}
	if args.DurationSec <= 0 {
		args.DurationSec = 1.0
	}
	if args.LevelPct <= 0 {
		args.LevelPct = 35
	}
	spec := dsp.ToneSpec{
		Kind:        kind,
		FreqHz:      max(40, min(20000, args.FreqHz)),
		EndFreqHz:   14000,
		SampleRate:  48000,
		DurationSec: max(0.1, min(10.0, args.DurationSec)),
		Amplitude:   float64(max(5, min(70, args.LevelPct))) / 100.0,
	}
	if err := s.backend.PlayTone(ctx, spec); err != nil {
		return nil, err
	}
	return map[string]any{
		"played":       true,
		"wave":         spec.Kind.String(),
		"freq_hz":      spec.FreqHz,
		"duration_sec": spec.DurationSec,
		"level_pct":    int(spec.Amplitude * 100),
	}, nil
}
