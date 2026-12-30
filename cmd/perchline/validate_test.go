package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// TestValidateConfigConformanceWithAPI pins the single owner of the
// operator-definition rule: the same definition gets the same accept/reject
// answer from the CLI (validateConfig) and from the API (POST /v2/operators),
// because both ask the same shared rule. The CLI keeps only its entry-point
// checks (id, uniqueness, import resolution, file existence) inline.
func TestValidateConfigConformanceWithAPI(t *testing.T) {
	cases := []struct {
		name string
		def  perchline.OperatorDef
		want bool // want the definition accepted
	}{
		{
			name: "valid definition",
			def: perchline.OperatorDef{
				ID: "op", Name: "Op", Prompt: "Summarize", Model: "anthropic/claude-sonnet-4-6",
				Permissions: perchline.Perms{Env: []string{"MY_KEY"}},
				MaxRuntime:  "30s",
			},
			want: true,
		},
		{
			name: "empty max_runtime means the shared default",
			def: perchline.OperatorDef{
				ID: "op", Name: "Op", Prompt: "Summarize", Model: "anthropic/claude-sonnet-4-6",
				Permissions: perchline.Perms{Env: []string{"MY_KEY"}},
			},
			want: true,
		},
		{
			name: "missing name",
			def: perchline.OperatorDef{
				ID: "op", Name: "", Prompt: "Summarize", Model: "anthropic/claude-sonnet-4-6",
				Permissions: perchline.Perms{Env: []string{"MY_KEY"}},
				MaxRuntime:  "30s",
			},
			want: false,
		},
		{
			name: "missing prompt",
			def: perchline.OperatorDef{
				ID: "op", Name: "Op", Prompt: "", Model: "anthropic/claude-sonnet-4-6",
				Permissions: perchline.Perms{Env: []string{"MY_KEY"}},
				MaxRuntime:  "30s",
			},
			want: false,
		},
		{
			name: "no permissions declared",
			def: perchline.OperatorDef{
				ID: "op", Name: "Op", Prompt: "Summarize", Model: "anthropic/claude-sonnet-4-6",
				MaxRuntime: "30s",
			},
			want: false,
		},
		{
			name: "invalid env var name",
			def: perchline.OperatorDef{
				ID: "op", Name: "Op", Prompt: "Summarize", Model: "anthropic/claude-sonnet-4-6",
				Permissions: perchline.Perms{Env: []string{"BAD NAME"}},
				MaxRuntime:  "30s",
			},
			want: false,
		},
		{
			name: "invalid max_runtime",
			def: perchline.OperatorDef{
				ID: "op", Name: "Op", Prompt: "Summarize", Model: "anthropic/claude-sonnet-4-6",
				Permissions: perchline.Perms{Env: []string{"MY_KEY"}},
				MaxRuntime:  "99x",
			},
			want: false,
		},
		{
			name: "missing id",
			def: perchline.OperatorDef{
				Name: "Op", Prompt: "Summarize", Model: "anthropic/claude-sonnet-4-6",
				Permissions: perchline.Perms{Env: []string{"MY_KEY"}},
				MaxRuntime:  "30s",
			},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// CLI verdict: the definition rule has one owner, so the problem
			// list is the CLI's answer for this definition.
			cfg := &perchline.Config{Operators: []perchline.OperatorDef{tc.def}}
			problems := validateConfig(cfg, "")
			if (len(problems) == 0) != tc.want {
				t.Fatalf("CLI verdict = %v, want %v (problems: %v)", len(problems) == 0, tc.want, problems)
			}

			// API verdict: the same definition through the HTTP entry point.
			st := store.NewMemory()
			srv, err := perchline.New(perchline.Options{DataDir: t.TempDir(), MaxConc: 1, Store: st})
			if err != nil {
				t.Fatal(err)
			}
			ts := httptest.NewServer(srv.Handler())
			defer ts.Close()
			b, err := json.Marshal(tc.def)
			if err != nil {
				t.Fatal(err)
			}
			req, err := http.NewRequest(http.MethodPost, ts.URL+"/v2/operators", bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if (resp.StatusCode == http.StatusCreated) != tc.want {
				t.Fatalf("API verdict = %d, want %v (status %d)", resp.StatusCode, tc.want, resp.StatusCode)
			}
		})
	}
}

// TestValidateConfigDefaultPolicyConformance pins the one default policy for
// an empty max_runtime: both surfaces resolve it the same way, so the same
// missing field means the same timeout everywhere.
func TestValidateConfigDefaultPolicyConformance(t *testing.T) {
	// The YAML surface: per-operator value, then the config defaults section,
	// then the shared default.
	cfg := &perchline.Config{
		Defaults: perchline.OperatorDefaults{MaxRuntime: "7m"},
		Operators: []perchline.OperatorDef{
			{ID: "a", Name: "A", Prompt: "p", Model: "anthropic/claude-sonnet-4-6", Permissions: perchline.Perms{Env: []string{"MY_KEY"}}},
			{ID: "b", Name: "B", Prompt: "p", Model: "anthropic/claude-sonnet-4-6", Permissions: perchline.Perms{Env: []string{"MY_KEY"}}, MaxRuntime: "30s"},
		},
	}
	resolved := cfg.Operators[0].Resolve(cfg.Defaults, cfg.Libraries, t.TempDir())
	if resolved.MaxRuntime != "7m" {
		t.Fatalf("resolved max_runtime = %q, want the config default 7m", resolved.MaxRuntime)
	}
	resolved = cfg.Operators[1].Resolve(cfg.Defaults, cfg.Libraries, t.TempDir())
	if resolved.MaxRuntime != "30s" {
		t.Fatalf("resolved max_runtime = %q, want the per-operator value 30s", resolved.MaxRuntime)
	}
	// Without a defaults section, the shared default applies on both surfaces.
	cfg.Defaults = perchline.OperatorDefaults{}
	resolved = cfg.Operators[0].Resolve(cfg.Defaults, cfg.Libraries, t.TempDir())
	if resolved.MaxRuntime != perchline.DefaultMaxRuntime {
		t.Fatalf("resolved max_runtime = %q, want the shared default %q", resolved.MaxRuntime, perchline.DefaultMaxRuntime)
	}
}
