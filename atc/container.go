package atc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ContainerConfig describes how one run is executed inside a container. Only
// Image is required; the resource flags and env are optional. Env is
// deliberately minimal: ATC supplies only the agent's provider key (see
// runInContainer), never the host environment — this is the least-privilege
// boundary.
type ContainerConfig struct {
	Image      string   // base image (required)
	Memory     string   // --memory (e.g. "512m")
	CPU        string   // --cpus (e.g. "1.0")
	Network    string   // --network
	DataDir    string   // ATC_SANDBOX_DATA_DIR inside the container (optional)
	PiBinary   string   // ATC_SANDBOX_PI
	DenoBinary string   // ATC_SANDBOX_DENO
	ExtraEnv   []string // extra -e KEY=VALUE (ATC adds the provider key)
	// AddHostGateway adds `--add-host host.docker.internal:host-gateway` so a
	// delegating container can reach the ATC API on the host.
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
		// (/atc) and a world-writable /tmp. Both are tmpfs, so they are fresh
		// per run (ephemeral containers).
		"--tmpfs", "/atc:mode=1777",
		"--tmpfs", "/tmp:mode=1777",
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
		args = append(args, "-e", "ATC_SANDBOX_DATA_DIR="+cfg.DataDir)
	}
	if cfg.PiBinary != "" {
		args = append(args, "-e", "ATC_SANDBOX_PI="+cfg.PiBinary)
	}
	if cfg.DenoBinary != "" {
		args = append(args, "-e", "ATC_SANDBOX_DENO="+cfg.DenoBinary)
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

// ContainerLauncher executes one run in a container and returns its stdout
// (the JSONL event stream) plus a closer that stops and reaps the container.
// Container stderr is logged line-by-line (prefixed with the run ID) so
// failures are diagnosable in the serve log; it is intentionally not part of
// the JSONL stream, which stays a machine-readable event log.
// It is an interface so tests can inject a fake without Docker.
type ContainerLauncher interface {
	Launch(ctx context.Context, spec RunSpec, cfg ContainerConfig) (stdout io.Reader, close func() error, err error)
}

// dockerLauncher is the production ContainerLauncher: it shells out to the
// docker binary. exec.CommandContext ties the container's lifetime to ctx, so
// a cancelled (timed-out) ctx reaps the container.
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

func (d *dockerLauncher) Launch(ctx context.Context, spec RunSpec, cfg ContainerConfig) (io.Reader, func() error, error) {

	cmd := exec.CommandContext(ctx, d.binary, dockerRunArgs(spec, cfg)...)

	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(spec); err != nil {
		return nil, nil, fmt.Errorf("encode run spec: %w", err)
	}

	cmd.Stdin = &buf

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdout.Close()
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdout.Close()
		_ = stderr.Close()
		return nil, nil, fmt.Errorf("start %s: %w", d.binary, err)
	}
	go drainStderr(stderr, spec.Run.ID, logfErr)
	return stdout, func() error {
		_ = cmd.Process.Kill()
		return cmd.Wait()
	}, nil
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
// It applies the agent's max_runtime as a hard timeout (the container is
// reaped when it fires), dispatches events to the store + SSE hub, and writes
// the terminal run. If the container exits without a terminal record (e.g. it
// was killed on timeout, or died on its own — both are marked accordingly.
// A container that dies before emitting a terminal record (e.g. reaped mid-run) is marked error, not timeout.
func (s *Server) runInContainer(ctx context.Context, r *Run, a *Agent) error {
	registry, err := s.store.ListProviders(ctx)
	if err != nil {
		s.ensureTerminal(r, StatusError, "load providers: "+err.Error())
		return err
	}
	spec := RunSpec{Agent: a, Run: r, Providers: providersForAgent(a, registry)}
	cfg := ContainerConfig{
		Image:      s.opts.Image,
		Memory:     s.opts.Memory,
		CPU:        s.opts.CPU,
		Network:    s.opts.Network,
		DataDir:    "/atc",
		PiBinary:   s.opts.PiBinary,
		DenoBinary: s.opts.DenoBinary,
		ExtraEnv:   leastPrivilegeEnv(a, registry),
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

	out, close, err := s.launcher.Launch(runCtx, spec, cfg)
	if err != nil {
		s.ensureTerminal(r, StatusError, "launch container: "+err.Error())
		return err
	}
	defer func() { _ = close() }()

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
	switch r.Status {
	case StatusOK, StatusError, StatusTimeout, StatusMaxRounds, StatusCancelled:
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
// the API key for the agent's declared provider (from ATC's own environment)
// plus any env vars the agent declares in Permissions.Env (also resolved from
// ATC's own environment, default-deny). Nothing else leaks in.
func leastPrivilegeEnv(a *Agent, registry map[string]CustomProvider) []string {
	var env []string
	if name, ok := providerEnv(a); ok {
		if key := os.Getenv(name); key != "" {
			env = append(env, name+"="+key)
		}
	}
	// Custom-provider api keys (from ATC's own environment). These carry no
	// other secrets; models.json references them as "$<NAME>".
	env = append(env, CustomProviderEnv(registry, resolveCustomProvider(a))...)
	for _, name := range a.Permissions.Env {
		if v := os.Getenv(name); v != "" {
			env = append(env, name+"="+v)
		}
	}
	return env
}

// delegateEnv returns the ["KEY=value"] entries a delegating container needs:
// the ATC API base URL (host.docker.internal:<port>) and the agent's target
// whitelist. Non-delegating agents get nothing.
func (s *Server) delegateEnv(a *Agent) []string {
	if len(a.DelegateTargets) == 0 {
		return nil
	}
	return []string{
		"ATC_BASE_URL=" + s.baseURL,
		"ATC_DELEGATE_TARGETS=" + strings.Join(a.DelegateTargets, ","),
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
