package atc

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/schoollabsio/atc/piadapter"
)

// executor runs a single agent against pi. It owns workspace prep, pi
// config/env building, spawn, event collection, and run recording.
type executor struct {
	dataDir    string
	store      Store
	piBinary   string
	denoBinary string
	hub        *eventHub
}

// executeAgentRun runs one already-reserved agent invocation end-to-end and
// records the outcome on r: each event is persisted to the store and fanned
// out over the SSE hub, and the final run is written back. It delegates the
// pi-driving to drive, supplying store+hub sinks.
func (e *executor) executeAgentRun(ctx context.Context, r *Run, a *Agent) {
	e.drive(ctx, a, r,
		func(ev *RunEvent) {
			_ = e.store.AppendEvent(ctx, ev)
			if e.hub != nil {
				e.hub.notify(ev.RunID, *ev)
			}
		},
		func(fr *Run) { _ = e.store.UpdateRun(ctx, fr) },
	)
}

// drive runs one agent invocation against pi end-to-end. It prepares the
// workspace, spawns pi, sends the task, and reports each event through emit
// and the terminal result through finish. It performs no persistence itself:
// callers supply store+hub+SSE behavior (executeAgentRun) or a JSONL stream
// (the container runner, via RunAgent). settle runs exactly once.
func (e *executor) drive(ctx context.Context, a *Agent, r *Run,
	emit func(*RunEvent), finish func(*Run)) {

	if a.MaxRuntime != "" {
		if d, err := time.ParseDuration(a.MaxRuntime); err == nil {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, d)
			defer cancel()
		}
	}

	settle := func(status, output, errMsg string, in, out int) {
		now := time.Now().UTC()
		r.Status, r.Output, r.Error = status, output, errMsg
		r.TokensIn, r.TokensOut = in, out
		r.CostUSD = estimateCost(a.Model, in, out)
		r.EndedAt = &now
		if r.StartedAt != nil {
			r.DurationMs = now.Sub(*r.StartedAt).Milliseconds()
		}
		finish(r)
	}

	// Prepare workspace + pi config.
	if err := e.prepareAgent(a); err != nil {
		settle(StatusError, "", err.Error(), 0, 0)
		e.logError("prepare %s: %v", a.ID, err)
		return
	}

	client, cmd, err := e.spawnPi(a)
	if err != nil {
		settle(StatusError, "", fmt.Sprintf("spawn pi: %v", err), 0, 0)
		e.logError("spawn %s: %v", a.ID, err)
		return
	}
	defer func() { _ = cmd.Process.Kill() }()

	resp, err := client.SendTask(ctx, piadapter.Task{
		Content:   a.Prompt,
		Input:     r.Input,
		MaxRounds: a.MaxRounds,
	})
	if err != nil {
		settle(StatusError, "", fmt.Sprintf("send task: %v", err), 0, 0)
		e.logError("send %s: %v", a.ID, err)
		return
	}
	if !resp.Success {
		settle(StatusError, "", firstNonEmpty(resp.Err, "pi rejected task"), 0, 0)
		e.logError("pi rejected task for %s: %s", a.ID, resp.Err)
		return
	}

	// Collect events until a terminal event or ctx cancellation.
	var textOut strings.Builder
	var completeOut string
	var errOut, errMsg string
	var tokensIn, tokensOut int
	done := false
	for ev := range client.Events() {
		switch ev.Type {
		case piadapter.EventText:
			textOut.WriteString(extractText(ev.Raw))
			emit(&RunEvent{RunID: r.ID, Type: EventText, Data: string(ev.Raw)})
		case piadapter.EventToolCall:
			emit(&RunEvent{RunID: r.ID, Type: EventToolCall, Data: string(ev.Raw)})
		case piadapter.EventToolResult:
			emit(&RunEvent{RunID: r.ID, Type: EventToolResult, Data: string(ev.Raw)})
		case piadapter.EventComplete:
			emit(&RunEvent{RunID: r.ID, Type: EventComplete, Data: string(ev.Raw)})
			completeOut = extractOutput(ev.Raw)
			tokensIn, tokensOut = extractUsage(ev.Raw)
			done = true
		case piadapter.EventError:
			emit(&RunEvent{RunID: r.ID, Type: EventError, Data: string(ev.Raw)})
			errOut = firstNonEmpty(completeOut, textOut.String())
			errMsg = extractError(ev.Raw)
			done = true
		}
		if done {
			break
		}
	}

	// Determine final status. settle runs exactly once.
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		settle(StatusTimeout, firstNonEmpty(completeOut, textOut.String()), "max_runtime exceeded", tokensIn, tokensOut)
	case done && errMsg != "":
		settle(StatusError, errOut, errMsg, tokensIn, tokensOut)
	case done:
		settle(StatusOK, firstNonEmpty(completeOut, textOut.String()), "", tokensIn, tokensOut)
	default:
		// pi exited without a terminal event; reap to learn its status.
		exitErr := client.Wait()
		if exitErr != nil {
			settle(StatusError, firstNonEmpty(completeOut, textOut.String()), fmt.Sprintf("pi exited: %v", exitErr), tokensIn, tokensOut)
		} else {
			settle(StatusOK, firstNonEmpty(completeOut, textOut.String()), "", tokensIn, tokensOut)
		}
	}

	_ = client.Close()
	_ = client.Wait() // reap (idempotent)
}

// prepareAgent ensures the agent's on-disk layout exists and writes its pi
// config and the deno_run.ts extension into .pi/.
func (e *executor) prepareAgent(a *Agent) error {
	dir := AgentDir(e.dataDir, a.ID)
	for _, sub := range []string{"workspace", "out", filepath.Join(".pi", "extensions")} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return err
		}
	}
	// Write the extension.
	extPath := filepath.Join(dir, ".pi", "extensions", "deno_run.ts")
	if err := os.WriteFile(extPath, []byte(denoRunTS), 0o644); err != nil {
		return err
	}
	// Write pi config.
	cfg := piConfig{
		Model:      a.Model,
		ModelOpts:  a.ModelOpts,
		System:     a.ModelOpts.System,
		Extensions: []string{"deno_run.ts"},
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, ".pi", "config.json"), b, 0o644); err != nil {
		return err
	}
	return nil
}

// spawnPi builds the launch env and starts pi.
func (e *executor) spawnPi(a *Agent) (*piadapter.Client, *exec.Cmd, error) {
	dir := AgentDir(e.dataDir, a.ID)
	extPath := filepath.Join(dir, ".pi", "extensions", "deno_run.ts")

	allowFlags := a.Permissions.DenoFlags(dir)
	imports := a.Imports
	if imports == nil {
		imports = map[string]string{}
	}

	env := DenoEnvArgs(allowFlags, imports, e.denoBinary)
	env = append(env, e.agentEnv(a)...)
	env = append(env, e.providerKeys()...)

	cfg := piadapter.LaunchConfig{
		Binary:     e.piBinary,
		Dir:        filepath.Join(dir, "workspace"),
		Extension:  extPath,
		SessionDir: filepath.Join(dir, ".pi"),
		Env:        env,
	}
	return piadapter.StartProcess(cfg)
}

// agentEnv passes through the agent's allowed env vars from ATC's own
// environment (default-deny: only vars listed in Permissions.Env).
func (e *executor) agentEnv(a *Agent) []string {
	var out []string
	for _, name := range a.Permissions.Env {
		if v := os.Getenv(name); v != "" {
			out = append(out, name+"="+v)
		}
	}
	return out
}

// providerKeys passes through known LLM provider keys that are present in
// ATC's environment. These are read by pi (not the Deno sandbox), so they
// are not gated by Permissions.Env.
func (e *executor) providerKeys() []string {
	var out []string
	for _, name := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "OPENROUTER_API_KEY"} {
		if v := os.Getenv(name); v != "" {
			out = append(out, name+"="+v)
		}
	}
	return out
}

func (e *executor) finish(r *Run, status, output, errMsg, model string, in, out int) {
	now := time.Now().UTC()
	r.Status = status
	r.Output = output
	r.Error = errMsg
	r.TokensIn = in
	r.TokensOut = out
	r.CostUSD = estimateCost(model, in, out)
	r.EndedAt = &now
	if r.StartedAt != nil {
		r.DurationMs = now.Sub(*r.StartedAt).Milliseconds()
	}
	_ = e.store.UpdateRun(context.Background(), r)
}

func (e *executor) logError(format string, args ...any) {
	if logfErr != nil {
		logfErr(format, args...)
	}
}

// piConfig is the subset of pi's config ATC writes per agent.
type piConfig struct {
	Model      string    `json:"model,omitempty"`
	ModelOpts  ModelOpts `json:"model_opts,omitempty"`
	System     string    `json:"system,omitempty"`
	Extensions []string  `json:"extensions"`
}

// DenoEnvArgs builds the ATC_* env vars the deno_run.ts extension reads.
func DenoEnvArgs(allowFlags []string, imports map[string]string, denoBinary string) []string {
	env := []string{}
	if len(allowFlags) > 0 {
		env = append(env, "ATC_DENO_FLAGS="+strings.Join(allowFlags, " "))
	}
	if len(imports) > 0 {
		parts := make([]string, 0, len(imports))
		for k, v := range imports {
			parts = append(parts, k+"="+v)
		}
		env = append(env, "ATC_IMPORTS="+strings.Join(parts, ","))
	}
	if denoBinary != "" {
		env = append(env, "ATC_DENO_BINARY="+denoBinary)
	}
	env = append(env, "ATC_DENO_TIMEOUT_MS=60000")
	return env
}

// --- event extraction helpers ---

func extractText(raw json.RawMessage) string {
	var m struct {
		Text  string `json:"text"`
		Delta string `json:"delta"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	if m.Text != "" {
		return m.Text
	}
	return m.Delta
}

func extractOutput(raw json.RawMessage) string {
	var m struct {
		Output string `json:"output"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	return m.Output
}

func extractError(raw json.RawMessage) string {
	var m struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return "error"
	}
	return firstNonEmpty(m.Error, m.Message, "tool error")
}

func extractUsage(raw json.RawMessage) (int, int) {
	var m struct {
		Usage struct {
			Input  int `json:"input"`
			Output int `json:"output"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return 0, 0
	}
	return m.Usage.Input, m.Usage.Output
}
