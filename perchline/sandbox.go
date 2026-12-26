package perchline

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// RunSpec is the full description of one operator invocation, serialized to the
// container runner on stdin. It is the transport contract between Perchline (the
// control plane) and the sandbox runner (the execution plane): it carries the
// resolved operator and the run metadata the runner needs to drive pi. It holds
// no secrets; provider keys are passed to the container as environment
// variables by Perchline.
type RunSpec struct {
	Operator *Operator `json:"operator"`
	Run      *Run      `json:"run"`
	// Providers carries the registry entries the operator resolves to (almost
	// always one). It is the snapshot of custom providers this run needs —
	// no secrets (api keys travel as env vars, not in the spec).
	Providers map[string]CustomProvider `json:"providers,omitempty"`
}

// StreamRecord is one line of the container's stdout event stream (JSONL). The
// Kind field dispatches to either a run event or the terminal run record.
type StreamRecord struct {
	Kind  string    `json:"kind"` // "event" | "finish"
	Event *RunEvent `json:"event,omitempty"`
	Run   *Run      `json:"run,omitempty"`
}

// RunOperator drives one operator invocation against pi and reports each event and
// the terminal result through emit and finish. It performs no persistence, so
// it needs no store or hub; it is the entry point for the container runner
// (cmd/sandbox), which streams events to stdout. dataDir is where the runner
// writes the per-operator workspace and pi config inside the container. It
// returns the terminal run (also delivered via finish).
func RunOperator(ctx context.Context, dataDir, piBinary, denoBinary string, a *Operator, r *Run,
	providers map[string]CustomProvider,
	emit func(*RunEvent), finish func(*Run)) *Run {
	var final *Run
	e := &executor{dataDir: dataDir, piBinary: piBinary, denoBinary: denoBinary}
	e.drive(ctx, a, r, providers,
		emit,
		func(fr *Run) { final = fr; finish(fr) },
	)
	return final
}

// RunStream reads a RunSpec from in, drives the invocation, and writes each
// event and the terminal record to out as framed JSONL StreamRecords. It is
// the container entry point (cmd/sandbox calls it with os.Stdin/os.Stdout).
func RunStream(ctx context.Context, in io.Reader, out io.Writer, dataDir, piBinary, denoBinary string) error {
	dec := json.NewDecoder(bufio.NewReader(in))
	var spec RunSpec
	if err := dec.Decode(&spec); err != nil {
		return fmt.Errorf("decode run spec: %w", err)
	}
	if spec.Run == nil || spec.Operator == nil {
		return fmt.Errorf("run spec requires both run and operator")
	}
	w := json.NewEncoder(out)
	emit := func(ev *RunEvent) { _ = w.Encode(StreamRecord{Kind: "event", Event: ev}) }
	finish := func(r *Run) { _ = w.Encode(StreamRecord{Kind: "finish", Run: r}) }
	RunOperator(ctx, dataDir, piBinary, denoBinary, spec.Operator, spec.Run, spec.Providers, emit, finish)
	return nil
}

// ProviderEnvVar maps a provider name to the environment variable pi reads for
// its API key. Perchline uses it to supply only the key an operator declares (least
// privilege); the runner relies on Perchline having passed that variable in.
func ProviderEnvVar(provider string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "anthropic":
		return "ANTHROPIC_API_KEY", true
	case "openai":
		return "OPENAI_API_KEY", true
	case "gemini", "google":
		return "GEMINI_API_KEY", true
	case "openrouter":
		return "OPENROUTER_API_KEY", true
	default:
		return "", false
	}
}

// providerEnv resolves the API-key env var for an operator: an explicit Provider
// field wins; otherwise the provider is inferred from the model string
// (e.g. "anthropic/claude-..." -> "anthropic").
func providerEnv(a *Operator) (string, bool) {
	if p := strings.TrimSpace(a.Provider); p != "" {
		return ProviderEnvVar(p)
	}
	return providerEnvForModel(a.Model)
}
