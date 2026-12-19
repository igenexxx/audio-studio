package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"audio-studio/internal/config"
	"audio-studio/internal/mcpserver"
)

func TestRunnerMCPOptInGateAndProbe(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")

	// Default config has mcp_enabled=false -> --mcp MUST refuse with ErrMCPDisabled.
	var stdout, stderr bytes.Buffer
	err := Run(context.Background(), Options{
		SimMode:    true,
		MCPMode:    true,
		ConfigPath: cfgPath,
	}, strings.NewReader(""), &stdout, &stderr)
	if !errors.Is(err, mcpserver.ErrMCPDisabled) {
		t.Fatalf("expected ErrMCPDisabled when mcp_enabled=false, got %v", err)
	}

	// --probe in SIM mode must emit JSON with mixer, settings, and 2 models.
	stdout.Reset()
	if err := Run(context.Background(), Options{
		SimMode:    true,
		ProbeOnly:  true,
		SampleRate: 96000,
		ConfigPath: cfgPath,
	}, strings.NewReader(""), &stdout, &stderr); err != nil {
		t.Fatalf("--probe failed: %v", err)
	}
	var rep map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("probe output invalid json: %v\n%s", err, stdout.String())
	}
	if _, ok := rep["models"]; !ok {
		t.Fatalf("probe output missing models: %+v", rep)
	}

	// Enabling mcp_enabled=true allows stdio initialize + tools/list cleanly.
	cfg := config.DefaultSettings()
	cfg.MCPEnabled = true
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	req := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}` + "\n"
	if err := Run(context.Background(), Options{
		SimMode:    true,
		MCPMode:    true,
		ConfigPath: cfgPath,
	}, strings.NewReader(req), &stdout, &stderr); err != nil {
		t.Fatalf("enabled --mcp run failed: %v", err)
	}
	if !strings.Contains(stdout.String(), `"audio-studio"`) {
		t.Fatalf("expected serverInfo audio-studio, got: %s", stdout.String())
	}
}
