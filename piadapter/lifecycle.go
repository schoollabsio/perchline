package piadapter

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/schoollabsio/perchline/piwire"
)

// StartProcess spawns pi and returns a ready Client. The Client owns the process:
// Kill stops it, Wait reaps it. Neither the process nor its pipes escape this
// module, so callers drive pi through the rpc protocol alone.
//
// The launch description is a piwire.LaunchConfig, so the vocabulary is shared
// with the domain and this package need not be imported by it.
func StartProcess(cfg piwire.LaunchConfig) (*Client, error) {
	args := append([]string{"--mode", "rpc", "--no-extensions"}, cfg.Args...)
	if cfg.Extension != "" {
		args = append(args, "-e", cfg.Extension)
	}
	if cfg.SessionDir != "" {
		args = append(args, "--session-dir", cfg.SessionDir)
	}
	if cfg.Provider != "" {
		args = append(args, "--provider", cfg.Provider)
	}
	if cfg.Model != "" {
		args = append(args, "--model", cfg.Model)
	}
	if cfg.SystemPrompt != "" {
		args = append(args, "--system-prompt", cfg.SystemPrompt)
	}

	cmd := exec.Command(cfg.Binary, args...)
	cmd.Dir = cfg.Dir
	cmd.Env = MergedEnv(cfg.Env)

	// StdinPipe and StdoutPipe set up the pipes but do NOT start the
	// process (since Go 1.22); cmd.Start() below does. A bad binary
	// surfaces here as an error rather than blocking until exit. pi is a
	// long-lived sidecar, so StartProcess must return promptly so the
	// caller can send the task and stream events.
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("piadapter: stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("piadapter: stdout pipe: %w", err)
	}
	// Stderr is inherited: useful during development, and pi writes only
	// protocol JSON to stdout.

	c := NewWithPipes(stdin, stdout)
	if err := cmd.Start(); err != nil {
		_ = c.Close() // close stdin so the read loop sees EOF
		return nil, fmt.Errorf("piadapter: start: %w", err)
	}
	c.waitFn = func() error { return cmd.Wait() }
	c.killFn = func() error { return cmd.Process.Kill() }
	return c, nil
}

// MergedEnv returns os.Environ() overlaid with extra (extra wins).
func MergedEnv(extra []string) []string {
	base := os.Environ()
	override := map[string]string{}
	for _, kv := range extra {
		if i := strings.IndexByte(kv, '='); i > 0 {
			override[kv[:i]] = kv
		}
	}
	out := make([]string, 0, len(base)+len(extra))
	for _, kv := range base {
		if i := strings.IndexByte(kv, '='); i > 0 {
			if _, replaced := override[kv[:i]]; replaced {
				continue
			}
		}
		out = append(out, kv)
	}
	for _, kv := range override {
		out = append(out, kv)
	}
	return out
}
