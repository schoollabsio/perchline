package perchline

import (
	"context"
	"testing"
)

// runEnvTestStore is a minimal in-package SecretStore: a name->value map.
type runEnvTestStore struct {
	secrets map[string]string
}

func (s *runEnvTestStore) ListSecrets(ctx context.Context) ([]SecretMeta, error) {
	out := make([]SecretMeta, 0, len(s.secrets))
	for k := range s.secrets {
		out = append(out, SecretMeta{Name: k, HasManual: true})
	}
	return out, nil
}

func (s *runEnvTestStore) ResolveSecret(ctx context.Context, name string) (string, bool) {
	v, ok := s.secrets[name]
	return v, ok && v != ""
}

func (s *runEnvTestStore) SeedSecret(ctx context.Context, name, value string) error {
	if _, exists := s.secrets[name]; exists {
		return nil
	}
	s.secrets[name] = value
	return nil
}

func (s *runEnvTestStore) SetSecret(ctx context.Context, name, value string) error {
	s.secrets[name] = value
	return nil
}

func (s *runEnvTestStore) DeleteSecret(ctx context.Context, name string) error {
	delete(s.secrets, name)
	return nil
}

func envValue(env []string, name string) (string, bool) {
	prefix := name + "="
	for _, e := range env {
		if len(e) > len(prefix) && e[:len(prefix)] == prefix {
			return e[len(prefix):], true
		}
	}
	return "", false
}

// TestResolveRunEnvBuiltInProviderKey checks the provider-key policy: only the
// ONE key implied by the operator's declared provider is passed, never every
// known provider key. Both execution modes receive the same set because both
// call this one function.
func TestResolveRunEnvBuiltInProviderKey(t *testing.T) {
	ctx := context.Background()
	st := &runEnvTestStore{secrets: map[string]string{
		"ANTHROPIC_API_KEY": "sk-ant",
		"OPENAI_API_KEY":    "sk-oai",
	}}

	env := resolveRunEnv(ctx, st, "", &Operator{Provider: "anthropic"}, nil)
	if v, ok := envValue(env, "ANTHROPIC_API_KEY"); !ok || v != "sk-ant" {
		t.Errorf("env = %v, want ANTHROPIC_API_KEY=sk-ant (the declared provider's key)", env)
	}
	if _, ok := envValue(env, "OPENAI_API_KEY"); ok {
		t.Errorf("env = %v, want no OPENAI_API_KEY (a provider the operator did not declare)", env)
	}
	if _, ok := envValue(env, "GEMINI_API_KEY"); ok {
		t.Errorf("env = %v, want no GEMINI_API_KEY (a provider the operator did not declare)", env)
	}
}

// TestResolveRunEnvExplicitProviderWins checks that the provider field wins
// over the model string when both are set.
func TestResolveRunEnvExplicitProviderWins(t *testing.T) {
	ctx := context.Background()
	st := &runEnvTestStore{secrets: map[string]string{
		"OPENAI_API_KEY":    "sk-oai",
		"ANTHROPIC_API_KEY": "sk-ant",
	}}
	// Explicit provider "openai" + a model string implying "anthropic".
	env := resolveRunEnv(ctx, st, "", &Operator{Provider: "openai", Model: "anthropic/claude-x"}, nil)
	if _, ok := envValue(env, "OPENAI_API_KEY"); !ok {
		t.Errorf("env = %v, want OPENAI_API_KEY (explicit provider wins)", env)
	}
	if _, ok := envValue(env, "ANTHROPIC_API_KEY"); ok {
		t.Errorf("env = %v, want no ANTHROPIC_API_KEY (the model's provider is not declared)", env)
	}
}

// TestResolveRunEnvDefaultDeny checks that Permissions.Env is default-deny:
// only the listed names are passed, even when the store holds other keys.
func TestResolveRunEnvDefaultDeny(t *testing.T) {
	ctx := context.Background()
	st := &runEnvTestStore{secrets: map[string]string{
		"MY_KEY": "v1",
		"OTHER":  "v2",
	}}
	env := resolveRunEnv(ctx, st, "", &Operator{
		Permissions: Perms{Env: []string{"MY_KEY", "MISSING"}},
	}, nil)
	if v, ok := envValue(env, "MY_KEY"); !ok || v != "v1" {
		t.Errorf("env = %v, want MY_KEY=v1 (a listed variable)", env)
	}
	for _, e := range env {
		if e[:len("OTHER=")] == "OTHER=" {
			t.Errorf("env = %v, want no OTHER (not listed in Permissions.Env: default-deny)", env)
		}
	}
	if _, ok := envValue(env, "MISSING"); ok {
		t.Errorf("env = %v, want no MISSING (unset in the store)", env)
	}
}

// testCustomProviderRegistry is the registry fixture used by the custom-provider
// env tests below.
func testCustomProviderRegistry() map[string]CustomProvider {
	return map[string]CustomProvider{
		"radiance": {
			BaseURL:   "https://radiance.example/v1",
			API:       "openai-completions",
			APIKeyEnv: "RADIANCE_API_KEY",
			Models:    []CustomModel{{ID: "inkling-2-mini"}},
		},
	}
}

// TestResolveRunEnvCustomProvider checks that the operator's custom provider
// key resolves through the registry, and that an unknown provider contributes
// nothing.
func TestResolveRunEnvCustomProvider(t *testing.T) {
	ctx := context.Background()
	st := &runEnvTestStore{secrets: map[string]string{"RADIANCE_API_KEY": "sk-rad"}}

	env := resolveRunEnv(ctx, st, "", &Operator{Provider: "radiance", Model: "radiance/inkling-2-mini"},
		testCustomProviderRegistry())
	if v, ok := envValue(env, "RADIANCE_API_KEY"); !ok || v != "sk-rad" {
		t.Errorf("env = %v, want RADIANCE_API_KEY=sk-rad (the custom provider's key)", env)
	}

	// A registry miss (or no custom provider at all) contributes no key.
	env = resolveRunEnv(ctx, st, "", &Operator{Provider: "nonexistent", Model: "nonexistent/x"},
		testCustomProviderRegistry())
	for _, e := range env {
		if len(e) > len("RADIANCE_API_KEY=") && e[:len("RADIANCE_API_KEY=")] == "RADIANCE_API_KEY=" {
			t.Errorf("env = %v, want no RADIANCE_API_KEY (provider not in the registry)", env)
		}
	}
}

// TestResolveRunEnvDelegate checks the single delegate rule: the two PERCHLINE_*
// variables appear only when the operator has delegate targets and a server base
// URL is set, and never appear for non-delegating operators.
func TestResolveRunEnvDelegate(t *testing.T) {
	ctx := context.Background()
	st := &runEnvTestStore{}

	// Delegating operator with a base URL: both variables, one guard.
	env := resolveRunEnv(ctx, st, "http://127.0.0.1:8080", &Operator{
		Provider:        "anthropic",
		DelegateTargets: []string{"peer-a", "peer-b"},
	}, nil)
	if v, ok := envValue(env, "PERCHLINE_BASE_URL"); !ok || v != "http://127.0.0.1:8080" {
		t.Errorf("env = %v, want PERCHLINE_BASE_URL set", env)
	}
	if v, ok := envValue(env, "PERCHLINE_DELEGATE_TARGETS"); !ok || v != "peer-a,peer-b" {
		t.Errorf("env = %v, want PERCHLINE_DELEGATE_TARGETS=peer-a,peer-b", env)
	}

	// Non-delegating operator: no delegate variables at all.
	env = resolveRunEnv(ctx, st, "http://127.0.0.1:8080", &Operator{Provider: "anthropic"}, nil)
	for _, e := range env {
		if len(e) > len("PERCHLINE_") && e[:len("PERCHLINE_")] == "PERCHLINE_" {
			t.Errorf("env = %v, want no PERCHLINE_* variables for a non-delegating operator", env)
		}
	}

	// Delegating operator without a base URL: the variables stay unset.
	env = resolveRunEnv(ctx, st, "", &Operator{
		Provider:        "anthropic",
		DelegateTargets: []string{"peer-a"},
	}, nil)
	for _, e := range env {
		if len(e) > len("PERCHLINE_") && e[:len("PERCHLINE_")] == "PERCHLINE_" {
			t.Errorf("env = %v, want no PERCHLINE_* variables when the base URL is empty", env)
		}
	}
}

// TestResolveRunEnvMissingSecretDropsVar checks that a listed variable whose
// secret resolves to the empty string is dropped rather than passed through.
func TestResolveRunEnvMissingSecretDropsVar(t *testing.T) {
	ctx := context.Background()
	st := &runEnvTestStore{secrets: map[string]string{}}

	env := resolveRunEnv(ctx, st, "", &Operator{
		Provider:    "anthropic",
		Permissions: Perms{Env: []string{"MY_KEY"}},
	}, nil)
	for _, e := range env {
		if len(e) > len("MY_KEY=") && e[:len("MY_KEY=")] == "MY_KEY=" {
			t.Errorf("env = %v, want no MY_KEY (unset in the store)", env)
		}
	}
}
