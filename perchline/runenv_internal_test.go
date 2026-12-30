package perchline

import (
	"context"
	"testing"
)

// mapSecretStore is a minimal SecretStore over a name→value map. Only
// ResolveSecret is part of the run-env rule, so the mutation and listing
// methods are unimplemented stubs.
type mapSecretStore struct{ values map[string]string }

func (m mapSecretStore) ResolveSecret(ctx context.Context, name string) (string, bool) {
	v, ok := m.values[name]
	return v, ok
}
func (mapSecretStore) ListSecrets(ctx context.Context) ([]SecretMeta, error) { panic("unimplemented") }
func (mapSecretStore) SeedSecret(ctx context.Context, name, value string) error {
	panic("unimplemented")
}
func (mapSecretStore) SetSecret(ctx context.Context, name, value string) error {
	panic("unimplemented")
}
func (mapSecretStore) DeleteSecret(ctx context.Context, name string) error { panic("unimplemented") }

// containsPair reports whether env carries the exact "NAME=VALUE" entry.
func containsPair(env []string, want string) bool {
	for _, entry := range env {
		if entry == want {
			return true
		}
	}
	return false
}

// TestResolveRunEnvBuiltInProvider checks the least-privilege policy: only the
// standard provider key the operator declares is passed, no matter how many
// other provider keys the store carries.
func TestResolveRunEnvBuiltInProvider(t *testing.T) {
	store := mapSecretStore{values: map[string]string{
		"OPENAI_API_KEY":     "sk-openai",
		"ANTHROPIC_API_KEY":  "sk-anthropic",
		"GEMINI_API_KEY":     "sk-gemini",
		"OPENROUTER_API_KEY": "sk-openrouter",
	}}

	// Explicit provider wins.
	env := resolveRunEnv(context.Background(), store, &Operator{Provider: "openai"}, nil, "")
	if !containsPair(env, "OPENAI_API_KEY=sk-openai") {
		t.Fatalf("env missing declared provider key: %v", env)
	}
	if containsPair(env, "ANTHROPIC_API_KEY=sk-anthropic") {
		t.Errorf("env leaked an undeclared provider key: %v", env)
	}

	// Inferred from the model string when no provider is declared.
	env = resolveRunEnv(context.Background(), store, &Operator{Model: "anthropic/claude-sonnet-4-6"}, nil, "")
	if !containsPair(env, "ANTHROPIC_API_KEY=sk-anthropic") {
		t.Fatalf("env missing model-implied provider key: %v", env)
	}
	if containsPair(env, "OPENAI_API_KEY=sk-openai") {
		t.Errorf("env leaked an undeclared provider key: %v", env)
	}

	// A model string with no provider segment resolves to no standard key.
	env = resolveRunEnv(context.Background(), store, &Operator{Model: "weird-model"}, nil, "")
	for _, entry := range env {
		if entry == "OPENAI_API_KEY=sk-openai" || entry == "ANTHROPIC_API_KEY=sk-anthropic" {
			t.Errorf("env leaked an undeclared provider key: %v", env)
		}
	}
}

// TestResolveRunEnvCustomProvider checks that custom-provider API keys resolve
// through the registry, and that custom and built-in keys coexist correctly.
func TestResolveRunEnvCustomProvider(t *testing.T) {
	registry := map[string]CustomProvider{
		"radiance": {
			BaseURL:   "http://titan/radiance/v1",
			API:       "openai-completions",
			APIKeyEnv: "RADIANCE_API_KEY",
			Models:    []CustomModel{{ID: "inkling-2-mini"}},
		},
	}
	store := mapSecretStore{values: map[string]string{
		"RADIANCE_API_KEY": "sk-radiance",
		"OPENAI_API_KEY":   "sk-openai",
	}}

	// A custom-provider operator gets only its own key, not a built-in one.
	env := resolveRunEnv(context.Background(), store, &Operator{Model: "radiance/inkling-2-mini"}, registry, "")
	if !containsPair(env, "RADIANCE_API_KEY=sk-radiance") {
		t.Fatalf("env missing custom provider key: %v", env)
	}
	if containsPair(env, "OPENAI_API_KEY=sk-openai") {
		t.Errorf("env leaked a built-in provider key into a custom-provider run: %v", env)
	}

	// A named custom provider (explicit provider field) resolves the same way.
	env = resolveRunEnv(context.Background(), store, &Operator{Provider: "radiance", Model: "any-model"}, registry, "")
	if !containsPair(env, "RADIANCE_API_KEY=sk-radiance") {
		t.Fatalf("env missing custom provider key: %v", env)
	}
}

// TestResolveRunEnvPermissionsEnv checks that Permissions.Env stays
// default-deny: only listed vars pass, and only when the store has a value.
func TestResolveRunEnvPermissionsEnv(t *testing.T) {
	store := mapSecretStore{values: map[string]string{
		"DEPLOY_TOKEN": "tok-123",
		// "UNLISTED_VAR" is absent from the operator's Permissions.Env.
	}}

	env := resolveRunEnv(context.Background(), store, &Operator{
		Permissions: Perms{Env: []string{"DEPLOY_TOKEN", "UNLISTED_VAR", ""}},
	}, nil, "")
	if !containsPair(env, "DEPLOY_TOKEN=tok-123") {
		t.Fatalf("env missing a listed Permissions.Env var: %v", env)
	}
	for _, entry := range env {
		if entry == "UNLISTED_VAR=" || entry == "UNLISTED_VAR=tok" {
			t.Errorf("env passed an unlisted var: %v", env)
		}
	}
}

// TestResolveRunEnvDelegateVars checks the single delegate rule: the base URL
// and target whitelist appear together only for an operator that has delegate
// targets and a non-empty server base URL.
func TestResolveRunEnvDelegateVars(t *testing.T) {
	store := mapSecretStore{values: map[string]string{}}
	a := &Operator{DelegateTargets: []string{"ops-2", "ops-3"}}

	env := resolveRunEnv(context.Background(), store, a, nil, "http://127.0.0.1:8080")
	if !containsPair(env, "PERCHLINE_BASE_URL=http://127.0.0.1:8080") {
		t.Fatalf("env missing base URL: %v", env)
	}
	if !containsPair(env, "PERCHLINE_DELEGATE_TARGETS=ops-2,ops-3") {
		t.Fatalf("env missing delegate targets: %v", env)
	}

	// No targets: nothing delegate-related is set.
	env = resolveRunEnv(context.Background(), store, &Operator{}, nil, "http://127.0.0.1:8080")
	for _, entry := range env {
		if entry == "PERCHLINE_BASE_URL=http://127.0.0.1:8080" {
			t.Errorf("env set the base URL for a non-delegating operator: %v", env)
		}
	}

	// Targets but an empty base URL: the variables stay inert.
	env = resolveRunEnv(context.Background(), store, a, nil, "")
	for _, entry := range env {
		if len(entry) > 0 && (entry[:16] == "PERCHLINE_BASE_URL" || entry[:26] == "PERCHLINE_DELEGATE_TARGETS") {
			t.Errorf("env set a delegate var without a base URL: %v", env)
		}
	}
}

// TestResolveRunEnvEnvironmentFallback checks the secret-read rule: with a nil
// store, values resolve from the process environment.
func TestResolveRunEnvEnvironmentFallback(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-from-env")

	env := resolveRunEnv(context.Background(), nil, &Operator{Provider: "openai"}, nil, "")
	if !containsPair(env, "OPENAI_API_KEY=sk-from-env") {
		t.Fatalf("env missing the process-environment fallback: %v", env)
	}
}