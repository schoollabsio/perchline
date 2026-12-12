package atc_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/schoollabsio/atc/atc"
	"github.com/schoollabsio/atc/store"
)

// radianceRegistry returns the shared registry carrying one radiance entry
// (no secrets — api_key_env is the env var NAME, never the value).
func radianceRegistry() map[string]atc.CustomProvider {
	return map[string]atc.CustomProvider{
		"radiance": {
			BaseURL:    "http://titan/radiance/v1",
			API:        "openai-completions",
			AuthHeader: true,
			APIKeyEnv:  "RADIANCE_API_KEY",
			Models: []atc.CustomModel{
				{ID: "inkling-2-mini", Name: "Inkling 2 Mini", ContextWindow: 131072},
			},
		},
	}
}

// anyRadiance returns a one-entry registry built from a mutated radiance entry.
func entryRegistry(p atc.CustomProvider) map[string]atc.CustomProvider {
	return map[string]atc.CustomProvider{"radiance": p}
}

func withBaseURL(p atc.CustomProvider, url string) atc.CustomProvider { p.BaseURL = url; return p }
func withAPI(p atc.CustomProvider, api string) atc.CustomProvider     { p.API = api; return p }
func withKeyEnv(p atc.CustomProvider, env string) atc.CustomProvider  { p.APIKeyEnv = env; return p }
func withModels(p atc.CustomProvider, models []atc.CustomModel) atc.CustomProvider {
	p.Models = models
	return p
}

// TestModelsJSONRendersCamelCase verifies the generated models.json carries the
// camelCase shape pi reads, the "$ENV_VAR" apiKey reference, and no secret.
func TestModelsJSONRendersCamelCase(t *testing.T) {
	t.Setenv("RADIANCE_API_KEY", "super-secret-value-never-written")
	out, err := atc.ModelsJSON(radianceRegistry(), "radiance")
	if err != nil {
		t.Fatalf("ModelsJSON: %v", err)
	}
	if !strings.Contains(string(out), "baseUrl") {
		t.Fatalf("output missing camelCase baseUrl: %s", out)
	}
	if strings.Contains(string(out), "base_url") {
		t.Fatalf("output leaked snake_case key: %s", out)
	}
	if !strings.Contains(string(out), `"apiKey":"$RADIANCE_API_KEY"`) {
		t.Fatalf("output missing apiKey reference: %s", out)
	}
	if strings.Contains(string(out), "super-secret-value-never-written") {
		t.Fatalf("output leaked the key value: %s", out)
	}
	var parsed struct {
		Providers map[string]struct {
			BaseURL    string `json:"baseUrl"`
			API        string `json:"api"`
			AuthHeader bool   `json:"authHeader"`
			APIKey     string `json:"apiKey"`
			Models     []struct {
				ID            string `json:"id"`
				Name          string `json:"name"`
				ContextWindow int    `json:"contextWindow"`
			} `json:"models"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		t.Fatal(err)
	}
	p := parsed.Providers["radiance"]
	if p.BaseURL != "http://titan/radiance/v1" || p.API != "openai-completions" || !p.AuthHeader {
		t.Fatalf("radiance = %+v", p)
	}
	if len(p.Models) != 1 || p.Models[0].ID != "inkling-2-mini" || p.Models[0].Name != "Inkling 2 Mini" || p.Models[0].ContextWindow != 131072 {
		t.Fatalf("models = %+v", p.Models)
	}
}

// TestModelsJSONEmpty verifies empty/unknown providers produce no file (or an
// error for the unknown case).
func TestModelsJSONEmpty(t *testing.T) {
	out, err := atc.ModelsJSON(radianceRegistry(), "")
	if err != nil {
		t.Fatalf("ModelsJSON: %v", err)
	}
	if out != nil {
		t.Fatalf("out = %s, want nil", out)
	}
	if _, err := atc.ModelsJSON(radianceRegistry(), "nonexistent"); err == nil {
		t.Fatal("expected error for unknown provider")
	}
}

// TestProviderProblems covers the validation rules for a resolved registry entry.
func TestProviderProblems(t *testing.T) {
	base := radianceRegistry()["radiance"]
	cases := []struct {
		name     string
		provider string
		registry map[string]atc.CustomProvider
		model    string
		wantFail bool
	}{
		{"valid", "radiance", entryRegistry(base), "inkling-2-mini", false},
		{"missing entry", "radiance", map[string]atc.CustomProvider{}, "inkling-2-mini", true},
		{"missing base_url", "radiance", entryRegistry(withBaseURL(base, "")), "inkling-2-mini", true},
		{"bad url scheme", "radiance", entryRegistry(withBaseURL(base, "ftp://x")), "inkling-2-mini", true},
		{"missing api", "radiance", entryRegistry(withAPI(base, "")), "inkling-2-mini", true},
		{"unknown api", "radiance", entryRegistry(withAPI(base, "bogus-api")), "inkling-2-mini", true},
		{"missing api_key_env", "radiance", entryRegistry(withKeyEnv(base, "")), "inkling-2-mini", true},
		{"no models", "radiance", entryRegistry(withModels(base, nil)), "inkling-2-mini", true},
		{"model not in models", "radiance", entryRegistry(base), "not-in-catalog", true},
		{"built-in provider not validated", "openrouter", map[string]atc.CustomProvider{}, "thinkingmachines/inkling-2-small:low", false},
		{"empty agent not validated", "", map[string]atc.CustomProvider{}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			problems := atc.ProviderProblems(tc.registry, tc.provider, tc.model)
			if tc.wantFail && len(problems) == 0 {
				t.Fatalf("want problems, got none")
			}
			if !tc.wantFail && len(problems) > 0 {
				t.Fatalf("want no problems, got %v", problems)
			}
		})
	}
}

// TestCustomProviderEnv verifies the api key flows to pi via env (never into a
// file), and that a missing key simply omits the entry. Resolution goes
// through the shared secret store: environment-seeded values, manual
// overrides, and delete-clearing-manual all behave as specified.
func TestCustomProviderEnv(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()

	if err := st.SeedSecret(ctx, "RADIANCE_API_KEY", "env-value-never-written"); err != nil {
		t.Fatal(err)
	}
	env := atc.CustomProviderEnv(ctx, st, radianceRegistry(), "radiance")
	var found bool
	for _, e := range env {
		if e == "RADIANCE_API_KEY=env-value-never-written" {
			found = true
		}
	}
	if !found {
		t.Fatalf("env = %v, want RADIANCE_API_KEY=<env value>", env)
	}

	// Manual override wins.
	if err := st.SetSecret(ctx, "RADIANCE_API_KEY", "manual-value-override"); err != nil {
		t.Fatal(err)
	}
	env = atc.CustomProviderEnv(ctx, st, radianceRegistry(), "radiance")
	found = false
	for _, e := range env {
		if e == "RADIANCE_API_KEY=manual-value-override" {
			found = true
		}
	}
	if !found {
		t.Fatalf("env = %v, want RADIANCE_API_KEY=<manual override>", env)
	}

	// Delete the override -> fall back to the environment-seeded value.
	if err := st.DeleteSecret(ctx, "RADIANCE_API_KEY"); err != nil {
		t.Fatal(err)
	}
	env = atc.CustomProviderEnv(ctx, st, radianceRegistry(), "radiance")
	found = false
	for _, e := range env {
		if e == "RADIANCE_API_KEY=env-value-never-written" {
			found = true
		}
	}
	if !found {
		t.Fatalf("env = %v, want RADIANCE_API_KEY=<env value after delete>", env)
	}

	// Missing env var -> omit, never leak an empty value.
	st2 := store.NewMemory()
	if env := atc.CustomProviderEnv(ctx, st2, radianceRegistry(), "radiance"); len(env) != 0 {
		t.Fatalf("env = %v, want empty", env)
	}

	// Unknown provider -> no env at all.
	if env := atc.CustomProviderEnv(ctx, st, radianceRegistry(), "nonexistent"); len(env) != 0 {
		t.Fatalf("env = %v, want empty", env)
	}
}
