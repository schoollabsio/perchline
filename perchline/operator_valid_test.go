package perchline_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// The tests below pin the single owner of the operator-definition rule: the
// CLI, the API, and the proposal staging path all enforce the same rule, so
// the same definition gets the same accept/reject answer on every surface.

// TestOperatorDefinitionRuleUnit pins the shared rule itself: the problems the
// rule reports for a definition, and the messages ValidateOperatorDef returns.
func TestOperatorDefinitionRuleUnit(t *testing.T) {
	base := func() perchline.Operator {
		return perchline.Operator{
			ID:          "digest",
			Name:        "Digest",
			Prompt:      "Summarize",
			Permissions: perchline.Perms{Env: []string{"MY_KEY"}},
			MaxRuntime:  "30s",
		}
	}
	cases := []struct {
		name   string
		mutate func(a *perchline.Operator)
		want   string // the problem the rule must report; "" means valid
	}{
		{"valid definition", func(a *perchline.Operator) {}, ""},
		{"empty max_runtime means unset", func(a *perchline.Operator) { a.MaxRuntime = "" }, ""},
		{"missing name", func(a *perchline.Operator) { a.Name = "" }, "missing name"},
		{"missing prompt", func(a *perchline.Operator) { a.Prompt = "" }, "missing prompt"},
		{
			"no permissions declared",
			func(a *perchline.Operator) { a.Permissions = perchline.Perms{} },
			"no permissions declared (default-deny grants nothing)",
		},
		{
			"empty env var name",
			func(a *perchline.Operator) { a.Permissions = perchline.Perms{Env: []string{""}} },
			"not a valid env var name",
		},
		{"invalid max_runtime", func(a *perchline.Operator) { a.MaxRuntime = "99x" }, "invalid max_runtime 99x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := base()
			tc.mutate(&a)
			problems := perchline.OperatorDefProblems(&a)
			if tc.want == "" {
				if len(problems) != 0 {
					t.Fatalf("OperatorDefProblems = %v, want no problems", problems)
				}
			} else {
				found := false
				for _, p := range problems {
					if strings.Contains(p, tc.want) {
						found = true
					}
				}
				if !found {
					t.Fatalf("OperatorDefProblems = %v, want it to report %q", problems, tc.want)
				}
			}
			err := perchline.ValidateOperatorDef(&a)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("ValidateOperatorDef = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ValidateOperatorDef = nil, want a validation error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ValidateOperatorDef = %q, want it to contain %q", err.Error(), tc.want)
			}
		})
	}
	// A nil definition is rejected, never treated as valid.
	if err := perchline.ValidateOperatorDef(nil); err == nil {
		t.Fatal("ValidateOperatorDef(nil) = nil, want a validation error")
	}
}

// TestAPIOperatorDefinitionRuleShared pins the API surface against the shared
// rule: a definition the rule rejects is rejected with 400 (never 201, never
// stored), and a definition the rule accepts is stored. The same definition
// gets the same answer from the CLI, because both ask the same rule.
func TestAPIOperatorDefinitionRuleShared(t *testing.T) {
	st := store.NewMemory()
	ts := newAPIServer(t, st, "")
	defer ts.Close()

	cases := []struct {
		name    string
		def     map[string]any
		wantMsg string
	}{
		{
			name: "missing name",
			def: map[string]any{
				"id": "rule-1", "name": "", "prompt": "p",
				"model": "anthropic/claude-sonnet-4-6", "max_runtime": "30s",
				"permissions": map[string]any{"env": []string{"MY_KEY"}},
			},
			wantMsg: "missing name",
		},
		{
			name: "missing prompt",
			def: map[string]any{
				"id": "rule-2", "name": "N", "prompt": "",
				"model": "anthropic/claude-sonnet-4-6", "max_runtime": "30s",
				"permissions": map[string]any{"env": []string{"MY_KEY"}},
			},
			wantMsg: "missing prompt",
		},
		{
			name: "no permissions declared",
			def: map[string]any{
				"id": "rule-3", "name": "N", "prompt": "p",
				"model": "anthropic/claude-sonnet-4-6", "max_runtime": "30s",
				"permissions": map[string]any{"env": []string{}},
			},
			wantMsg: "no permissions declared (default-deny grants nothing)",
		},
		{
			name: "invalid env var name",
			def: map[string]any{
				"id": "rule-4", "name": "N", "prompt": "p",
				"model": "anthropic/claude-sonnet-4-6", "max_runtime": "30s",
				"permissions": map[string]any{"env": []string{"BAD NAME"}},
			},
			wantMsg: "not a valid env var name",
		},
		{
			name: "invalid max_runtime",
			def: map[string]any{
				"id": "rule-5", "name": "N", "prompt": "p",
				"model": "anthropic/claude-sonnet-4-6", "max_runtime": "99x",
				"permissions": map[string]any{"env": []string{"MY_KEY"}},
			},
			wantMsg: "invalid max_runtime 99x",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", tc.def)
			if status != http.StatusBadRequest {
				t.Fatalf("create status = %d, want 400 (%s)", status, body)
			}
			if !strings.Contains(string(body), tc.wantMsg) {
				t.Fatalf("body = %s, want the shared rule message %q", body, tc.wantMsg)
			}
		})
	}

	// A valid definition is stored, and the default policy has one owner: an
	// operator that declares no max_runtime gets the shared default on the API
	// surface as on the YAML surface, so the same missing field means the same
	// timeout everywhere.
	status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", map[string]any{
		"id":          "rule-6",
		"name":        "N",
		"prompt":      "p",
		"model":       "anthropic/claude-sonnet-4-6",
		"permissions": map[string]any{"env": []string{"MY_KEY"}},
	})
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201 (%s)", status, body)
	}
	var stored perchline.Operator
	if err := json.Unmarshal(body, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.MaxRuntime != perchline.DefaultMaxRuntime {
		t.Fatalf("stored max_runtime = %q, want the shared default %q", stored.MaxRuntime, perchline.DefaultMaxRuntime)
	}

	// The hot-patch path enforces the same rule on the merged result: a patch
	// that empties the name, the prompt, or the permissions is rejected, and a
	// patch that carries an unparseable max_runtime can no longer be stored.
	patches := []struct {
		patch map[string]any
		want  string
	}{
		{map[string]any{"name": ""}, "missing name"},
		{map[string]any{"prompt": ""}, "missing prompt"},
		{map[string]any{"permissions": map[string]any{"env": []string{}}}, "no permissions declared (default-deny grants nothing)"},
		{map[string]any{"permissions": map[string]any{"env": []string{"BAD NAME"}}}, "not a valid env var name"},
		{map[string]any{"max_runtime": "99x"}, "invalid max_runtime 99x"},
	}
	for _, tc := range patches {
		status, body := doJSON(t, ts, http.MethodPut, "/v2/operators/rule-6", tc.patch)
		if status != http.StatusBadRequest {
			t.Fatalf("update %v: status = %d, want 400 (%s)", tc.patch, status, body)
		}
		if !strings.Contains(string(body), tc.want) {
			t.Fatalf("update %v: body = %s, want the shared rule message %q", tc.patch, body, tc.want)
		}
	}

	// An empty max_runtime in a patch means "unset": the shared default policy
	// supplies the timeout, on the API surface as on the YAML surface, so the
	// stored value is never silently cleared to "no timeout".
	status, body = doJSON(t, ts, http.MethodPut, "/v2/operators/rule-6", map[string]any{"max_runtime": ""})
	if status != http.StatusOK {
		t.Fatalf("update status = %d, want 200 (%s)", status, body)
	}
	if err := json.Unmarshal(body, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.MaxRuntime != perchline.DefaultMaxRuntime {
		t.Fatalf("stored max_runtime = %q, want the shared default %q", stored.MaxRuntime, perchline.DefaultMaxRuntime)
	}
}
