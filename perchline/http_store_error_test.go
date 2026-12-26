package perchline_test

// Error-envelope conformance: writeAPIError derives the status code and the
// envelope's type from the typed sentinels declared in errors.go. These tests
// pin that mapping, alongside the store conformance suite (store/store_errors_test.go)
// that pins the store-side half: both implementations must convert duplicate
// creates into the typed conflict sentinel, so the HTTP layer never answers a
// duplicate create with a 500 carrying an internal driver message.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// errorStore wraps a real store and injects the configured error from the
// operator create path, simulating what a Store implementation returns when
// a create hits a duplicate id.
type errorStore struct {
	perchline.Store
	createErr error
}

func (s *errorStore) CreateOperator(ctx context.Context, a *perchline.Operator) error {
	return s.createErr
}

// TestAPIOperatorConflictStatusMapping checks that a typed conflict error
// from the store answers 409 with the typed envelope, while a raw (driver)
// error answers 500 — the exact divergence the store contract exists to
// prevent.
func TestAPIOperatorConflictStatusMapping(t *testing.T) {
	body := map[string]any{
		"id":      "dupe",
		"name":    "Dupe",
		"prompt":  "p",
		"model":   "anthropic/claude-sonnet-4-6",
		"enabled": true,
	}

	// A store that honors the typed contract answers 409 with the typed
	// envelope (type operator_conflict).
	ts := newAPIServer(t, &errorStore{Store: store.NewMemory(), createErr: perchline.ErrOperatorConflict}, "")
	status, resp := doJSON(t, ts, http.MethodPost, "/v2/operators", body)
	if status != http.StatusConflict {
		t.Fatalf("typed conflict status = %d, want 409 (%s)", status, resp)
	}
	var envelope struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	if err := json.Unmarshal(resp, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Error.Type != "operator_conflict" {
		t.Fatalf("error type = %q, want operator_conflict (%s)", envelope.Error.Type, resp)
	}

	// A store that leaks a raw driver-style error answers 500 with the
	// internal message — which is why the stores must wrap unique
	// violations in the typed sentinel before they cross the Store boundary.
	rawErr := errors.New("constraint failed: UNIQUE constraint failed: agents.id (1555)")
	ts2 := newAPIServer(t, &errorStore{Store: store.NewMemory(), createErr: rawErr}, "")
	status, resp = doJSON(t, ts2, http.MethodPost, "/v2/operators", body)
	if status != http.StatusInternalServerError {
		t.Fatalf("raw error status = %d, want 500 (%s)", status, resp)
	}
	if !strings.Contains(string(resp), "UNIQUE constraint failed") {
		t.Fatalf("raw error message not surfaced in envelope: %s", resp)
	}
}

// TestAPINotFoundStatusMapping checks that the not-found sentinel answers
// 404 on the update path (a PUT on a missing operator id is not a 500 and
// never a silent success).
func TestAPINotFoundStatusMapping(t *testing.T) {
	body := map[string]any{
		"name":    "Ghost",
		"prompt":  "p",
		"model":   "anthropic/claude-sonnet-4-6",
		"enabled": true,
	}
	ts := newAPIServer(t, store.NewMemory(), "")
	status, resp := doJSON(t, ts, http.MethodPut, "/v2/operators/ghost", body)
	if status != http.StatusNotFound {
		t.Fatalf("missing operator status = %d, want 404 (%s)", status, resp)
	}
}
