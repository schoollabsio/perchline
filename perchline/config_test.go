package perchline_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
)

// TestLoadSampleConfig verifies the shipped sample config parses and that the
// inkling operator resolves with the explicit openrouter provider.
func TestLoadSampleConfig(t *testing.T) {
	cfg, err := perchline.LoadConfig(filepath.Join("..", "testdata", "sample.yaml"))
	if err != nil {
		t.Fatalf("load sample config: %v", err)
	}
	a, err := cfg.Operator("inkling")
	if err != nil {
		t.Fatalf("get inkling operator: %v", err)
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

// TestLoadSampleConfigRegistryOperator verifies the registry-backed builder operator
// resolves against the top-level providers section: the shared entry loads,
// and the operator references it by name.
func TestLoadSampleConfigRegistryOperator(t *testing.T) {
	cfg, err := perchline.LoadConfig(filepath.Join("..", "testdata", "sample.yaml"))
	if err != nil {
		t.Fatalf("load sample config: %v", err)
	}
	p, ok := cfg.Providers["radiance"]
	if !ok {
		t.Fatalf("registry missing radiance: %+v", cfg.Providers)
	}
	if p.BaseURL != "http://titan/radiance/v1" || p.API != "openai-completions" || p.APIKeyEnv != "RADIANCE_API_KEY" {
		t.Fatalf("radiance = %+v", p)
	}
	if len(p.Models) != 1 || p.Models[0].ID != "inkling-2-mini" {
		t.Fatalf("models = %+v", p.Models)
	}
	a, err := cfg.Operator("builder")
	if err != nil {
		t.Fatalf("get builder operator: %v", err)
	}
	resolved := a.Resolve(cfg.Defaults, cfg.Libraries, t.TempDir())
	if resolved.Provider != "radiance" {
		t.Fatalf("provider = %q, want radiance", resolved.Provider)
	}
	if resolved.Model != "inkling-2-mini" {
		t.Fatalf("model = %q, want inkling-2-mini", resolved.Model)
	}
	if resolved.MaxRuntime != "10m" {
		t.Fatalf("max_runtime = %q, want 10m", resolved.MaxRuntime)
	}
}

// TestLoadRejectsInlineProviders verifies the legacy inline-provider shape is
// rejected with a clear migration error.
func TestLoadRejectsInlineProviders(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "legacy.yaml")
	src := `agents:
  - id: builder
    name: Builder
    prompt: do it
    model: inkling-2-mini
    provider: radiance
    providers:
      radiance:
        base_url: http://titan/radiance/v1
        api: openai-completions
        api_key_env: RADIANCE_API_KEY
        models:
          - id: inkling-2-mini
`
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}
	if _, err := perchline.LoadConfig(path); err == nil {
		t.Fatal("expected inline providers to be rejected")
	} else if !strings.Contains(err.Error(), "move them to the top-level providers") {
		t.Fatalf("error = %v, want inline-provider migration message", err)
	}
}

// TestLoadConfigRejectsAnAPIToken checks the rule that the credential never comes
// from the config file: a YAML that tries to set it is refused outright, so a
// value the server would never read cannot look like it is in effect.
func TestLoadConfigRejectsAnAPIToken(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name, body string
	}{
		{"top-level api_token", "api_token: from-config\n"},
		{"camelCase apiToken", "apiToken: from-config\n"},
		{"nested under an operator", "agents:\n  - id: a\n    api_token: from-config\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(dir, "perchline.yaml")
			if err := os.WriteFile(p, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := perchline.LoadConfig(p); err == nil {
				t.Fatalf("LoadConfig accepted a config with an API token (%s)", tc.name)
			}
		})
	}

	// A config with no token key still loads.
	p := filepath.Join(dir, "clean.yaml")
	if err := os.WriteFile(p, []byte("agents:\n  - id: a\n    name: A\n    prompt: p\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := perchline.LoadConfig(p); err != nil {
		t.Fatalf("LoadConfig on a clean config: %v", err)
	}
}
