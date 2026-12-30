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

// piProcessLauncher is the production PiLauncher: the spawn is delegated to
// piadapter, which owns the process, its pipes, and the rpc protocol. The domain
// declares the seam and the wiring layer supplies the implementation, so the
// adapter stays a transport detail and the domain code never imports it.
type piProcessLauncher struct{}

func (piProcessLauncher) Start(cfg piwire.LaunchConfig) (perchline.PiSession, error) {
	return piadapter.StartProcess(cfg)
}

// *piadapter.Client is the production PiSession.
var _ perchline.PiSession = (*piadapter.Client)(nil)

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
	// The domain drives the sidecar through the PiLauncher seam; the wiring layer
	// supplies the implementation.
	perchline.SetPiLauncher(piProcessLauncher{})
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
