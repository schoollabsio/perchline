package perchline_test

// Store-failure conformance for the shared provider-view builder: when the
// store's ListOperators fails, the provider proposal paths must surface the
// failure as a failed proposal (never an applied proposal carrying an empty
// in_use_by), and the provider endpoints must keep the existing error
// envelope. The stub below injects the error from the operator-listing path,
// following the pattern of http_store_error_test.go: a store wrapper whose
// writes succeed while the listing it feeds the view builder fails.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// failingOperatorsStore wraps a real store and injects the configured error
// from the operator-listing path, standing in for a store whose ListOperators
// fails while its provider writes succeed.
type failingOperatorsStore struct {
	perchline.Store
	listErr error
}

func (s *failingOperatorsStore) ListOperators(ctx context.Context, _ perchline.ListOpts) ([]*perchline.Operator, error) {
	return nil, s.listErr
}

// newFailingOperatorsServer starts an API server over a memory store whose
// ListOperators always fails, so the view-building paths exercise the
// store-failure branch.
func newFailingOperatorsServer(t *testing.T, dataDir string) (*failingOperatorsStore, *httptest.Server) {
	t.Helper()
	st := &failingOperatorsStore{Store: store.NewMemory(), listErr: errors.New("list operators failed")}
	srv, err := perchline.New(perchline.Options{DataDir: dataDir, MaxConc: 2, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		_ = srv.Stop()
		ts.Close()
	})
	return st, ts
}

// TestProvidersListSurfacesStoreFailure pins the read path: when the store's
// ListOperators fails, GET /v2/providers answers with the error envelope
// (status 500 for a raw error) and never a rendered view carrying an empty
// in_use_by.
func TestProvidersListSurfacesStoreFailure(t *testing.T) {
	_, ts := newFailingOperatorsServer(t, t.TempDir())
	status, resp := doJSON(t, ts, http.MethodGet, "/v2/providers", nil)
	if status != http.StatusInternalServerError {
		t.Fatalf("list providers status = %d, want 500 (%s)", status, resp)
	}
	var envelope struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
		Providers []json.RawMessage `json:"providers"`
	}
	if err := json.Unmarshal(resp, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Error.Message != "list operators failed" {
		t.Fatalf("error message = %q, want the store error (%s)", envelope.Error.Message, resp)
	}
	if envelope.Providers != nil {
		t.Fatalf("store failure rendered a provider list: %s", resp)
	}
}

// approveResult is the shape POST /v2/chat/approve answers with.
type approveResult struct {
	Proposal struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	} `json:"proposal"`
	Error  string          `json:"error"`
	Result json.RawMessage `json:"result"`
}

// seedProviderProposal writes a pending provider proposal into the server's
// chat history file and returns the id to approve.
func seedProviderProposal(t *testing.T, dataDir, id, kind, target string, body map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	seedChatProposal(t, dataDir, perchline.Proposal{
		ID:          id,
		Kind:        kind,
		Target:      target,
		Description: kind + " " + target,
		Body:        json.RawMessage(raw),
		Status:      "pending",
	})
}

// TestApproveProposalProviderCreateSurfacesStoreFailure pins the create
// proposal path: when the store's ListOperators fails after the write, the
// proposal is marked failed with the store error instead of being applied with
// a silently empty in_use_by.
func TestApproveProposalProviderCreateSurfacesStoreFailure(t *testing.T) {
	dataDir := t.TempDir()
	st, ts := newFailingOperatorsServer(t, dataDir)
	seedProviderProposal(t, dataDir, "prop_pc_fail", perchline.ProposalProviderCreate, "acme", map[string]any{
		"name":        "acme",
		"base_url":    "https://acme.example.test",
		"api":         "openai-completions",
		"api_key_env": "ACME_API_KEY",
		"models":      []map[string]any{{"id": "acme-small"}},
	})

	status, resp := doJSON(t, ts, http.MethodPost, "/v2/chat/approve", map[string]any{"proposal_id": "prop_pc_fail", "action": "apply"})
	if status != http.StatusOK {
		t.Fatalf("approve status = %d, want 200 (%s)", status, resp)
	}
	var out approveResult
	if err := json.Unmarshal(resp, &out); err != nil {
		t.Fatal(err)
	}
	if out.Proposal.Status != "failed" {
		t.Fatalf("proposal status = %q, want failed (%s)", out.Proposal.Status, resp)
	}
	if out.Proposal.Error != "list operators failed" || out.Error != "list operators failed" {
		t.Fatalf("proposal error = %q, envelope error = %q; want the store error on both (%s)", out.Proposal.Error, out.Error, resp)
	}
	if len(out.Result) > 0 {
		t.Fatalf("store failure rendered a result: %s", resp)
	}
	// The write itself succeeded before the view build failed: the registry
	// holds the new entry, and the failure is reported, not hidden.
	if _, err := st.GetProvider(context.Background(), "acme"); err != nil {
		t.Fatalf("provider was not written before the view build failed: %v", err)
	}
}

// TestApproveProposalProviderUpdateSurfacesStoreFailure pins the update
// proposal path: a store failure while building the view after the write marks
// the proposal failed with the store error, instead of applying it with a
// silently empty in_use_by.
func TestApproveProposalProviderUpdateSurfacesStoreFailure(t *testing.T) {
	dataDir := t.TempDir()
	base := store.NewMemory()
	if err := base.CreateProvider(context.Background(), "acme", perchline.CustomProvider{
		BaseURL:   "https://acme.example.test",
		API:       "openai-completions",
		APIKeyEnv: "ACME_API_KEY",
		Models:    []perchline.CustomModel{{ID: "acme-small"}},
	}); err != nil {
		t.Fatal(err)
	}
	st := &failingOperatorsStore{Store: base, listErr: errors.New("list operators failed")}
	srv, err := perchline.New(perchline.Options{DataDir: dataDir, MaxConc: 2, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		_ = srv.Stop()
		ts.Close()
	})

	seedProviderProposal(t, dataDir, "prop_pu_fail", perchline.ProposalProviderUpdate, "acme", map[string]any{
		"base_url": "https://acme-new.example.test",
	})

	status, resp := doJSON(t, ts, http.MethodPost, "/v2/chat/approve", map[string]any{"proposal_id": "prop_pu_fail", "action": "apply"})
	if status != http.StatusOK {
		t.Fatalf("approve status = %d, want 200 (%s)", status, resp)
	}
	var out approveResult
	if err := json.Unmarshal(resp, &out); err != nil {
		t.Fatal(err)
	}
	if out.Proposal.Status != "failed" {
		t.Fatalf("proposal status = %q, want failed (%s)", out.Proposal.Status, resp)
	}
	if out.Proposal.Error != "list operators failed" || out.Error != "list operators failed" {
		t.Fatalf("proposal error = %q, envelope error = %q; want the store error on both (%s)", out.Proposal.Error, out.Error, resp)
	}
	if len(out.Result) > 0 {
		t.Fatalf("store failure rendered a result: %s", resp)
	}
	// The merged write landed before the view build failed.
	p, err := base.GetProvider(context.Background(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if p.BaseURL != "https://acme-new.example.test" {
		t.Fatalf("stored base_url = %q, want the patched value", p.BaseURL)
	}
}
