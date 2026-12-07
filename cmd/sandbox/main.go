// Package main is the sandbox runner: the container entry point. It reads a
// RunSpec from stdin, drives the agent against pi, and streams each event plus
// the terminal record to stdout as JSONL (see atc.RunStream). It performs no
// persistence; ATC (the control plane) consumes the stream and records runs.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/schoollabsio/atc/atc"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "sandbox: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	// Paths default to the image layout; overridable for local testing.
	dataDir := firstNonEmpty(os.Getenv("ATC_SANDBOX_DATA_DIR"), "/atc")
	piBinary := firstNonEmpty(os.Getenv("ATC_SANDBOX_PI"), "pi")
	denoBinary := firstNonEmpty(os.Getenv("ATC_SANDBOX_DENO"), "deno")
	// Honour termination so the container exits promptly on SIGTERM/SIGINT.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return atc.RunStream(ctx, os.Stdin, os.Stdout, dataDir, piBinary, denoBinary)
}

func firstNonEmpty(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
