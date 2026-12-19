package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"audio-studio/internal/dsp"
)

func (s *Server) registerV02Tools() {
	s.handlers["audio_profile_calibrate_background"] = s.toolCalibrateBackground
	s.handlers["audio_profile_enroll_sequence"] = s.toolEnrollSequence
	s.handlers["audio_profile_enroll_keyword"] = s.toolEnrollKeyword
	s.handlers["audio_profile_auto_threshold"] = s.toolAutoThreshold
	s.handlers["audio_kws_listen"] = s.toolKWSListen
	s.handlers["audio_doppler_probe"] = s.toolDopplerProbe
}

func (s *Server) toolCalibrateBackground(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		DurationMS int `json:"duration_ms"`
	}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &args)
	}
	if args.DurationMS <= 0 {
		args.DurationMS = 3000
	}
	dur := time.Duration(max(1000, min(8000, args.DurationMS))) * time.Millisecond
	envN, kwsN := s.backend.CalibrateBackground(ctx, dur)
	return map[string]any{
		"calibrated":       true,
		"env_prototypes":   envN,
		"kws_prototypes":   kwsN,
		"duration_ms":      int(dur.Milliseconds()),
	}, nil
}

func (s *Server) toolEnrollSequence(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Name       string `json:"name"`
		DurationMS int    `json:"duration_ms"`
	}
	if err := json.Unmarshal(raw, &args); err != nil || strings.TrimSpace(args.Name) == "" {
		return nil, fmt.Errorf("sequence profile name is required")
	}
	if args.DurationMS <= 0 {
		args.DurationMS = 2500
	}
	dur := time.Duration(max(1500, min(3500, args.DurationMS))) * time.Millisecond
	if err := s.backend.EnrollSequence(ctx, strings.TrimSpace(args.Name), dur); err != nil {
		return nil, err
	}
	return map[string]any{
		"enrolled_sequence": strings.TrimSpace(args.Name),
		"duration_ms":       int(dur.Milliseconds()),
	}, nil
}

func (s *Server) toolEnrollKeyword(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Name        string `json:"name"`
		BuiltinWord string `json:"builtin_word"`
		DurationMS  int    `json:"duration_ms"`
	}
	if err := json.Unmarshal(raw, &args); err != nil || strings.TrimSpace(args.Name) == "" {
		return nil, fmt.Errorf("keyword profile name is required")
	}
	if args.DurationMS <= 0 {
		args.DurationMS = 900
	}
	dur := time.Duration(max(400, min(3000, args.DurationMS))) * time.Millisecond
	if err := s.backend.EnrollKeyword(ctx, strings.TrimSpace(args.Name), strings.TrimSpace(args.BuiltinWord), dur); err != nil {
		return nil, err
	}
	return map[string]any{
		"enrolled_keyword": strings.TrimSpace(args.Name),
		"builtin_word":     strings.TrimSpace(args.BuiltinWord),
	}, nil
}

func (s *Server) toolAutoThreshold(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &args); err != nil || strings.TrimSpace(args.Name) == "" {
		return nil, fmt.Errorf("profile name is required")
	}
	th, minPos, maxBg, err := s.backend.AutoThreshold(strings.TrimSpace(args.Name))
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"profile":        strings.TrimSpace(args.Name),
		"min_similarity": th,
		"min_positive":   minPos,
		"max_background": maxBg,
	}, nil
}

func (s *Server) toolKWSListen(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		DurationMS int `json:"duration_ms"`
	}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &args)
	}
	if args.DurationMS <= 0 {
		args.DurationMS = 900
	}
	dur := time.Duration(max(400, min(4000, args.DurationMS))) * time.Millisecond
	f := s.backend.ListenKWS(ctx, dur)
	return map[string]any{
		"kws":           f.KWS,
		"rms_dbfs":      f.Features.RMSDBFS,
		"profile_match": f.ProfileMatch,
	}, nil
}

func (s *Server) toolDopplerProbe(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		CarrierHz    float64 `json:"carrier_hz"`
		DurationMS   int     `json:"duration_ms"`
		ConfirmAudio bool    `json:"confirm_audio"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if !args.ConfirmAudio {
		return nil, fmt.Errorf("ultrasonic emission refused: set confirm_audio=true explicitly")
	}
	if args.CarrierHz <= 0 {
		args.CarrierHz = dsp.DopplerDefaultCarrierHz
	}
	if args.DurationMS <= 0 {
		args.DurationMS = 1200
	}
	dur := time.Duration(max(400, min(5000, args.DurationMS))) * time.Millisecond
	res := s.backend.ProbeDoppler(ctx, args.CarrierHz, dur)
	return map[string]any{
		"doppler": res,
	}, nil
}
