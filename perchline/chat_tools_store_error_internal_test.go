package perchline

// Store-failure conformance for the chat tools: when the store's ListOperators
// fails, get_health must return a failure result (the same shape every other
// executeChatTool case uses) instead of reporting a zero count. The stub
// injects the error from the operator-listing path, following the pattern of
// http_store_error_test.go.

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

// failingListOperatorsStore injects the configured error from the
// operator-listing path, standing in for a store whose ListOperators fails.
type failingListOperatorsStore struct {
	Store
	listErr error
}

func (s *failingListOperatorsStore) ListOperators(ctx context.Context, _ ListOpts) ([]*Operator, error) {
	return nil, s.listErr
}

// TestChatToolGetHealthSurfacesStoreFailure pins the failure branch: the tool
// result carries the store error, and no operator count is rendered (the old
// behavior reported a zero count and hid the failure).
func TestChatToolGetHealthSurfacesStoreFailure(t *testing.T) {
	srv := &Server{
		opts:  Options{DataDir: t.TempDir()},
		store: &failingListOperatorsStore{listErr: errors.New("list operators failed")},
	}
	desc, result := srv.executeChatTool(context.Background(), "get_health", json.RawMessage("{}"), &ChatHistory{}, func(string, any) {})
	if desc != "failed to get health: list operators failed" {
		t.Fatalf("description = %q, want the store error", desc)
	}
	m, ok := result.(map[string]any)
	if !ok {
		t.Fatalf("result = %#v, want a map", result)
	}
	if m["error"] != "list operators failed" {
		t.Fatalf("result = %#v, want the store error in the result", result)
	}
	if _, counted := m["operators"]; counted {
		t.Fatalf("result = %#v, want no operator count on a store failure", result)
	}
}

// TestChatToolGetHealthReportsCountOnSuccess pins the success branch: the
// tool reports the operator count, unchanged by the failure-path fix.
func TestChatToolGetHealthReportsCountOnSuccess(t *testing.T) {
	srv := &Server{
		opts: Options{DataDir: t.TempDir()},
		store: &countingStore{
			operators: []*Operator{
				{ID: "one", Name: "One", Provider: "acme", Model: "acme/small", Enabled: true, Source: SourceAPI},
				{ID: "two", Name: "Two", Provider: "acme", Model: "acme/small", Enabled: true, Source: SourceAPI},
			},
		},
	}
	_, result := srv.executeChatTool(context.Background(), "get_health", json.RawMessage("{}"), &ChatHistory{}, func(string, any) {})
	m, ok := result.(map[string]any)
	if !ok {
		t.Fatalf("result = %#v, want a map", result)
	}
	if m["operators"] != 2 {
		t.Fatalf("operators = %v, want 2", m["operators"])
	}
	if m["status"] != "ok" {
		t.Fatalf("status = %v, want ok", m["status"])
	}
}

// countingStore is a Store stub that returns a fixed operator list.
type countingStore struct {
	Store
	operators []*Operator
}

func (s *countingStore) ListOperators(ctx context.Context, _ ListOpts) ([]*Operator, error) {
	return s.operators, nil
}
