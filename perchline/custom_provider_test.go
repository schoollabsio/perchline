package perchline_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// radianceRegistry returns the shared registry carrying one radiance entry
// (no secrets — api_key_env is the env var NAME, never the value).
func radianceRegistry() map[string]perchline.CustomProvider {
	return map[string]perchline.CustomProvider{
		"radiance": {
			BaseURL:    "http://titan/radiance/v1",
			API:        "openai-completions",
			AuthHeader: true,
			APIKeyEnv:  "RADIANCE_API_KEY",
			Models: []perchline.CustomModel{
				{ID: "inkling-2-mini", Name: "Inkling 2 Mini", ContextWindow: 131072},
			},
		},
	}
}

// anyRadiance returns a one-entry registry built from a mutated radiance entry.
func entryRegistry(p perchline.CustomProvider) map[string]perchline.CustomProvider {
	return map[string]perchline.CustomProvider{"radiance": p}
}

func withBaseURL(p perchline.CustomProvider, url string) perchline.CustomProvider {
	p.BaseURL = url
	return p
}
func withAPI(p perchline.CustomProvider, api string) perchline.CustomProvider { p.API = api; return p }
func withKeyEnv(p perchline.CustomProvider, env string) perchline.CustomProvider {
	p.APIKeyEnv = env
	return p
}
func withModels(p perchline.CustomProvider, models []perchline.CustomModel) perchline.CustomProvider {
	p.Models = models
	return p
}

// TestModelsJSONRendersCamelCase verifies the generated models.json carries the
// camelCase shape pi reads, the "$ENV_VAR" apiKey reference, and no secret.
func TestModelsJSONRendersCamelCase(t *testing.T) {
	t.Setenv("RADIANCE_API_KEY", "super-secret-value-never-written")
	out, err := perchline.ModelsJSON(radianceRegistry(), "radiance")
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
	out, err := perchline.ModelsJSON(radianceRegistry(), "")
	if err != nil {
		t.Fatalf("ModelsJSON: %v", err)
	}
	if out != nil {
		t.Fatalf("out = %s, want nil", out)
	}
	if _, err := perchline.ModelsJSON(radianceRegistry(), "nonexistent"); err == nil {
		t.Fatal("expected error for unknown provider")
	}
}

// TestProviderProblems covers the validation rules for a resolved registry entry.
func TestProviderProblems(t *testing.T) {
	base := radianceRegistry()["radiance"]
	cases := []struct {
		name     string
		provider string
		registry map[string]perchline.CustomProvider
		model    string
		wantFail bool
	}{
		{"valid", "radiance", entryRegistry(base), "inkling-2-mini", false},
		{"missing entry", "radiance", map[string]perchline.CustomProvider{}, "inkling-2-mini", true},
		{"missing base_url", "radiance", entryRegistry(withBaseURL(base, "")), "inkling-2-mini", true},
		{"bad url scheme", "radiance", entryRegistry(withBaseURL(base, "ftp://x")), "inkling-2-mini", true},
		{"missing api", "radiance", entryRegistry(withAPI(base, "")), "inkling-2-mini", true},
		{"unknown api", "radiance", entryRegistry(withAPI(base, "bogus-api")), "inkling-2-mini", true},
		{"missing api_key_env", "radiance", entryRegistry(withKeyEnv(base, "")), "inkling-2-mini", true},
		{"malformed api_key_env", "radiance", entryRegistry(withKeyEnv(base, "RADIANCE-API-KEY")), "inkling-2-mini", true},
		{"api_key_env over the length cap", "radiance", entryRegistry(withKeyEnv(base, strings.Repeat("A", 128))), "inkling-2-mini", true},
		{"api_key_env at the length cap", "radiance", entryRegistry(withKeyEnv(base, strings.Repeat("A", 127))), "inkling-2-mini", false},
		{"no models", "radiance", entryRegistry(withModels(base, nil)), "inkling-2-mini", true},
		{"model not in models", "radiance", entryRegistry(base), "not-in-catalog", true},
		{"built-in provider not validated", "openrouter", map[string]perchline.CustomProvider{}, "thinkingmachines/inkling-2-small:low", false},
		{"empty operator not validated", "", map[string]perchline.CustomProvider{}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			problems := perchline.ProviderProblems(tc.registry, tc.provider, tc.model)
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
	env, err := perchline.CustomProviderEnv(ctx, st, radianceRegistry(), "radiance")
	if err != nil {
		t.Fatalf("custom provider env: %v", err)
	}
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
	env, err = perchline.CustomProviderEnv(ctx, st, radianceRegistry(), "radiance")
	if err != nil {
		t.Fatalf("custom provider env: %v", err)
	}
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
	env, err = perchline.CustomProviderEnv(ctx, st, radianceRegistry(), "radiance")
	if err != nil {
		t.Fatalf("custom provider env: %v", err)
	}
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
	env2, err := perchline.CustomProviderEnv(ctx, st2, radianceRegistry(), "radiance")
	if err != nil {
		t.Fatalf("custom provider env: %v", err)
	}
	if len(env2) != 0 {
		t.Fatalf("env = %v, want empty", env2)
	}

	// Unknown provider -> no env at all.
	env3, err := perchline.CustomProviderEnv(ctx, st, radianceRegistry(), "nonexistent")
	if err != nil {
		t.Fatalf("custom provider env: %v", err)
	}
	if len(env3) != 0 {
		t.Fatalf("env = %v, want empty", env3)
	}
}
