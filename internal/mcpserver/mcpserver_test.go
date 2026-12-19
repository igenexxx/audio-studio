package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"audio-studio/internal/audio"
	"audio-studio/internal/audioml"
	"audio-studio/internal/config"
	"audio-studio/internal/trigger"
	"audio-studio/internal/wavfile"
)

func TestCheckOptInDefaultDeny(t *testing.T) {
	if err := CheckOptIn(false); !errors.Is(err, ErrMCPDisabled) {
		t.Fatalf("CheckOptIn(false) = %v, want ErrMCPDisabled", err)
	}
	if err := CheckOptIn(true); err != nil {
		t.Fatalf("CheckOptIn(true) = %v, want nil", err)
	}
}

func TestMCPStdioLifecycleAndSafetyGuards(t *testing.T) {
	models, err := audioml.LoadModels("")
	if err != nil {
		t.Fatalf("LoadModels: %v", err)
	}
	dir := t.TempDir()
	lib := wavfile.NewLibrary(filepath.Join(dir, "rec"))
	profs := audioml.NewSoundProfileIndex(filepath.Join(dir, "profiles.json"))
	tr := audio.NewSimTransport(true)
	cfg := config.DefaultSettings()
	cfg.MCPEnabled = true

	eng := audio.NewEngine(tr, models, profs, lib, cfg)
	trigStore := trigger.NewLogStore(filepath.Join(dir, "trigger_log.jsonl"), 50)
	eng.SetTriggerDispatcher(trigger.NewDispatcher(trigger.NewOSExecutor(), trigStore))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	eng.Start(ctx)
	defer eng.Stop()

	testScript := filepath.Join(dir, "ping.sh")
	if err := os.WriteFile(testScript, []byte("#!/bin/sh\necho \"PING $AUDIO_STUDIO_PROFILE\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Wait briefly for first simulated frame.
	select {
	case <-eng.Frames():
	case <-time.After(2 * time.Second):
		t.Fatal("engine did not produce initial frame")
	}

	_, err = lib.Save("sample1", 16000, make([]int16, 1600), wavfile.ClipMeta{TopClass: "Pure_Tone_Sine"})
	if err != nil {
		t.Fatal(err)
	}

	srv := NewServer(NewEngineBackend(eng, cfg))

	requests := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"audio_status","arguments":{}}}`,
		// Destructive delete without confirm=true MUST fail!
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"audio_recording_delete","arguments":{"filename":"sample1.wav","confirm":false}}}`,
		// Path traversal MUST fail even with confirm=true!
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"audio_recording_delete","arguments":{"filename":"../etc/passwd","confirm":true}}}`,
		// Speaker tone without confirm_audio=true MUST fail!
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"audio_generate_tone","arguments":{"wave":"sine","freq_hz":440,"confirm_audio":false}}}`,
		// Speaker tone with confirm_audio=true succeeds!
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"audio_generate_tone","arguments":{"wave":"sine","freq_hz":440,"duration_sec":0.2,"level_pct":95,"confirm_audio":true}}}`,
		// Profile enroll + match
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"audio_profile_enroll","arguments":{"name":"TestTone"}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"audio_profile_match","arguments":{}}}`,
		// Belt measure + high-res 30-500 Hz bar snapshot
		`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"audio_belt_measure","arguments":{"target_hz":110,"duration_ms":300,"reset":true}}}`,
		`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"audio_spectrum_snapshot","arguments":{"band":"bass_500hz"}}}`,
		// Script trigger bind, test guard, test exec, log list, log clear guard & clear
		fmt.Sprintf(`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"audio_profile_set_trigger","arguments":{"name":"TestTone","script_path":%q,"enabled":true,"min_similarity":0.80,"cooldown_sec":5}}}`, testScript),
		`{"jsonrpc":"2.0","id":13,"method":"tools/call","params":{"name":"audio_profile_test_trigger","arguments":{"name":"TestTone","confirm_exec":false}}}`,
		`{"jsonrpc":"2.0","id":14,"method":"tools/call","params":{"name":"audio_profile_test_trigger","arguments":{"name":"TestTone","confirm_exec":true}}}`,
		`{"jsonrpc":"2.0","id":15,"method":"tools/call","params":{"name":"audio_trigger_logs_list","arguments":{"limit":10}}}`,
		`{"jsonrpc":"2.0","id":16,"method":"tools/call","params":{"name":"audio_trigger_logs_clear","arguments":{"confirm":false}}}`,
		`{"jsonrpc":"2.0","id":17,"method":"tools/call","params":{"name":"audio_trigger_logs_clear","arguments":{"confirm":true}}}`,
		// v0.2.0: KWS keyword enroll, auto-threshold, KWS listen, Doppler safety guard & active probe
		`{"jsonrpc":"2.0","id":18,"method":"tools/call","params":{"name":"audio_profile_enroll_keyword","arguments":{"name":"VoiceStop","builtin_word":"stop"}}}`,
		`{"jsonrpc":"2.0","id":19,"method":"tools/call","params":{"name":"audio_profile_auto_threshold","arguments":{"name":"TestTone"}}}`,
		`{"jsonrpc":"2.0","id":20,"method":"tools/call","params":{"name":"audio_kws_listen","arguments":{"duration_ms":400}}}`,
		`{"jsonrpc":"2.0","id":21,"method":"tools/call","params":{"name":"audio_doppler_probe","arguments":{"carrier_hz":19500,"confirm_audio":false}}}`,
		`{"jsonrpc":"2.0","id":22,"method":"tools/call","params":{"name":"audio_doppler_probe","arguments":{"carrier_hz":19500,"duration_ms":400,"confirm_audio":true}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.ServeStdio(ctx, strings.NewReader(requests), &out); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 22 {
		t.Fatalf("expected 22 JSON-RPC responses, got %d:\n%s", len(lines), out.String())
	}

	checkIsError := func(line string, wantErr bool, label string) {
		t.Helper()
		var resp struct {
			Result map[string]any `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("%s: bad json: %v", label, err)
		}
		gotErr, _ := resp.Result["isError"].(bool)
		if gotErr != wantErr {
			t.Fatalf("%s: isError=%v, want %v (line=%s)", label, gotErr, wantErr, line)
		}
	}

	checkIsError(lines[2], false, "audio_status")
	checkIsError(lines[3], true, "delete without confirm")
	checkIsError(lines[4], true, "delete path traversal")
	checkIsError(lines[5], true, "tone without confirm_audio")
	checkIsError(lines[6], false, "tone with confirm_audio")
	checkIsError(lines[7], false, "profile enroll")
	checkIsError(lines[8], false, "profile match")
	checkIsError(lines[9], false, "belt measure")
	checkIsError(lines[10], false, "spectrum bass_500hz")
	if !strings.Contains(lines[10], "bass_500hz") || !strings.Contains(lines[10], "freq_hz") {
		t.Fatalf("expected bass_500hz bars payload, got %s", lines[10])
	}
	checkIsError(lines[11], false, "profile set trigger")
	checkIsError(lines[12], true, "test trigger without confirm_exec")
	checkIsError(lines[13], false, "test trigger with confirm_exec")
	if !strings.Contains(lines[13], "PING TestTone") {
		t.Fatalf("expected script stdout in test trigger response, got %s", lines[13])
	}
	checkIsError(lines[14], false, "trigger logs list")
	if !strings.Contains(lines[14], "TestTone") {
		t.Fatalf("expected TestTone in trigger logs, got %s", lines[14])
	}
	checkIsError(lines[15], true, "clear trigger logs without confirm")
	checkIsError(lines[16], false, "clear trigger logs with confirm")
	if trigStore.Count() != 0 {
		t.Fatalf("expected 0 trigger logs after clear, got %d", trigStore.Count())
	}
	checkIsError(lines[17], false, "enroll keyword")
	checkIsError(lines[18], false, "auto threshold")
	checkIsError(lines[19], false, "kws listen")
	checkIsError(lines[20], true, "doppler without confirm_audio")
	checkIsError(lines[21], false, "doppler with confirm_audio")
}
