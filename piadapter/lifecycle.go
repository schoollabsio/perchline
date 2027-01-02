package piadapter

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// LaunchConfig describes how to spawn pi for one invocation.
type LaunchConfig struct {
	Binary       string   // path to pi binary (or "pi" on PATH)
	Args         []string // full argument list
	Env          []string // the sidecar environment (overlays the minimal base; explicit entries win)
	Dir          string   // working directory (the agent workspace)
	Extension    string   // path to the deno_run.ts extension to load
	SessionDir   string   // pi session/state dir (the agent's .pi dir)
	Provider     string   // optional provider override
	Model        string   // optional model override
	SystemPrompt string   // optional system prompt (agent instructions)
}

// StartProcess spawns pi and returns a ready Client. The Client owns the process:
// Kill stops it, Wait reaps it. Neither the process nor its pipes escape this
// module, so callers drive pi through the rpc protocol alone.
func StartProcess(cfg LaunchConfig) (*Client, error) {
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
	cmd.Env = launchEnv(cfg.Env)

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

// baseEnvKeys is the small, fixed set of host environment variables the pi
// sidecar needs in order to function (finding the pi/deno/node binaries and
// writing scratch state). Everything else is default-deny: operator vars
// (Permissions.Env), provider keys, and per-run configuration are passed
// explicitly through LaunchConfig.Env.
var baseEnvKeys = []string{"PATH", "HOME", "TMPDIR"}

// launchEnv builds the sidecar's environment: a minimal base (see baseEnvKeys)
// overlaid with the explicit entries the caller passes in (explicit entries win).
//
// The host environment is deliberately NOT inherited wholesale. This matches the
// least-privilege boundary container mode enforces (docker only receives the
// explicit -e variables): a sidecar must never see env vars its operator did
// not declare — including the serve process's provider keys and other secrets.
// If the sidecar needs a variable from the host environment, the caller must
// pass it explicitly in LaunchConfig.Env.
func launchEnv(extra []string) []string {
	// explicit entries win over the base; the first occurrence of a key keeps
	// its slot and the last value wins, so the result is deterministic.
	byKey := map[string]string{}
	var order []string
	appendKV := func(kv string) {
		i := strings.IndexByte(kv, '=')
		if i <= 0 {
			return // skip malformed entries ("=v" or "novalue")
		}
		if _, dup := byKey[kv[:i]]; !dup {
			order = append(order, kv[:i])
		}
		byKey[kv[:i]] = kv
	}
	for _, k := range baseEnvKeys {
		if v, ok := os.LookupEnv(k); ok {
			appendKV(k + "=" + v)
		}
	}
	for _, kv := range extra {
		appendKV(kv)
	}
	out := make([]string, 0, len(order))
	for _, k := range order {
		out = append(out, byKey[k])
	}
	return out
}
