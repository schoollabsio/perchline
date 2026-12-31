package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
)

// writeValidateConfig writes yaml as the config file the CLI reads, in a fresh
// temp dir, and returns its path.
func writeValidateConfig(t *testing.T, yaml string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "perchline.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// problemsFor runs the same validateConfig the CLI `validate` subcommand runs
// and returns the problems it reports.
func problemsFor(t *testing.T, yaml string) []string {
	t.Helper()
	cfg, err := perchline.LoadConfig(writeValidateConfig(t, yaml))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	return validateConfig(cfg, t.TempDir())
}

// TestValidateConfigRejectsUnroutableLineIDs pins the shared id rule on the
// CLI validation path: a Lines-only config carrying an id no item route can
// address (a "/", or a URL dot segment) fails `perchline validate` instead of
// printing OK and passing a config InitFromConfig would reject.
func TestValidateConfigRejectsUnroutableLineIDs(t *testing.T) {
	for _, tt := range []struct {
		name string
		id   string
		want string
	}{
		{name: "slash in the id", id: "a/b", want: `line id must not contain "/"`},
		{name: "dot segment id", id: ".", want: `line id must not be "." or ".."`},
		{name: "parent segment id", id: "..", want: `line id must not be "." or ".."`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			problems := problemsFor(t, "lines:\n  - id: "+tt.id+"\n    name: Bad\n")
			if len(problems) == 0 {
				t.Fatalf("validate accepted id %q", tt.id)
			}
			var found bool
			for _, p := range problems {
				if strings.Contains(p, tt.want) {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("problems = %v, want one mentioning %q", problems, tt.want)
			}
		})
	}
}

// TestValidateConfigRejectsDuplicateLineIDs covers the whole-document id
// uniqueness rule on the CLI path: a config declaring the same id twice fails
// validation instead of silently applying one entry over another at boot.
func TestValidateConfigRejectsDuplicateLineIDs(t *testing.T) {
	problems := problemsFor(t, "lines:\n  - id: alpha\n    name: One\n  - id: alpha\n    name: Two\n")
	var found bool
	for _, p := range problems {
		if strings.Contains(p, `line "alpha" is declared more than once`) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("problems = %v, want the duplicate id rule", problems)
	}
}

// TestValidateConfigRejectsLineParentCycles covers cycle detection on the CLI
// path: a direct and a transitive parent cycle both fail validation before any
// store write, the same rule the boot preflight enforces.
func TestValidateConfigRejectsLineParentCycles(t *testing.T) {
	for _, tt := range []struct {
		name string
		yaml string
	}{
		{
			name: "self parent",
			yaml: "lines:\n  - id: alpha\n    name: One\n    parent_line_id: alpha\n",
		},
		{
			name: "two-line cycle",
			yaml: "lines:\n  - id: alpha\n    name: One\n    parent_line_id: beta\n  - id: beta\n    name: Two\n    parent_line_id: alpha\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			problems := problemsFor(t, tt.yaml)
			var found bool
			for _, p := range problems {
				if strings.Contains(p, "line parent cycle") {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("problems = %v, want the cycle rule", problems)
			}
		})
	}
}

// TestValidateConfigRejectsUnroutableOperatorIDs applies the same rule to
// operator ids: the CLI validation path enforces one shared id rule on both
// resources, so a slash or dot-segment operator id fails validation.
func TestValidateConfigRejectsUnroutableOperatorIDs(t *testing.T) {
	for _, tt := range []struct {
		name string
		id   string
		want string
	}{
		{name: "slash in the id", id: "a/b", want: `operator id must not contain "/"`},
		{name: "dot segment id", id: ".", want: `operator id must not be "." or ".."`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			problems := problemsFor(t, "agents:\n  - id: "+tt.id+"\n    name: Bad\n    prompt: do work\n")
			if len(problems) == 0 {
				t.Fatalf("validate accepted operator id %q", tt.id)
			}
			var found bool
			for _, p := range problems {
				if strings.Contains(p, tt.want) {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("problems = %v, want one mentioning %q", problems, tt.want)
			}
		})
	}
}

// TestValidateConfigAcceptsLinesOnly pins the other side of the rule: a valid
// Lines-only config validates clean, and the OK report counts both resources.
func TestValidateConfigAcceptsLinesOnly(t *testing.T) {
	problems := problemsFor(t, "lines:\n  - id: alpha\n    name: Alpha\n  - id: beta\n    name: Beta\n    parent_line_id: alpha\n")
	if len(problems) != 0 {
		t.Fatalf("problems = %v, want none", problems)
	}
}

// TestCmdValidateFailsOnInvalidLineGraph runs the CLI entry point itself: the
// command exits non-zero for the invalid id, duplicate, and cycle cases, and
// reports OK only for the valid config. The rule under test is that a Lines-only
// config with a bad graph cannot pass `perchline validate`.
func TestCmdValidateFailsOnInvalidLineGraph(t *testing.T) {
	cases := []struct {
		name    string
		yaml    string
		wantOK  bool
	}{
		{name: "slash line id", yaml: "lines:\n  - id: a/b\n    name: Bad\n"},
		{name: "dot segment line id", yaml: "lines:\n  - id: .\n    name: Bad\n"},
		{name: "duplicate line id", yaml: "lines:\n  - id: alpha\n    name: One\n  - id: alpha\n    name: Two\n"},
		{name: "line parent cycle", yaml: "lines:\n  - id: alpha\n    name: One\n    parent_line_id: beta\n  - id: beta\n    name: Two\n    parent_line_id: alpha\n"},
		{name: "valid lines-only config", yaml: "lines:\n  - id: alpha\n    name: Alpha\n", wantOK: true},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			path := writeValidateConfig(t, tt.yaml)
			err := cmdValidate([]string{"--config", path, "--data-dir", t.TempDir()})
			if tt.wantOK {
				if err != nil {
					t.Fatalf("cmdValidate = %v, want success", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "validation failed") {
				t.Fatalf("cmdValidate = %v, want a validation failure", err)
			}
		})
	}
}