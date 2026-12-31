package perchline

import "testing"

// TestOperatorIDRule pins the one rule every id entry point shares: non-empty
// after trimming, no `/` or `\`, not exactly `.` or `..`, and at most
// operatorIDMax characters counted in characters. The client-side copy
// (frontend/src/lib/operatorId.ts) must accept exactly the same set of ids, so
// this table is the contract.
func TestOperatorIDRule(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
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
		{"dotted segments elsewhere are fine", "my.operator", true},
		{"double dot inside is fine", "a..b", true},
		{"at the cap", idOfLength('a', operatorIDMax), true},
		{"one over the cap", idOfLength('a', operatorIDMax+1), false},
		{"non-ASCII counted in characters", nonASCIIID(45), true},
		{"empty", "", false},
		{"spaces only", "   ", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := validOperatorID(tc.in); got != tc.want {
				t.Fatalf("validOperatorID(%q) = %v, want %v", tc.in, got, tc.want)
			}
			// The rule ignores surrounding whitespace: the same verdict applies
			// to the same id with padding, and the trimmed id is what counts
			// against the cap.
			if got := validOperatorID("  " + tc.in + "  "); got != tc.want {
				t.Fatalf("validOperatorID(%q padded) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

// TestOperatorIDRuleMessage covers the message builder, so a rejected id reads
// the same on every entry point that enforces the rule, and the exported
// wrapper agrees with the predicate.
func TestOperatorIDRuleMessage(t *testing.T) {
	if operatorIDMax != 64 {
		t.Fatalf("operatorIDMax = %d, want 64 (the cap the rule enforces)", operatorIDMax)
	}

	msg := operatorIDError("a/b")
	if msg == "" {
		t.Fatal("operatorIDError returned an empty message for a bad id")
	}
	wantPrefix := `operator id "a/b" is not valid (`
	if len(msg) < len(wantPrefix) || msg[:len(wantPrefix)] != wantPrefix {
		t.Fatalf("operatorIDError = %q, want a prefix of %q", msg, wantPrefix)
	}

	if err := ValidateOperatorID("good-id"); err != nil {
		t.Fatalf("ValidateOperatorID(accepted) = %v, want nil", err)
	}
	if err := ValidateOperatorID("  good-id  "); err != nil {
		t.Fatalf("ValidateOperatorID(padded, accepted) = %v, want nil", err)
	}
	if err := ValidateOperatorID("a/b"); err == nil || err.Error() != operatorIDError("a/b") {
		t.Fatalf("ValidateOperatorID(a/b) = %v, want the rule's message", err)
	}
	if err := ValidateOperatorID(""); err == nil || err.Error() != "operator id is required" {
		t.Fatalf("ValidateOperatorID(empty) = %v, want the required-field message", err)
	}
	if err := ValidateOperatorID(".."); err == nil {
		t.Fatal("ValidateOperatorID(..) = nil, want a rejection")
	}
}

// idOfLength returns an id of exactly n characters for the cap tests.
func idOfLength(r rune, n int) string {
	b := make([]rune, n)
	for i := range b {
		b[i] = r
	}
	return string(b)
}

// nonASCIIID returns an id of exactly n characters using a multi-byte rune, so
// the cap tests pin the "characters, not bytes" unit: the id below is 45
// characters but 90 bytes in UTF-8.
func nonASCIIID(n int) string {
	return idOfLength('á', n)
}