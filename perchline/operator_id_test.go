package perchline_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/schoollabsio/perchline/store"
)

// TestAPIOperatorIDRule pins the accepted and rejected id sets on the mutation
// path: an id the rule rejects is refused with 400 and the rule's message on
// POST (create-or-update), so the REST routes cannot answer differently from
// the rule module.
func TestAPIOperatorIDRule(t *testing.T) {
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
		{"padded id is trimmed then checked", "  a  ", true},
		{"empty", "", false},
		{"spaces only", "   ", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ts := newAPIServer(t, store.NewMemory(), "")
			status, resp := doJSON(t, ts, http.MethodPost, "/v2/operators", map[string]any{
				"id":          tc.id,
				"name":        "Rule probe",
				"prompt":      "Probe",
				"model":       "anthropic/claude-sonnet-4-6",
				"max_runtime": "30s",
				"max_rounds":  5,
			})
			wantStatus := http.StatusCreated
			if !tc.wantOK {
				// A rejected id is refused with 400, never rewritten: the rule
				// rejects, it does not normalize.
				wantStatus = http.StatusBadRequest
			}
			if status != wantStatus {
				t.Fatalf("POST with id %q: status = %d, want %d (%s)", tc.id, status, wantStatus, resp)
			}
			if !tc.wantOK {
				// A rejected id is refused with 400, never rewritten: the rule
				// rejects, it does not normalize. An id that is empty after
				// trimming gets the required-field message; the rest get the rule's
				// message.
				message := "is not valid"
				if strings.Trim(tc.id, " \t\n") == "" {
					message = "operator id is required"
				}
				if !strings.Contains(string(resp), message) {
					t.Fatalf("POST with id %q: body %s does not carry %q", tc.id, resp, message)
				}
			}
		})
	}
}

// TestAPIOperatorIDRuleOnUpdate covers the hot-patch path: the id from the URL
// is checked against the same rule, before the store is touched.
func TestAPIOperatorIDRuleOnUpdate(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")

	// A path segment carrying an encoded backslash decodes to an id the rule
	// rejects.
	status, resp := doJSON(t, ts, http.MethodPut, "/v2/operators/a%5Cb", map[string]any{"name": "Nope"})
	if status != http.StatusBadRequest {
		t.Fatalf("PUT with backslash id: status = %d, want 400 (%s)", status, resp)
	}
	if !strings.Contains(string(resp), "is not valid") {
		t.Fatalf("PUT with backslash id: body %s does not carry the rule's message", resp)
	}

	// An id over the cap is refused too.
	status, resp = doJSON(t, ts, http.MethodPut, "/v2/operators/"+strings.Repeat("a", 65), map[string]any{"name": "Nope"})
	if status != http.StatusBadRequest {
		t.Fatalf("PUT with over-cap id: status = %d, want 400 (%s)", status, resp)
	}

	// A valid id still hot-patches: the rule rejects, it does not block the
	// rest of the contract.
	if status, resp := doJSON(t, ts, http.MethodPost, "/v2/operators", map[string]any{
		"id": "hotpatch-id", "name": "H", "prompt": "P", "model": "anthropic/claude-sonnet-4-6",
	}); status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201 (%s)", status, resp)
	}
	status, resp = doJSON(t, ts, http.MethodPut, "/v2/operators/hotpatch-id", map[string]any{"enabled": false})
	if status != http.StatusOK {
		t.Fatalf("PUT with valid id: status = %d, want 200 (%s)", status, resp)
	}
}