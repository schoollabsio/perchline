// Package main is the sandbox runner: the container entry point. It reads a
// RunSpec from stdin, drives the agent against pi, and streams each event plus
// the terminal record to stdout as JSONL (see perchline.RunStream). It performs no
// persistence; Perchline (the control plane) consumes the stream and records runs.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/piadapter"
	"github.com/schoollabsio/perchline/piwire"
)

// The runner drives the sidecar through the adapter, and RunStream builds its
// executor from the installed default, so the wiring layer installs it here.
func init() { piwire.SetDefaultLauncher(piadapter.Launcher()) }

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "sandbox: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	// Paths default to the image layout; overridable for local testing.
	dataDir := firstNonEmpty(os.Getenv("PERCHLINE_SANDBOX_DATA_DIR"), "/perchline")
	piBinary := firstNonEmpty(os.Getenv("PERCHLINE_SANDBOX_PI"), "pi")
	denoBinary := firstNonEmpty(os.Getenv("PERCHLINE_SANDBOX_DENO"), "deno")
	// Honour termination so the container exits promptly on SIGTERM/SIGINT.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return perchline.RunStream(ctx, os.Stdin, os.Stdout, dataDir, piBinary, denoBinary)
}

func firstNonEmpty(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
