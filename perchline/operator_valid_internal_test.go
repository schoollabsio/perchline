package perchline

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// TestStagingPathSharesTheDefinitionRule pins the proposal staging path
// against the shared rule: a staged operator definition the rule rejects is
// rejected at staging — including the env-var name rule the direct path
// enforces, which the staging path used to skip — and a definition the rule
// accepts is staged. Staging and execution enforce the same rule, because the
// answer comes from the same function call.
func TestStagingPathSharesTheDefinitionRule(t *testing.T) {
	st := &probeStore{
		operators: []*Operator{
			{
				ID: "existing", Name: "Existing", Prompt: "Do work", Model: "anthropic/claude-sonnet-4-6",
				Permissions: Perms{Env: []string{"MY_KEY"}}, MaxRuntime: "30s",
			},
		},
		providers: map[string]CustomProvider{},
	}
	srv := &Server{store: st, opts: Options{DataDir: t.TempDir(), MaxConc: 1}}

	stage := func(kind, target string, body map[string]any) error {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return srv.validateProposal(context.Background(), &Proposal{Kind: kind, Target: target, Body: b})
	}

	create := func(def map[string]any) error {
		return stage(ProposalOperatorCreate, "", def)
	}
	update := func(def map[string]any) error {
		return stage(ProposalOperatorUpdate, "existing", def)
	}

	cases := []struct {
		name  string
		stage func(map[string]any) error
		def   map[string]any
		want  string // the problem the rule must report; "" means valid
	}{
		{
			name:  "create: valid definition",
			stage: create,
			def: map[string]any{
				"id": "new-op", "name": "New", "prompt": "p",
				"model": "anthropic/claude-sonnet-4-6", "max_runtime": "30s",
				"permissions": map[string]any{"env": []string{"MY_KEY"}},
			},
			want: "",
		},
		{
			name:  "create: missing name",
			stage: create,
			def: map[string]any{
				"id": "new-op", "name": "", "prompt": "p",
				"model": "anthropic/claude-sonnet-4-6", "max_runtime": "30s",
				"permissions": map[string]any{"env": []string{"MY_KEY"}},
			},
			want: "missing name",
		},
		{
			name:  "create: missing prompt",
			stage: create,
			def: map[string]any{
				"id": "new-op", "name": "N", "prompt": "",
				"model": "anthropic/claude-sonnet-4-6", "max_runtime": "30s",
				"permissions": map[string]any{"env": []string{"MY_KEY"}},
			},
			want: "missing prompt",
		},
		{
			name:  "create: no permissions declared",
			stage: create,
			def: map[string]any{
				"id": "new-op", "name": "N", "prompt": "p",
				"model": "anthropic/claude-sonnet-4-6", "max_runtime": "30s",
				"permissions": map[string]any{"env": []string{}},
			},
			want: "no permissions declared (default-deny grants nothing)",
		},
		{
			name:  "create: invalid env var name",
			stage: create,
			def: map[string]any{
				"id": "new-op", "name": "N", "prompt": "p",
				"model": "anthropic/claude-sonnet-4-6", "max_runtime": "30s",
				"permissions": map[string]any{"env": []string{"BAD NAME"}},
			},
			want: "not a valid env var name",
		},
		{
			name:  "create: invalid max_runtime",
			stage: create,
			def: map[string]any{
				"id": "new-op", "name": "N", "prompt": "p",
				"model": "anthropic/claude-sonnet-4-6", "max_runtime": "99x",
				"permissions": map[string]any{"env": []string{"MY_KEY"}},
			},
			want: "invalid max_runtime 99x",
		},
		{
			name:  "update: invalid max_runtime",
			stage: update,
			def:   map[string]any{"max_runtime": "99x"},
			want:  "invalid max_runtime 99x",
		},
		{
			name:  "update: no permissions declared",
			stage: update,
			def:   map[string]any{"permissions": map[string]any{"env": []string{}}},
			want:  "no permissions declared (default-deny grants nothing)",
		},
		{
			name:  "update: invalid env var name",
			stage: update,
			def:   map[string]any{"permissions": map[string]any{"env": []string{"BAD NAME"}}},
			want:  "not a valid env var name",
		},
		{
			name:  "update: empty name",
			stage: update,
			def:   map[string]any{"name": ""},
			want:  "missing name",
		},
		{
			name:  "update: valid patch",
			stage: update,
			def:   map[string]any{"model": "anthropic/claude-sonnet-4-6"},
			want:  "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.stage(tc.def)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("staging = %v, want the definition accepted", err)
				}
				return
			}
			if err == nil {
				t.Fatal("staging = nil, want a validation error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("staging = %q, want it to contain %q", err.Error(), tc.want)
			}
		})
	}

	// The staging path enforces the same env-var name rule as the direct path:
	// a name the secrets routes and the operator routes reject is rejected here
	// too, and an empty entry is not an empty list.
	err := stage(ProposalOperatorCreate, "", map[string]any{
		"id": "new-op", "name": "N", "prompt": "p",
		"model": "anthropic/claude-sonnet-4-6", "max_runtime": "30s",
		"permissions": map[string]any{"env": []string{""}},
	})
	if err == nil || !strings.Contains(err.Error(), "not a valid env var name") {
		t.Fatalf("staging (empty env entry) = %v, want the env-var name rule", err)
	}
}
