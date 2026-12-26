package perchline_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// findSecret returns the metadata for one name from a GET /v2/secrets body.
func findSecret(t *testing.T, body []byte, name string) perchline.SecretMeta {
	t.Helper()
	var view struct {
		Secrets []perchline.SecretMeta `json:"secrets"`
	}
	if err := json.Unmarshal(body, &view); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, s := range view.Secrets {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("secret %s not in view: %s", name, string(body))
	return perchline.SecretMeta{}
}

func TestSecretsAPI(t *testing.T) {
	st := store.NewMemory()
	ts := newAPIServer(t, st, "")
	defer ts.Close()
	ctx := context.Background()

	// Seed an environment-like value.
	if err := st.SeedSecret(ctx, "MY_KEY", "env-value-1234"); err != nil {
		t.Fatal(err)
	}

	// GET lists the seeded name, every standard key, and values NEVER appear.
	status, body := doJSON(t, ts, http.MethodGet, "/v2/secrets", nil)
	if status != http.StatusOK {
		t.Fatalf("GET /v2/secrets: status %d, body %s", status, string(body))
	}
	for _, name := range []string{"MY_KEY", "ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "OPENROUTER_API_KEY"} {
		findSecret(t, body, name)
	}
	if strings.Contains(string(body), "env-value-1234") {
		t.Fatalf("secret value leaked in GET response: %s", string(body))
	}
	seeded := findSecret(t, body, "MY_KEY")
	if !seeded.HasEnv || seeded.HasManual {
		t.Fatalf("seeded secret = %+v, want has_env && !has_manual", seeded)
	}
	standard := findSecret(t, body, "ANTHROPIC_API_KEY")
	if standard.HasEnv || standard.HasManual {
		t.Fatalf("standard secret should be unset: %+v", standard)
	}

	// PUT sets a manual override — never the value in the response.
	status, body = doJSON(t, ts, http.MethodPut, "/v2/secrets/MY_KEY", map[string]string{"value": "manual-value-xyz"})
	if status != http.StatusOK {
		t.Fatalf("PUT: status %d, body %s", status, string(body))
	}
	if strings.Contains(string(body), "manual-value-xyz") {
		t.Fatalf("manual value leaked in PUT response: %s", string(body))
	}
	var set perchline.SecretMeta
	if err := json.Unmarshal(body, &set); err != nil {
		t.Fatalf("decode PUT response: %v", err)
	}
	if !set.HasManual || !set.HasEnv {
		t.Fatalf("after set: %+v, want has_manual && has_env", set)
	}

	// Resolve via the store: manual wins.
	if v, ok := st.ResolveSecret(ctx, "MY_KEY"); !ok || v != "manual-value-xyz" {
		t.Fatalf("resolved = %q (ok=%v), want manual override", v, ok)
	}

	// DELETE clears the manual override; the environment seed remains.
	status, body = doJSON(t, ts, http.MethodDelete, "/v2/secrets/MY_KEY", nil)
	if status != http.StatusOK {
		t.Fatalf("DELETE: status %d, body %s", status, string(body))
	}
	var after perchline.SecretMeta
	if err := json.Unmarshal(body, &after); err != nil {
		t.Fatalf("decode DELETE response: %v", err)
	}
	if after.HasManual || !after.HasEnv {
		t.Fatalf("after delete: %+v, want has_env && !has_manual", after)
	}
	if v, ok := st.ResolveSecret(ctx, "MY_KEY"); !ok || v != "env-value-1234" {
		t.Fatalf("resolved = %q (ok=%v), want env fallback", v, ok)
	}

	// DELETE on a never-set name is still 200 (idempotent).
	status, _ = doJSON(t, ts, http.MethodDelete, "/v2/secrets/NEVER_SET", nil)
	if status != http.StatusOK {
		t.Fatalf("DELETE unset: status %d", status)
	}

	// Validation failures.
	status, _ = doJSON(t, ts, http.MethodPut, "/v2/secrets/not-a-name", map[string]string{"value": "v"})
	if status != http.StatusBadRequest {
		t.Fatalf("bad name: status %d, want 400", status)
	}
	status, _ = doJSON(t, ts, http.MethodPut, "/v2/secrets/VALID_NAME", map[string]string{"value": "  "})
	if status != http.StatusBadRequest {
		t.Fatalf("empty value: status %d, want 400", status)
	}
	status, _ = doJSON(t, ts, http.MethodPut, "/v2/secrets/VALID_NAME", map[string]string{"wrong": "x"})
	if status != http.StatusBadRequest {
		t.Fatalf("missing value: status %d, want 400", status)
	}
}

// TestSecretsEncryption verifies the SQLite store encrypts values at rest.
func TestSecretsEncryption(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "test.db")
	st, err := store.OpenSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.SeedSecret(context.Background(), "SECRET_FOR_TEST", "top-secret-do-not-leak"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSecret(context.Background(), "SECRET_FOR_TEST", "manual-secret-value"); err != nil {
		t.Fatal(err)
	}

	// The raw file must not contain any of the secret values.
	raw, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"top-secret-do-not-leak", "manual-secret-value"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("secret value %q found in the database file", leak)
		}
	}

	// Values resolve correctly.
	if v, ok := st.ResolveSecret(context.Background(), "SECRET_FOR_TEST"); !ok || v != "manual-secret-value" {
		t.Fatalf("resolved = %q (ok=%v), want manual override", v, ok)
	}
	if err := st.DeleteSecret(context.Background(), "SECRET_FOR_TEST"); err != nil {
		t.Fatal(err)
	}
	if v, ok := st.ResolveSecret(context.Background(), "SECRET_FOR_TEST"); !ok || v != "top-secret-do-not-leak" {
		t.Fatalf("resolved = %q (ok=%v), want env fallback", v, ok)
	}

	// The key file sits next to the DB and is not world-readable.
	fi, err := os.Stat(dbPath + ".key")
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file perms = %o, want 600", fi.Mode().Perm())
	}

	// The .env-fallback secret (never set in the environment) stays unset.
	if _, ok := st.ResolveSecret(context.Background(), "UNSET_NAME"); ok {
		t.Fatal("UNSET_NAME should stay unset")
	}
}

func TestBootSeedingDoesNotOverwrite(t *testing.T) {
	st := store.NewMemory()
	ts := newAPIServer(t, st, "")
	defer ts.Close()
	ctx := context.Background()

	t.Setenv("SEED_NAME_TEST", "env-from-boot")
	if err := st.SetSecret(ctx, "SEED_NAME_TEST", "manual-already-set"); err != nil {
		t.Fatal(err)
	}
	srv, err := perchline.New(perchline.Options{DataDir: t.TempDir(), Store: st})
	if err != nil {
		t.Fatal(err)
	}
	// SeedSecrets must not touch the stored manual override.
	if _, err := srv.SeedSecrets(ctx); err != nil {
		t.Fatal(err)
	}
	if v, ok := st.ResolveSecret(ctx, "SEED_NAME_TEST"); !ok || v != "manual-already-set" {
		t.Fatalf("resolved = %q (ok=%v), want stored manual override", v, ok)
	}
}

// TestEnvVarNameRuleOnEveryWritePath pins the single rule on the routes that
// accept an env var name: the secrets routes, the provider registry and an
// operator's declared permissions.env all reject the same names, and accept the
// same ones. A name that one route accepts must be a name every route accepts.
func TestEnvVarNameRuleOnEveryWritePath(t *testing.T) {
	const (
		atCap  = "AT_CAP_NAME"
		badCap = "BAD-NAME"
	)
	registryEntry := func(keyEnv string) map[string]any {
		return map[string]any{
			"name": "radiance", "base_url": "http://titan/radiance/v1", "api": "openai-completions",
			"api_key_env": keyEnv, "models": []map[string]any{{"id": "inkling-2-mini"}},
		}
	}
	operatorEntry := func(env []string) map[string]any {
		return map[string]any{
			"id": "digest", "name": "Digest", "prompt": "Summarize", "model": "anthropic/claude-sonnet-4-6",
			"max_runtime": "30s", "max_rounds": 5, "permissions": map[string]any{"env": env},
		}
	}

	cases := []struct {
		name   string
		method string
		path   string
		body   any
	}{
		{"secrets: malformed", http.MethodPut, "/v2/secrets/" + badCap, map[string]string{"value": "v"}},
		{"secrets: leading digit", http.MethodPut, "/v2/secrets/1KEY", map[string]string{"value": "v"}},
		{"providers: malformed", http.MethodPost, "/v2/providers", registryEntry(badCap)},
		{"providers: over the cap", http.MethodPut, "/v2/providers/radiance", map[string]any{"api_key_env": strings.Repeat("A", 128)}},
		{"operators: malformed", http.MethodPost, "/v2/operators", operatorEntry([]string{badCap})},
		{"operators: over the cap", http.MethodPut, "/v2/operators/digest", map[string]any{"permissions": map[string]any{"env": []string{strings.Repeat("A", 128)}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ts := newAPIServer(t, store.NewMemory(), "")
			defer ts.Close()

			// PUT needs a record to patch, so seed one with a name the rule accepts
			// before the write under test.
			if tc.method == http.MethodPut && strings.HasPrefix(tc.path, "/v2/providers/") {
				if status, _ := doJSON(t, ts, http.MethodPost, "/v2/providers", registryEntry(atCap)); status != http.StatusCreated {
					t.Fatalf("seed provider: status = %d, want 201", status)
				}
			}
			if tc.method == http.MethodPut && strings.HasPrefix(tc.path, "/v2/operators/") {
				if status, _ := doJSON(t, ts, http.MethodPost, "/v2/operators", operatorEntry([]string{atCap})); status != http.StatusCreated {
					t.Fatalf("seed operator: status = %d, want 201", status)
				}
			}

			status, body := doJSON(t, ts, tc.method, tc.path, tc.body)
			if status != http.StatusBadRequest {
				t.Fatalf("%s %s: status = %d, want 400 (%s)", tc.method, tc.path, status, body)
			}
			if !strings.Contains(string(body), "not a valid env var name") {
				t.Fatalf("%s %s: body = %s, want the shared rule message", tc.method, tc.path, body)
			}
		})
	}

	// The other side of the cap: a name the rule accepts is accepted on every one
	// of those routes, exactly as the shared client-side validator accepts it.
	ts := newAPIServer(t, store.NewMemory(), "")
	defer ts.Close()

	if status, body := doJSON(t, ts, http.MethodPut, "/v2/secrets/"+atCap, map[string]string{"value": "v"}); status != http.StatusOK {
		t.Fatalf("secrets: accepted name: status = %d, want 200 (%s)", status, body)
	}
	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/providers", registryEntry(atCap)); status != http.StatusCreated {
		t.Fatalf("providers: accepted name: status = %d, want 201", status)
	}
	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/operators", operatorEntry([]string{atCap})); status != http.StatusCreated {
		t.Fatalf("operators: accepted name: status = %d, want 201", status)
	}
}
