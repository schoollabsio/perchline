package perchline

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/schoollabsio/perchline/piadapter"
)

// executorStore is the slice of the persistence surface the executor touches.
// It names the four methods this file (and the helpers it hands the store to)
// call: the provider registry it loads at launch, the run writes that record
// an invocation, and the secret lookup that resolves provider and operator API
// keys. Everything else in the persistence surface is unreachable from here.
// A Store satisfies it, as does any narrower type declaring the same four
// methods, and store may be nil (the container runner's sandbox path, where
// only drive runs).
type executorStore interface {
	// ListProviders returns the shared provider registry, loaded at launch time.
	ListProviders(ctx context.Context) (map[string]CustomProvider, error)
	// AppendEvent records one event on the run's stream.
	AppendEvent(ctx context.Context, e *RunEvent) error
	// UpdateRun writes the run's finished record back.
	UpdateRun(ctx context.Context, r *Run) error
	// ResolveSecret returns the effective value for a name — the manual
	// override if set, otherwise the environment-seeded value.
	ResolveSecret(ctx context.Context, name string) (string, bool)
}

// executor runs a single operator against pi. It owns workspace prep, pi
// config/env building, spawn, event collection, and run recording.
type executor struct {
	dataDir    string
	store      executorStore
	piBinary   string
	denoBinary string
	hub        *eventHub
	// pi starts the pi sidecar. It is never nil: the wiring layer resolves it to
	// the production (piadapter-backed) launcher when none was injected.
	pi PiLauncher
	// baseURL is the Perchline server URL the delegate extension must reach (e.g.
	// "http://127.0.0.1:8080" in-process, "http://host.docker.internal:8080" in
	// container mode). Empty means "not set" — the extension stays inert.
	baseURL string
}

// extensionFile is the .pi/extensions/ file to load for this operator:
// delegate.ts when the operator may delegate, deno_run.ts otherwise.
func (a *Operator) extensionFile() string {
	if len(a.DelegateTargets) > 0 {
		return "delegate.ts"
	}
	return "deno_run.ts"
}

// extensionSource is the embedded source for the operator's chosen extension.
func (a *Operator) extensionSource() string {
	if len(a.DelegateTargets) > 0 {
		return delegateTS
	}
	return denoRunTS
}

// executeOperatorRun runs one already-reserved operator invocation end-to-end and
// records the outcome on r: each event is persisted to the store and fanned
// out over the SSE hub, and the final run is written back. It delegates the
// pi-driving to drive, supplying store+hub sinks.
func (e *executor) executeOperatorRun(ctx context.Context, r *Run, a *Operator) {
	// Load the shared provider registry at launch time so CRUD changes apply
	// immediately to every run.
	registry, err := e.store.ListProviders(ctx)
	if err != nil {
		e.logError("load providers: %v", err)
		return
	}
	e.drive(ctx, a, r, registry,
		func(ev *RunEvent) {
			_ = e.store.AppendEvent(ctx, ev)
			if e.hub != nil {
				e.hub.notify(ev.RunID, *ev)
			}
		},
		func(fr *Run) { _ = e.store.UpdateRun(ctx, fr) },
	)
}

// drive runs one operator invocation against pi end-to-end. It prepares the
// workspace, spawns pi, sends the task, and reports each event through emit
// and the terminal result through finish. It performs no persistence itself:
// callers supply store+hub+SSE behavior (executeOperatorRun) or a JSONL stream
// (the container runner, via RunOperator). settle runs exactly once.
func (e *executor) drive(ctx context.Context, a *Operator, r *Run, providers map[string]CustomProvider,
	emit func(*RunEvent), finish func(*Run)) {

	if a.MaxRuntime != "" {
		if d, err := time.ParseDuration(a.MaxRuntime); err == nil {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, d)
			defer cancel()
		}
	}

	settle := func(status, output, errMsg string, in, out int, cost float64) {
		now := time.Now().UTC()
		r.Status, r.Output, r.Error = status, output, errMsg
		r.TokensIn, r.TokensOut = in, out
		r.CostUSD = cost
		r.EndedAt = &now
		if r.StartedAt != nil {
			r.DurationMs = now.Sub(*r.StartedAt).Milliseconds()
		}
		finish(r)
	}

	// Prepare workspace + pi config.
	if err := e.prepareOperator(a, providers); err != nil {
		settle(StatusError, "", err.Error(), 0, 0, 0)
		e.logError("prepare %s: %v", a.ID, err)
		return
	}

	session, err := e.spawnPi(ctx, a, providers)
	if err != nil {
		settle(StatusError, "", fmt.Sprintf("spawn pi: %v", err), 0, 0, 0)
		e.logError("spawn %s: %v", a.ID, err)
		return
	}
	defer func() { _ = session.Kill() }()
	// Kill pi as soon as the run is cancelled (StopRun) so the event loop unblocks.
	stopKill := make(chan struct{})
	defer close(stopKill)
	go func() {
		select {
		case <-ctx.Done():
			_ = session.Kill()
		case <-stopKill:
		}
	}()

	resp, err := session.SendPrompt(ctx, piadapter.Prompt{
		Message: firstNonEmpty(strings.TrimSpace(r.Input), a.Prompt),
	})
	if err != nil {
		if ctx.Err() == context.Canceled {
			settle(StatusCancelled, "", "run stopped", 0, 0, 0)
			e.logError("stop %s: %v", a.ID, err)
			return
		}
		settle(StatusError, "", fmt.Sprintf("send prompt: %v", err), 0, 0, 0)
		e.logError("send %s: %v", a.ID, err)
		return
	}
	if !resp.Success {
		settle(StatusError, "", firstNonEmpty(resp.Err, "pi rejected task"), 0, 0, 0)
		e.logError("pi rejected task for %s: %s", a.ID, resp.Err)
		return
	}

	// Collect events until pi settles (agent_settled) or exits. pi streams
	// message_update deltas (text/toolcall), tool_execution_* events, and
	// auto_retry_end; agent_settled is the terminal signal.
	var (
		textOut       strings.Builder
		finalText     string
		usageIn       int
		usageOut      int
		providerError bool
		settled       bool
		usageCost     float64
	)

	for ev := range session.Events() {
		switch ev.Type {
		case piadapter.EventMessageUpdate:
			var mu struct {
				Usage struct {
					Input  int `json:"input"`
					Output int `json:"output"`
					Cost   struct {
						Total float64 `json:"total"`
					} `json:"cost"`
				} `json:"usage"`
				Assistant struct {
					Type     string          `json:"type"`
					Delta    string          `json:"delta"`
					Content  string          `json:"content"`
					ToolCall json.RawMessage `json:"toolCall"`
				} `json:"assistantMessageEvent"`
			}
			_ = json.Unmarshal(ev.Raw, &mu)
			if mu.Usage.Input != 0 || mu.Usage.Output != 0 || mu.Usage.Cost.Total != 0 {
				usageIn, usageOut = mu.Usage.Input, mu.Usage.Output
				usageCost = mu.Usage.Cost.Total
			}
			switch mu.Assistant.Type {
			case "text_delta":
				textOut.WriteString(mu.Assistant.Delta)
				emit(&RunEvent{RunID: r.ID, Type: EventText, Data: string(ev.Raw)})
			case "text_end":
				textOut.WriteString(mu.Assistant.Content)
			case "toolcall_end":
				if len(mu.Assistant.ToolCall) > 0 {
					data, err := json.Marshal(map[string]any{"toolCall": json.RawMessage(mu.Assistant.ToolCall)})
					if err == nil {
						emit(&RunEvent{RunID: r.ID, Type: EventToolCall, Data: string(data)})
					}
				}
			}
		case piadapter.EventMessageEnd:
			if t := extractMessageText(ev.Raw); t != "" {
				finalText = t
			}
		case piadapter.EventToolExecEnd:
			emit(&RunEvent{RunID: r.ID, Type: EventToolResult, Data: string(ev.Raw)})
		case piadapter.EventAutoRetryEnd:
			var ar struct {
				Success bool `json:"success"`
			}
			if _ = json.Unmarshal(ev.Raw, &ar); !ar.Success {
				providerError = true
			}
		case piadapter.EventAgentSettled:
			settled = true
			emit(&RunEvent{RunID: r.ID, Type: EventComplete, Data: string(ev.Raw)})
		}
		if settled {
			break
		}
	}

	// Determine final status. settle runs exactly once.
	output := firstNonEmpty(finalText, textOut.String())
	switch {
	case ctx.Err() == context.Canceled:
		settle(StatusCancelled, output, "run stopped", usageIn, usageOut, usageCost)
	case ctx.Err() == context.DeadlineExceeded:
		settle(StatusTimeout, output, "max_runtime exceeded", usageIn, usageOut, usageCost)
	case settled && providerError:
		settle(StatusError, output, "provider request failed after retries", usageIn, usageOut, usageCost)
	case settled:
		settle(StatusOK, output, "", usageIn, usageOut, usageCost)
	default:
		// pi exited without agent_settled; reap to learn its status.
		exitErr := session.Wait()
		if exitErr != nil {
			settle(StatusError, output, fmt.Sprintf("pi exited: %v", exitErr), usageIn, usageOut, usageCost)
		} else {
			settle(StatusOK, output, "", usageIn, usageOut, usageCost)
		}
	}

	_ = session.Close()
	_ = session.Wait() // reap (idempotent)
}

// prepareOperator ensures the operator's on-disk layout exists and writes its pi
// config and the deno_run.ts extension into .pi/.
func (e *executor) prepareOperator(a *Operator, providers map[string]CustomProvider) error {
	dir := OperatorDir(e.dataDir, a.ID)
	for _, sub := range []string{"workspace", "out", filepath.Join(".pi", "extensions"), filepath.Join(".pi", "agent")} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return err
		}
	}
	// Write the extension.
	extPath := filepath.Join(dir, ".pi", "extensions", a.extensionFile())
	if err := os.WriteFile(extPath, []byte(a.extensionSource()), 0o644); err != nil {
		return err
	}
	// Write pi config.
	cfg := piConfig{
		Model:      a.Model,
		ModelOpts:  a.ModelOpts,
		System:     operatorSystemPrompt(a),
		Extensions: []string{a.extensionFile()},
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, ".pi", "config.json"), b, 0o644); err != nil {
		return err
	}
	// Write pi's models.json when the operator carries a custom provider. This
	// file carries no secrets — apiKey is the "$<ENV_VAR>" reference pi
	// resolves from its own environment at request time.
	customProvider := resolveCustomProvider(a)
	if customProvider != "" {
		modelsJSON, err := ModelsJSON(providers, customProvider)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, ".pi", "agent", "models.json"), modelsJSON, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// spawnPi builds the launch env and starts pi. It returns the session that
// drives the sidecar, so the caller never sees the process itself.
func (e *executor) spawnPi(ctx context.Context, a *Operator, providers map[string]CustomProvider) (PiSession, error) {
	dir := OperatorDir(e.dataDir, a.ID)
	extPath := filepath.Join(dir, ".pi", "extensions", a.extensionFile())

	allowFlags := a.Permissions.DenoFlags(dir)
	imports := a.Imports
	if imports == nil {
		imports = map[string]string{}
	}

	env := DenoEnvArgs(allowFlags, imports, e.denoBinary)
	env = append(env, e.operatorEnv(ctx, a)...)
	env = append(env, e.providerKeys(ctx)...)
	env = append(env, CustomProviderEnv(ctx, e.store, providers, resolveCustomProvider(a))...)
	// pi reads its agent dir (where models.json lives) from PI_CODING_AGENT_DIR.
	env = append(env, "PI_CODING_AGENT_DIR="+filepath.Join(dir, ".pi", "agent"))
	// Delegate operators get the server base URL + whitelist so the delegate
	// extension can call /v2/operators/{id}/delegate. In container mode these
	// come from the container env (docker -e), so nothing to set here.
	if len(a.DelegateTargets) > 0 && e.baseURL != "" {
		env = append(env, "PERCHLINE_BASE_URL="+e.baseURL)
		env = append(env, "PERCHLINE_DELEGATE_TARGETS="+strings.Join(a.DelegateTargets, ","))
	}

	// Resolve the provider explicitly so pi routes to the right backend.
	provider := resolveProviderForOperator(a.Provider, a.Model)

	return e.pi.Start(piadapter.LaunchConfig{
		Binary:       e.piBinary,
		Dir:          filepath.Join(dir, "workspace"),
		Extension:    extPath,
		SessionDir:   filepath.Join(dir, ".pi"),
		Provider:     provider,
		Model:        a.Model,
		SystemPrompt: operatorSystemPrompt(a),
		Env:          env,
	})
}

// operatorEnv passes through the operator's allowed env vars, resolved from the
// shared secret store (default-deny: only vars listed in Permissions.Env).
func (e *executor) operatorEnv(ctx context.Context, a *Operator) []string {
	var out []string
	for _, name := range a.Permissions.Env {
		if v, ok := resolveSecretValue(ctx, e.store, name); ok && v != "" {
			out = append(out, name+"="+v)
		}
	}
	return out
}

// providerKeys passes through known LLM provider keys that are present in
// the shared secret store (environment-seeded or a manual override). These
// are read by pi (not the Deno sandbox), so they are not gated by
// Permissions.Env.
func (e *executor) providerKeys(ctx context.Context) []string {
	var out []string
	for _, name := range standardSecretEnvVars {
		if v, ok := resolveSecretValue(ctx, e.store, name); ok && v != "" {
			out = append(out, name+"="+v)
		}
	}
	return out
}

func (e *executor) finish(r *Run, status, output, errMsg, model string, in, out int, cost float64) {
	now := time.Now().UTC()
	r.Status = status
	r.Output = output
	r.Error = errMsg
	r.TokensIn = in
	r.TokensOut = out
	r.CostUSD = cost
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

// piConfig is the subset of pi's config Perchline writes per operator.
type piConfig struct {
	Model      string    `json:"model,omitempty"`
	ModelOpts  ModelOpts `json:"model_opts,omitempty"`
	System     string    `json:"system,omitempty"`
	Extensions []string  `json:"extensions"`
}

// DenoEnvArgs builds the PERCHLINE_* env vars the deno_run.ts extension reads.
func DenoEnvArgs(allowFlags []string, imports map[string]string, denoBinary string) []string {
	env := []string{}
	if len(allowFlags) > 0 {
		env = append(env, "PERCHLINE_DENO_FLAGS="+strings.Join(allowFlags, " "))
	}
	if len(imports) > 0 {
		parts := make([]string, 0, len(imports))
		for k, v := range imports {
			parts = append(parts, k+"="+v)
		}
		env = append(env, "PERCHLINE_IMPORTS="+strings.Join(parts, ","))
	}
	if denoBinary != "" {
		env = append(env, "PERCHLINE_DENO_BINARY="+denoBinary)
	}
	env = append(env, "PERCHLINE_DENO_TIMEOUT_MS=60000")
	return env
}

// --- event extraction helpers ---

// operatorSystemPrompt combines the operator's instruction prompt with any
// additional model_opts.system into pi's single system prompt.
func operatorSystemPrompt(a *Operator) string {
	var sb strings.Builder
	if p := strings.TrimSpace(a.Prompt); p != "" {
		sb.WriteString(p)
	}
	if s := strings.TrimSpace(a.ModelOpts.System); s != "" {
		if sb.Len() > 0 {
			sb.WriteString("\n\n")
		}
		sb.WriteString(s)
	}
	return strings.TrimSpace(sb.String())
}

// extractMessageText returns the assistant text content of a message_end
// event (pi agent-message content blocks).
func extractMessageText(raw json.RawMessage) string {
	var m struct {
		Message struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	var sb strings.Builder
	for _, b := range m.Message.Content {
		if b.Type == "text" {
			sb.WriteString(b.Text)
		}
	}
	return strings.TrimSpace(sb.String())
}
