package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"audio-studio/internal/runner"
)

func main() {
	simMode := flag.Bool("sim", false, "Run in simulated acoustic mode without hardware")
	probeOnly := flag.Bool("probe", false, "Print ES8389 mixer, config & loaded .czml model info and exit")
	mcpMode := flag.Bool("mcp", false, "Run stdio JSON-RPC 2.0 MCP server (requires Settings opt-in)")
	rate := flag.Int("rate", 0, "Override sample rate (16000, 48000, or 96000 Hz)")
	fbPath := flag.String("fb", "/dev/fb0", "Framebuffer device path (empty for headless)")
	cfgPath := flag.String("config", "", "Explicit config.json path override")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	opts := runner.Options{
		SimMode:    *simMode,
		ProbeOnly:  *probeOnly,
		MCPMode:    *mcpMode,
		SampleRate: *rate,
		FBPath:     *fbPath,
		ConfigPath: *cfgPath,
	}
	if err := runner.Run(ctx, opts, os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "audio-studio: %v\n", err)
		os.Exit(1)
	}
}
