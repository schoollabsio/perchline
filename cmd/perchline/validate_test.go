package main

import (
	"strings"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
)

// TestValidateConfigOperatorIDRule pins the accepted and rejected id sets on
// the CLI config path, so "perchline validate" and POST /v2/operators cannot
// answer differently: both enforce the one rule, and both reject rather than
// normalize.
func TestValidateConfigOperatorIDRule(t *testing.T) {
	cases := []struct {
		name   string
		id     string
		wantOK bool
	}{
		{"simple", "a", true},
		{"case is not restricted", "UPPER_ID", true},
		{"slash", "a/b", false},
		{"backslash", `a\b`, false},
		{"only a slash", "/", false},
		{"dot dot", "..", false},
		{"dot", ".", false},
		{"traversal", "../etc/evil", false},
		{"deep traversal", "../../../etc/passwd", false},
		{"at the cap", strings.Repeat("a", 64), true},
		{"one over the cap", strings.Repeat("a", 65), false},
		{"non-ASCII counted in characters", strings.Repeat("á", 45), true},
		{"empty", "", false},
		{"spaces only", "   ", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &perchline.Config{
				Operators: []perchline.OperatorDef{{
					ID:          tc.id,
					Name:        "Rule probe",
					Prompt:      "Probe",
					Model:       "anthropic/claude-sonnet-4-6",
					Permissions: perchline.Perms{},
				}},
			}
			idProblems := idProblemsFor(t, cfg)
			if tc.wantOK {
				// A padded id is trimmed, then checked: the trimmed value is
				// what counts, and it is accepted.
				for _, p := range idProblems {
					if strings.Contains(p, "operator id") || strings.Contains(p, "missing id") {
						t.Fatalf("config with id %q: unexpected id problem %q", tc.id, p)
					}
				}
				return
			}
			// A rejected id is reported as an id problem, never rewritten.
			found := false
			for _, p := range idProblems {
				if strings.Contains(p, "is not valid") || strings.Contains(p, "operator id is required") {
					found = true
				}
			}
			if !found {
				t.Fatalf("config with id %q: no id problem in %v", tc.id, idProblems)
			}
		})
	}
}

// idProblemsFor runs validateConfig and returns only the problems that concern
// the id rule, so the test asserts on the rule and not on the other fields.
func idProblemsFor(t *testing.T, cfg *perchline.Config) []string {
	t.Helper()
	var out []string
	for _, p := range validateConfig(cfg, t.TempDir()) {
		if strings.Contains(p, "id") {
			out = append(out, p)
		}
	}
	return out
}

// TestValidateConfigTrimsBeforeChecking pins the "trimmed, then checked" half
// of the rule on the config path: a padded id is the id it trims to, so the
// duplicate check and the rule see the same value.
func TestValidateConfigTrimsBeforeChecking(t *testing.T) {
	cfg := &perchline.Config{
		Operators: []perchline.OperatorDef{
			{ID: "a", Name: "A", Prompt: "p", Model: "anthropic/claude-sonnet-4-6", Permissions: perchline.Perms{}},
			{ID: "  a  ", Name: "B", Prompt: "p", Model: "anthropic/claude-sonnet-4-6", Permissions: perchline.Perms{}},
		},
	}
	problems := validateConfig(cfg, t.TempDir())
	dup := false
	for _, p := range problems {
		if strings.Contains(p, "duplicate id") {
			dup = true
		}
	}
	if !dup {
		t.Fatalf("validateConfig did not flag the duplicate trimmed id; problems: %v", problems)
	}
}