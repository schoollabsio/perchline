package perchline

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

// ContainerConfig describes how one run is executed inside a container. Only
// Image is required; the resource flags and env are optional. Env is
// deliberately minimal: Perchline supplies only the operator's provider key (see
// runInContainer), never the host environment — this is the least-privilege
// boundary.
type ContainerConfig struct {
	Image      string   // base image (required)
	Memory     string   // --memory (e.g. "512m")
	CPU        string   // --cpus (e.g. "1.0")
	Network    string   // --network
	DataDir    string   // PERCHLINE_SANDBOX_DATA_DIR inside the container (optional)
	PiBinary   string   // PERCHLINE_SANDBOX_PI
	DenoBinary string   // PERCHLINE_SANDBOX_DENO
	ExtraEnv   []string // extra -e KEY=VALUE (Perchline adds the provider key)
	// AddHostGateway adds `--add-host host.docker.internal:host-gateway` so a
	// delegating container can reach the Perchline API on the host.
	AddHostGateway bool
}

// dockerRunArgs builds the argument list for `docker run` to execute one run.
// It never copies the host environment, so the container sees only what is
// passed here.
func dockerRunArgs(spec RunSpec, cfg ContainerConfig) []string {
	args := []string{
		"run", "--rm", "-i",
		// Hardened isolation defaults (see execution-environment-design.md).
		"--cap-drop=ALL",
		"--read-only",
		"--security-opt=no-new-privileges:true",
		// Writable scratch under the read-only rootfs: the per-run workspace
		// Writable scratch under the read-only rootfs: the per-run workspace
		// (/perchline) and a world-writable /tmp. Both are tmpfs, so they are fresh
		// per run (ephemeral containers). `exec` is enabled on both (mode=1777,exec) so
		// operators can build and run code in the workspace and in /tmp; `nosuid` and
		// `nodev` remain, and the rootfs stays read-only + cap-drop=ALL.
		"--tmpfs", "/perchline:mode=1777,exec",
		"--tmpfs", "/tmp:mode=1777,exec",
	}
	if cfg.Memory != "" {
		args = append(args, "--memory="+cfg.Memory)
	}
	if cfg.CPU != "" {
		args = append(args, "--cpus="+cfg.CPU)
	}
	if cfg.Network != "" {
		args = append(args, "--network="+cfg.Network)
	}
	if cfg.DataDir != "" {
		args = append(args, "-e", "PERCHLINE_SANDBOX_DATA_DIR="+cfg.DataDir)
	}
	if cfg.PiBinary != "" {
		args = append(args, "-e", "PERCHLINE_SANDBOX_PI="+cfg.PiBinary)
	}
	if cfg.DenoBinary != "" {
		args = append(args, "-e", "PERCHLINE_SANDBOX_DENO="+cfg.DenoBinary)
	}
	if cfg.AddHostGateway {
		args = append(args, "--add-host", "host.docker.internal:host-gateway")
	}
	for _, kv := range cfg.ExtraEnv {
		args = append(args, "-e", kv)
	}
	args = append(args, cfg.Image)
	return args
}

// LaunchResult is what a launcher hands back from Launch. Stdout is the
// JSONL event stream; ContainerID is the running container's ID ("" for fake
// launchers) so the server can persist it on the run and reap the container
// later; Close stops and reaps the container (idempotent). Container stderr
// is logged line-by-line (prefixed with the run ID) so failures are
// diagnosable in the serve log; it is intentionally not part of the JSONL
// stream, which stays a machine-readable event log.
type LaunchResult struct {
	Stdout      io.Reader
	ContainerID string
	Close       func() error
}

// ContainerLauncher executes one run in a container and returns its stream,
// container ID. It is an interface so tests can inject a fake without Docker.
type ContainerLauncher interface {
	Launch(ctx context.Context, spec RunSpec, cfg ContainerConfig) (*LaunchResult, error)
	// Kill removes a container by ID (idempotent, best-effort).
	Kill(ctx context.Context, containerID string) error
}

// dockerCreateArgs derives the `docker create` argument list from the same
// flags `docker run` would use. `docker create` takes the same flags; only
// the leading "run" verb is rewritten to "create". `-i` must stay: the
// container's stdin behavior is set at create time, so dropping it leaves
// stdin closed and the sandbox reads EOF immediately (it fails with
// "decode run spec: EOF" instead of consuming the spec).
func dockerCreateArgs(spec RunSpec, cfg ContainerConfig) []string {
	args := dockerRunArgs(spec, cfg)
	out := []string{"create"}
	for _, a := range args[1:] { // skip the leading "run"
		out = append(out, a)
	}
	return out
}

// dockerLauncher is the production ContainerLauncher: it shells out to the
// docker binary. It creates the container with `docker create` (so the ID is
// captured) and starts it with `docker start -a -i`, then kills the container
// on Close. exec.CommandContext ties the start process's lifetime to ctx, so
// a cancelled (timed-out) ctx also tears down the CLI — the container itself
// is removed by Close.
type dockerLauncher struct {
	binary string
}

func newDockerLauncher(binary string) *dockerLauncher {
	if binary == "" {
		binary = "docker"
	}
	return &dockerLauncher{binary: binary}
}

// drainStderr logs each non-empty line of a container's stderr, so the
// operator sees the real failure (e.g. pi's error) in the serve log instead
// of an opaque "sidecar exited". It runs until stderr reaches EOF (the
// container exits and the pipe closes).
func drainStderr(r io.Reader, runID string, log func(format string, args ...any)) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		log("run %s (container stderr): %s", runID, line)
	}
}

func (d *dockerLauncher) Launch(ctx context.Context, spec RunSpec, cfg ContainerConfig) (*LaunchResult, error) {
	// 1. Create — capture the container ID from stdout ("<id>\n").
	createCmd := exec.CommandContext(ctx, d.binary, dockerCreateArgs(spec, cfg)...)
	var createStderr bytes.Buffer
	createCmd.Stderr = &createStderr
	out, err := createCmd.Output()
	if err != nil {
		msg := strings.TrimSpace(createStderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("docker create: %s", msg)
	}
	containerID := strings.TrimSpace(string(out))
	if containerID == "" {
		return nil, fmt.Errorf("docker create returned no container id")
	}

	// 2. Start — attach stdin (the RunSpec JSON, same as the old `docker run -i`),
	// stdout (the JSONL stream) and stderr (logged).
	startCmd := exec.CommandContext(ctx, d.binary, "start", "-a", "-i", containerID)

	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(spec); err != nil {
		_ = exec.Command(d.binary, "rm", "-f", containerID).Run()
		return nil, fmt.Errorf("encode run spec: %w", err)
	}
	startCmd.Stdin = &buf

	stdout, err := startCmd.StdoutPipe()
	if err != nil {
		_ = exec.Command(d.binary, "rm", "-f", containerID).Run()
		return nil, err
	}
	stderr, err := startCmd.StderrPipe()
	if err != nil {
		_ = stdout.Close()
		_ = exec.Command(d.binary, "rm", "-f", containerID).Run()
		return nil, err
	}
	if err := startCmd.Start(); err != nil {
		_ = stdout.Close()
		_ = stderr.Close()
		_ = exec.Command(d.binary, "rm", "-f", containerID).Run()
		return nil, fmt.Errorf("start %s: %w", d.binary, err)
	}
	go drainStderr(stderr, spec.Run.ID, logfErr)
	return &LaunchResult{
		Stdout:      stdout,
		ContainerID: containerID,
		Close: func() error {
			// rm -f is idempotent; --rm would normally do this, but the
			// container is stopped by ctx cancel separately, so remove it
			// explicitly here too.
			_ = exec.Command(d.binary, "rm", "-f", containerID).Run()
			return startCmd.Wait()
		},
	}, nil
}

// Kill removes a container by ID. It is best-effort: an already-removed or
// never-existing container is a no-op error and the caller ignores it.
func (d *dockerLauncher) Kill(ctx context.Context, containerID string) error {
	if containerID == "" {
		return nil
	}
	cmd := exec.CommandContext(ctx, d.binary, "rm", "-f", containerID)
	_ = cmd.Run()
	return nil
}

// consumeResult carries the outcome of consuming a container's event stream.
type consumeResult struct {
	final *Run // terminal run, if a finish record was emitted
	err   error
}

// consumeStreamFinal reads StreamRecords from r until EOF, dispatching events
// to onEvent and the terminal record to onFinish. It returns the terminal run
// (nil if the stream ended without one) and any decode error. It is a pure
// reader, kept separate from container lifecycle for testing.
func consumeStreamFinal(r io.Reader, onEvent func(*RunEvent), onFinish func(*Run)) consumeResult {
	dec := json.NewDecoder(r)
	var final *Run
	for {
		var rec StreamRecord
		if err := dec.Decode(&rec); err == io.EOF {
			return consumeResult{final: final}
		} else if err != nil {
			return consumeResult{final: final, err: err}
		}
		switch rec.Kind {
		case "event":
			if rec.Event != nil {
				onEvent(rec.Event)
			}
		case "finish":
			if rec.Run != nil {
				final = rec.Run
				onFinish(rec.Run)
			}
		}
	}
}

// runInContainer executes one run inside a container and records the outcome.
// It applies the operator's max_runtime as a hard timeout (the container is
// reaped when it fires), dispatches events to the store + SSE hub, and writes
// the terminal run. If the container exits without a terminal record (e.g. it
// was killed on timeout, or died on its own — both are marked accordingly.
// A container that dies before emitting a terminal record (e.g. reaped mid-run) is marked error, not timeout.
func (s *Server) runInContainer(ctx context.Context, r *Run, a *Operator) error {
	registry, err := s.store.ListProviders(ctx)
	if err != nil {
		s.ensureTerminal(r, StatusError, "load providers: "+err.Error())
		return err
	}
	spec := RunSpec{Operator: a, Run: r, Providers: providersForOperator(a, registry)}
	extraEnv, err := leastPrivilegeEnv(ctx, s.store, a, registry)
	if err != nil {
		s.ensureTerminal(r, StatusError, "resolve operator environment: "+err.Error())
		return err
	}
	cfg := ContainerConfig{
		Image:      s.opts.Image,
		Memory:     s.opts.Memory,
		CPU:        s.opts.CPU,
		Network:    s.opts.Network,
		DataDir:    "/perchline",
		PiBinary:   s.opts.PiBinary,
		DenoBinary: s.opts.DenoBinary,
		ExtraEnv:   extraEnv,
	}
	cfg.ExtraEnv = append(cfg.ExtraEnv, s.delegateEnv(a)...)
	if len(a.DelegateTargets) > 0 {
		cfg.AddHostGateway = true
	}

	runCtx := ctx
	if a.MaxRuntime != "" {
		if d, err := time.ParseDuration(a.MaxRuntime); err == nil {
			var cancel context.CancelFunc
			runCtx, cancel = context.WithTimeout(ctx, d)
			defer cancel()
		}
	}

	res, err := s.launcher.Launch(runCtx, spec, cfg)
	if err != nil {
		s.ensureTerminal(r, StatusError, "launch container: "+err.Error())
		return err
	}
	if res.ContainerID != "" {
		// Persist the container ID on the run so the reaper can find (and
		// kill) the container even if we die before the stream ends.
		r.ContainerID = res.ContainerID
		if err := s.store.SetContainerID(context.Background(), r.ID, res.ContainerID); err != nil {
			logfErr("run %s (container): persist container id: %v", r.ID, err)
		}
	}
	out := res.Stdout
	defer func() { _ = res.Close() }()

	resultCh := make(chan consumeResult, 1)
	go func() {
		resultCh <- consumeStreamFinal(out, s.persistEvent, s.persistFinish)
	}()

	select {
	case res := <-resultCh:
		if res.err != nil {
			s.ensureTerminal(r, StatusError, res.err.Error())
			return res.err
		}
		// Stream ended without a finish record. Distinguish the three
		// causes so we don't mislabel a dead container as a timeout:
		// if the deadline already fired it was a max_runtime timeout, let
		// the cancel path win, otherwise the container died on its own.
		if res.final == nil {
			switch {
			case runCtx.Err() == context.DeadlineExceeded:
				s.ensureTerminal(r, StatusTimeout, "max_runtime exceeded")
			case ctx.Err() == context.Canceled:
				s.ensureTerminal(r, StatusCancelled, "run stopped")
			default:
				s.ensureTerminal(r, StatusError, "container exited without a terminal event")
			}
		}
	case <-runCtx.Done():
		// Timeout/cancel: the launcher reaps the container; drain the stream
		// result and mark the run timed out if it never finished.
		res := <-resultCh
		if res.err == nil && res.final == nil {
			if ctx.Err() == context.Canceled {
				s.ensureTerminal(r, StatusCancelled, "run stopped")
			} else {
				s.ensureTerminal(r, StatusTimeout, "max_runtime exceeded")
			}
		}
	}
	return nil
}

// persistEvent records a stream event to the store and fans it out over SSE.
func (s *Server) persistEvent(ev *RunEvent) {
	_ = s.store.AppendEvent(context.Background(), ev)
	if s.hub != nil {
		s.hub.notify(ev.RunID, *ev)
	}
}

// persistFinish writes the terminal run back to the store.
func (s *Server) persistFinish(r *Run) { _ = s.store.UpdateRun(context.Background(), r) }

// ensureTerminal records a terminal status on r only if it is not already
// terminal (so a finish record's status is never overwritten).
func (s *Server) ensureTerminal(r *Run, status, errMsg string) {
	if IsTerminalStatus(r.Status) {
		return
	}
	now := time.Now().UTC()
	r.Status, r.Error = status, errMsg
	r.EndedAt = &now
	if r.StartedAt != nil {
		r.DurationMs = now.Sub(*r.StartedAt).Milliseconds()
	}
	_ = s.store.UpdateRun(context.Background(), r)
}

// leastPrivilegeEnv returns the ["KEY=value"] entries the container needs:
// the API key for the operator's declared provider (resolved from the shared
// secret store — the environment-seeded value or a manual override) plus any
// env vars the operator declares in Permissions.Env (same source, default-deny).
// Nothing else leaks in. An absent secret simply contributes no entry; a
// failed query or an undecryptable ciphertext is a genuine infrastructure
// failure and propagates as an ordinary error, never as an absent secret.
func leastPrivilegeEnv(ctx context.Context, store SecretStore, a *Operator, registry map[string]CustomProvider) ([]string, error) {
	var env []string
	if name, ok := providerEnv(a); ok {
		v, found, err := store.ResolveSecret(ctx, name)
		if err != nil {
			return nil, err
		}
		if found && v != "" {
			env = append(env, name+"="+v)
		}
	}
	// Custom-provider api keys (resolved from the shared store). These carry no
	// other secrets; models.json references them as "$<NAME>".
	custom, err := CustomProviderEnv(ctx, store, registry, resolveCustomProvider(a))
	if err != nil {
		return nil, err
	}
	env = append(env, custom...)
	for _, name := range a.Permissions.Env {
		v, found, err := store.ResolveSecret(ctx, name)
		if err != nil {
			return nil, err
		}
		if found && v != "" {
			env = append(env, name+"="+v)
		}
	}
	return env, nil
}

// delegateEnv returns the ["KEY=value"] entries a delegating container needs:
// the Perchline API base URL (host.docker.internal:<port>) and the operator's target
// whitelist. Non-delegating operators get nothing.
func (s *Server) delegateEnv(a *Operator) []string {
	if len(a.DelegateTargets) == 0 {
		return nil
	}
	return []string{
		"PERCHLINE_BASE_URL=" + s.baseURL,
		"PERCHLINE_DELEGATE_TARGETS=" + strings.Join(a.DelegateTargets, ","),
	}
}

// providerEnvForModel returns the API-key env var implied by a model string
// (e.g. "anthropic/claude-..." -> "ANTHROPIC_API_KEY"), or ("", false).
func providerEnvForModel(model string) (string, bool) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(model)), "/")
	if len(parts) == 0 || parts[0] == "" {
		return "", false
	}
	return ProviderEnvVar(parts[0])
}
