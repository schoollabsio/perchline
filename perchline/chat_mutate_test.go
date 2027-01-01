package perchline_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// seedChatProposal writes a pending proposal into the server's chat history file.
func seedChatProposal(t *testing.T, dataDir string, p perchline.Proposal) {
	t.Helper()
	pBody, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	history := map[string]any{"messages": []any{}, "proposals": []any{json.RawMessage(pBody)}}
	b, err := json.Marshal(history)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "chat.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestApproveProposalAppliesOperatorCreate(t *testing.T) {
	dataDir := t.TempDir()
	st := store.NewMemory()
	srv, err := perchline.New(perchline.Options{APIToken: testAPIToken, DataDir: dataDir, MaxConc: 2, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	a := map[string]any{"id": "seeded", "name": "Seeded", "prompt": "Do work", "model": "anthropic/claude-sonnet-4-6", "enabled": true}
	body, _ := json.Marshal(a)
	seedChatProposal(t, dataDir, perchline.Proposal{
		ID:          "prop_1",
		Kind:        "operator_create",
		Target:      "seeded",
		Description: "Create operator seeded",
		Body:        json.RawMessage(body),
		Status:      "pending",
	})

	status, resp := doJSON(t, ts, http.MethodPost, "/v2/chat/approve", map[string]any{"proposal_id": "prop_1", "action": "apply"})
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", status, resp)
	}
	if !strings.Contains(string(resp), `"applied"`) {
		t.Fatalf("response = %s", resp)
	}

	// Operator was created.
	if _, err := st.GetOperator(context.Background(), "seeded"); err != nil {
		t.Fatalf("operator not created: %v", err)
	}

	// Idempotent: approving again does not re-apply.
	status, resp = doJSON(t, ts, http.MethodPost, "/v2/chat/approve", map[string]any{"proposal_id": "prop_1", "action": "apply"})
	if status != http.StatusOK {
		t.Fatalf("idempotent status = %d, want 200 (%s)", status, resp)
	}
	if !strings.Contains(string(resp), `"applied"`) {
		t.Fatalf("idempotent response = %s", resp)
	}
}

// TestApproveProposalMigratesLegacyOperatorCreate is an upgrade regression
// test: a chat.json saved by the pre-rename version still contains the old
// "agent_*" proposal kinds. Approving one of those pending proposals must
// migrate the kind and apply it, not fail with "unknown proposal kind".
func TestApproveProposalMigratesLegacyOperatorCreate(t *testing.T) {
	dataDir := t.TempDir()
	st := store.NewMemory()

	// A chat.json exactly as written before the rename: pending proposals
	// carry the legacy "agent_*" kinds.
	preUpgrade := map[string]any{
		"messages": []any{},
		"proposals": []any{map[string]any{
			"id":          "prop_legacy",
			"kind":        "agent_create",
			"target":      "legacy-op",
			"description": "Create operator legacy-op",
			"body": map[string]any{
				"id":      "legacy-op",
				"name":    "Legacy Op",
				"prompt":  "Do work",
				"model":   "anthropic/claude-sonnet-4-6",
				"enabled": true,
			},
			"created_at": "2025-01-01T00:00:00Z",
			"status":     "pending",
		}},
	}
	preUpgradeJSON, err := json.Marshal(preUpgrade)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "chat.json"), preUpgradeJSON, 0o644); err != nil {
		t.Fatal(err)
	}

	srv, err := perchline.New(perchline.Options{APIToken: testAPIToken, DataDir: dataDir, MaxConc: 2, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// The chat history API must report the migrated kind for the pre-upgrade
	// proposal, so the drawer shows a pending proposal it can still approve.
	status, resp := doJSON(t, ts, http.MethodGet, "/v2/chat", nil)
	if status != http.StatusOK {
		t.Fatalf("GET /v2/chat status = %d, want 200 (%s)", status, resp)
	}
	if !strings.Contains(string(resp), `"kind":"operator_create"`) {
		t.Fatalf("chat history does not report the migrated kind: %s", resp)
	}
	if strings.Contains(string(resp), `"agent_create"`) {
		t.Fatalf("chat history still serves the legacy kind: %s", resp)
	}

	status, resp = doJSON(t, ts, http.MethodPost, "/v2/chat/approve", map[string]any{"proposal_id": "prop_legacy", "action": "apply"})
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", status, resp)
	}
	if strings.Contains(string(resp), "unknown proposal kind") || strings.Contains(string(resp), `"failed"`) {
		t.Fatalf("legacy proposal kind was not migrated: %s", resp)
	}
	if !strings.Contains(string(resp), `"applied"`) {
		t.Fatalf("response = %s, want status applied", resp)
	}

	// The operator was created by the migrated proposal.
	if _, err := st.GetOperator(context.Background(), "legacy-op"); err != nil {
		t.Fatalf("operator not created: %v", err)
	}

	// The persisted history now uses the canonical kind.
	saved, err := os.ReadFile(filepath.Join(dataDir, "chat.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), `"operator_create"`) {
		t.Fatalf("saved chat history does not use the canonical kind: %s", saved)
	}
	if strings.Contains(string(saved), `"agent_create"`) {
		t.Fatalf("saved chat history still contains the legacy kind: %s", saved)
	}
}

func TestApproveProposalRejects(t *testing.T) {
	dataDir := t.TempDir()
	st := store.NewMemory()
	srv, err := perchline.New(perchline.Options{APIToken: testAPIToken, DataDir: dataDir, MaxConc: 2, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	body, _ := json.Marshal(map[string]any{"id": "gone", "name": "Gone", "prompt": "Do work", "model": "anthropic/claude-sonnet-4-6"})
	seedChatProposal(t, dataDir, perchline.Proposal{
		ID:          "prop_2",
		Kind:        "operator_create",
		Target:      "gone",
		Description: "Create operator gone",
		Body:        json.RawMessage(body),
		Status:      "pending",
	})

	status, resp := doJSON(t, ts, http.MethodPost, "/v2/chat/approve", map[string]any{"proposal_id": "prop_2", "action": "reject"})
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", status, resp)
	}
	if !strings.Contains(string(resp), `"rejected"`) {
		t.Fatalf("response = %s", resp)
	}
	if _, err := st.GetOperator(context.Background(), "gone"); err == nil {
		t.Fatal("operator should not be created when rejected")
	}
}

func TestApproveProposalNotFound(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	status, _ := doJSON(t, ts, http.MethodPost, "/v2/chat/approve", map[string]any{"proposal_id": "nope", "action": "apply"})
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", status)
	}
}

// TestChatCompaction summarizes older turns when the estimated prompt exceeds
// 80% of the model's context window, keeping the verbatim tail.
func TestChatCompaction(t *testing.T) {
	history := make([]map[string]any, 0, 30)
	for i := 0; i < 30; i++ {
		history = append(history, map[string]any{
			"role":       "user",
			"content":    strings.Repeat("some-long-message-", 10), // ~180 chars
			"created_at": "2026-01-01T00:00:00Z",
		})
	}

	var mu sync.Mutex
	callCount := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Tools []map[string]any `json:"tools"`
		}
		_ = json.Unmarshal(body, &req)
		mu.Lock()
		callCount++
		n := callCount
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if n == 1 || len(req.Tools) == 0 {
			// summarization call — return the compacted summary
			w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"SUMMARY-TEXT"}}]}`))
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ack"}}]}`))
	}))
	defer fake.Close()

	dataDir := t.TempDir()
	st := store.NewMemory()
	ctx := context.Background()
	if err := st.CreateProvider(ctx, "fake", perchline.CustomProvider{
		BaseURL:    fake.URL,
		API:        "openai-completions",
		AuthHeader: true,
		APIKeyEnv:  "FAKE_KEY",
		Models:     []perchline.CustomModel{{ID: "tiny", ContextWindow: 200}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSecret(ctx, "FAKE_KEY", "k"); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"messages": history, "proposals": []any{}})
	if err := os.WriteFile(filepath.Join(dataDir, "chat.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}

	srv, err := perchline.New(perchline.Options{APIToken: testAPIToken, DataDir: dataDir, MaxConc: 2, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	payload := map[string]any{"provider": "fake", "model": "tiny", "content": "please continue"}
	bodyIn, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/v2/chat/message", strings.NewReader(string(bodyIn)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	withToken(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	seen, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(seen), "compacted") {
		t.Fatalf("expected a compacted SSE event, got: %s", seen)
	}

	// History on disk: summary stored, messages compacted to the tail.
	got, err := os.ReadFile(filepath.Join(dataDir, "chat.json"))
	if err != nil {
		t.Fatal(err)
	}
	var h struct {
		Summary  string           `json:"summary"`
		Messages []map[string]any `json:"messages"`
	}
	if err := json.Unmarshal(got, &h); err != nil {
		t.Fatal(err)
	}
	if h.Summary != "SUMMARY-TEXT" {
		t.Fatalf("summary = %q, want SUMMARY-TEXT", h.Summary)
	}
	if len(h.Messages) > 8 {
		t.Fatalf("messages after compaction = %d, want <= 8", len(h.Messages))
	}
}
