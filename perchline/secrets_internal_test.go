package perchline

import "testing"

// TestEnvVarNameRule pins the one rule every write path shares: a letter or
// underscore first, then letters, digits or underscores, and at most
// envVarNameMax characters. The client-side copy (frontend/src/lib/envVarName.ts)
// must accept exactly the same set of names, so this table is the contract.
func TestEnvVarNameRule(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"simple", "GITHUB_TOKEN", true},
		{"lowercase", "openai_api_key", true},
		{"leading underscore", "_KEY", true},
		{"digits after first char", "KEY2", true},
		{"max length", repeatRune('A', envVarNameMax), true},
		{"one over max", repeatRune('A', envVarNameMax+1), false},
		{"empty", "", false},
		{"spaces only", "   ", false},
		{"leading digit", "1KEY", false},
		{"hyphen", "MY-KEY", false},
		{"dot", "MY.KEY", false},
		{"space", "MY KEY", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// The rule ignores surrounding whitespace, exactly as the handlers do
			// before they call it.
			if got := validSecretName(tc.in); got != tc.want {
				t.Fatalf("validSecretName(%q) = %v, want %v", tc.in, got, tc.want)
			}
			// The same rule applies to the same name with surrounding space.
			if got := validSecretName("  " + tc.in + "  "); got != tc.want {
				t.Fatalf("validSecretName(%q padded) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

// TestEnvVarNamesRuleIsOneRule covers the message and list helpers, so a rejected
// name reads the same on every route that enforces the rule.
func TestEnvVarNamesRuleIsOneRule(t *testing.T) {
	if envVarNameMax != 127 {
		t.Fatalf("envVarNameMax = %d, want 127 (the cap the pattern enforces)", envVarNameMax)
	}

	msg := envVarNameError("api_key_env", "MY.KEY")
	if msg == "" {
		t.Fatal("envVarNameError returned an empty message for a bad name")
	}
	if want := `api_key_env "MY.KEY" is not a valid env var name (`; msg[:len(want)] != want {
		t.Fatalf("envVarNameError = %q, want a prefix of %q", msg, want)
	}

	if err := validateEnvVarNames("permissions.env", []string{"GOOD_NAME", "also_fine", "_LEDGER"}); err != nil {
		t.Fatalf("validateEnvVarNames(accepted) = %v, want nil", err)
	}
	// An empty or absent list is allowed: an operator may declare no env vars.
	if err := validateEnvVarNames("permissions.env", nil); err != nil {
		t.Fatalf("validateEnvVarNames(nil) = %v, want nil", err)
	}
	// An empty entry is not an empty list: it is not a valid env var name, so
	// the rule rejects it on every route rather than skipping it.
	for _, bad := range [][]string{{""}, {"   "}, {"GOOD_NAME", ""}, {"", "BAD NAME"}} {
		if err := validateEnvVarNames("permissions.env", bad); err == nil {
			t.Fatalf("validateEnvVarNames(%q) = nil, want the empty entry rejected", bad)
		}
	}
	err := validateEnvVarNames("permissions.env", []string{"GOOD_NAME", "BAD NAME"})
	if err == nil {
		t.Fatal("validateEnvVarNames rejected nothing for a bad name")
	}
	if got := err.Error(); got == "" {
		t.Fatal("validateEnvVarNames returned an empty message")
	}
}

// TestNormalizeEnvVarNames pins the normalization the mutation paths run
// before storing: the stored list is byte-identical to the names the rule
// validated, with surrounding whitespace removed and no entry dropped (an
// empty entry never survives validation).
func TestNormalizeEnvVarNames(t *testing.T) {
	if got := normalizeEnvVarNames(nil); got != nil {
		t.Fatalf("normalizeEnvVarNames(nil) = %v, want nil", got)
	}
	got := normalizeEnvVarNames([]string{"  MY_KEY  ", "GOOD_NAME\t"})
	want := []string{"MY_KEY", "GOOD_NAME"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("normalizeEnvVarNames = %q, want %q", got, want)
	}
}

// repeatRune returns s repeated n times, used to build the boundary-length names
// the rule has to accept and reject.
func repeatRune(r rune, n int) string {
	out := make([]rune, n)
	for i := range out {
		out[i] = r
	}
	return string(out)
}
