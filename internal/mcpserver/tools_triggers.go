package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"audio-studio/internal/audioml"
	"audio-studio/internal/trigger"
)

func errProfileNotFound(name string) error {
	return fmt.Errorf("profile %q not found", name)
}

func errNoScriptBound(name string) error {
	return fmt.Errorf("profile %q has no script_path bound", name)
}

func (s *Server) registerTriggerTools() {
	s.handlers["audio_profile_set_trigger"] = s.toolProfileSetTrigger
	s.handlers["audio_profile_test_trigger"] = s.toolProfileTestTrigger
	s.handlers["audio_trigger_logs_list"] = s.toolTriggerLogsList
	s.handlers["audio_trigger_logs_clear"] = s.toolTriggerLogsClear
}

func (s *Server) toolProfileSetTrigger(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Name          string   `json:"name"`
		ScriptPath    *string  `json:"script_path"`
		Enabled       *bool    `json:"enabled"`
		MinSimilarity *float32 `json:"min_similarity"`
		CooldownSec   *int     `json:"cooldown_sec"`
	}
	if err := json.Unmarshal(raw, &args); err != nil || strings.TrimSpace(args.Name) == "" {
		return nil, fmt.Errorf("profile name is required")
	}

	var cur audioml.TriggerRule
	found := false
	for _, p := range s.backend.ListProfiles() {
		if strings.EqualFold(p.Name, strings.TrimSpace(args.Name)) {
			cur = p.Trigger
			found = true
			break
		}
	}
	if !found {
		return nil, errProfileNotFound(args.Name)
	}
	if args.ScriptPath != nil {
		cur.ScriptPath = strings.TrimSpace(*args.ScriptPath)
		if args.Enabled == nil {
			cur.Enabled = cur.ScriptPath != ""
		}
	}
	if args.Enabled != nil {
		cur.Enabled = *args.Enabled
	}
	if args.MinSimilarity != nil {
		cur.MinSimilarity = *args.MinSimilarity
	}
	if args.CooldownSec != nil {
		cur.CooldownSec = *args.CooldownSec
	}
	cur.Sanitize()

	if err := s.backend.SetProfileTrigger(args.Name, cur); err != nil {
		return nil, err
	}
	validation := "ok"
	if cur.ScriptPath == "" {
		validation = "cleared"
	} else if _, err := trigger.ResolveScriptPath(cur.ScriptPath); err != nil {
		validation = err.Error()
	}
	return map[string]any{
		"profile":    strings.TrimSpace(args.Name),
		"trigger":    cur,
		"validation": validation,
	}, nil
}

func (s *Server) toolProfileTestTrigger(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Name        string `json:"name"`
		ConfirmExec bool   `json:"confirm_exec"`
	}
	if err := json.Unmarshal(raw, &args); err != nil || strings.TrimSpace(args.Name) == "" {
		return nil, fmt.Errorf("profile name is required")
	}
	if !args.ConfirmExec {
		return nil, fmt.Errorf("script execution refused: set confirm_exec=true explicitly")
	}
	ev, err := s.backend.TestProfileTrigger(ctx, args.Name)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"event": ev,
	}, nil
}

func (s *Server) toolTriggerLogsList(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Limit   int    `json:"limit"`
		Profile string `json:"profile"`
	}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &args)
	}
	if args.Limit <= 0 || args.Limit > trigger.MaxLogEntries {
		args.Limit = 50
	}
	events := s.backend.ListTriggerLogs(args.Limit, args.Profile)
	return map[string]any{
		"count":  len(events),
		"events": events,
	}, nil
}

func (s *Server) toolTriggerLogsClear(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Confirm bool `json:"confirm"`
	}
	if err := json.Unmarshal(raw, &args); err != nil || !args.Confirm {
		return nil, fmt.Errorf("clear refused: set confirm=true explicitly")
	}
	if err := s.backend.ClearTriggerLogs(); err != nil {
		return nil, err
	}
	return map[string]any{"cleared": true}, nil
}
