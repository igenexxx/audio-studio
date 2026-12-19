package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

func (s *Server) registerLibraryTools() {
	s.handlers["audio_recordings_list"] = s.toolRecordingsList
	s.handlers["audio_recording_analyze"] = s.toolRecordingAnalyze
	s.handlers["audio_recording_delete"] = s.toolRecordingDelete
	s.handlers["audio_profile_enroll"] = s.toolProfileEnroll
	s.handlers["audio_profile_match"] = s.toolProfileMatch
}

func (s *Server) toolRecordingsList(_ context.Context, _ json.RawMessage) (any, error) {
	items, err := s.backend.ListRecordings()
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"count":      len(items),
		"recordings": items,
	}, nil
}

func (s *Server) toolRecordingAnalyze(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Filename string `json:"filename"`
	}
	if err := json.Unmarshal(raw, &args); err != nil || strings.TrimSpace(args.Filename) == "" {
		return nil, fmt.Errorf("filename is required")
	}
	frame, err := s.backend.AnalyzeRecording(args.Filename)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"filename":   args.Filename,
		"sound":      frame.Sound,
		"features":   frame.Features,
		"pitch":      frame.Pitch,
		"signals":    frame.Signals,
		"anomaly_ae": frame.AnomalyAE,
	}, nil
}

func (s *Server) toolRecordingDelete(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Filename string `json:"filename"`
		Confirm  bool   `json:"confirm"`
	}
	if err := json.Unmarshal(raw, &args); err != nil || strings.TrimSpace(args.Filename) == "" {
		return nil, fmt.Errorf("filename is required")
	}
	if !args.Confirm {
		return nil, fmt.Errorf("deletion refused: set confirm=true explicitly")
	}
	if err := s.backend.DeleteRecording(args.Filename); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": args.Filename}, nil
}

func (s *Server) toolProfileEnroll(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &args); err != nil || strings.TrimSpace(args.Name) == "" {
		return nil, fmt.Errorf("profile name is required")
	}
	if err := s.backend.EnrollLiveProfile(args.Name); err != nil {
		return nil, err
	}
	return map[string]any{"enrolled": strings.TrimSpace(args.Name)}, nil
}

func (s *Server) toolProfileMatch(_ context.Context, _ json.RawMessage) (any, error) {
	f := s.backend.LatestFrame()
	return map[string]any{
		"profiles":     s.backend.ListProfiles(),
		"live_matches": f.ProfileMatch,
	}, nil
}
