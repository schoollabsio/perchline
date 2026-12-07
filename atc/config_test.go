package atc_test

import (
	"path/filepath"
	"testing"

	"github.com/schoollabsio/atc/atc"
)

// TestLoadSampleConfig verifies the shipped sample config parses and that the
// inkling agent resolves with the explicit openrouter provider, so ATC injects
// OPENROUTER_API_KEY for model thinkingmachines/inkling-2-small.
func TestLoadSampleConfig(t *testing.T) {
	cfg, err := atc.LoadConfig(filepath.Join("..", "atc.yaml"))
	if err != nil {
		t.Fatalf("load sample config: %v", err)
	}
	a, err := cfg.Agent("inkling")
	if err != nil {
		t.Fatalf("get inkling agent: %v", err)
	}
	resolved := a.Resolve(cfg.Defaults, cfg.Libraries, t.TempDir())
	if resolved.Provider != "openrouter" {
		t.Fatalf("provider = %q, want openrouter", resolved.Provider)
	}
	if resolved.Model != "thinkingmachines/inkling-2-small" {
		t.Fatalf("model = %q, want thinkingmachines/inkling-2-small", resolved.Model)
	}
	if resolved.MaxRuntime != "30s" {
		t.Fatalf("max_runtime = %q, want 30s", resolved.MaxRuntime)
	}
}
