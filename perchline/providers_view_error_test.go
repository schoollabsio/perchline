package perchline

// The provider view block used to be written six times, and the copies
// disagreed on error handling: the HTTP handlers mapped a store failure to the
// API error envelope, while the proposal and chat-tool paths discarded the
// error and rendered an empty in_use_by or a zero operator count. These tests
// pin the single policy the shared builders own instead: a store failure
// always surfaces as an error result on every path, never as a silently
// empty list or zero count.
//
// The stubs below follow the pattern in http_store_error_test.go: wrap a store
// and inject the configured error from one method, leaving the other calls to
// the wrapped store.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// failingOperatorsStore injects the configured error from the operator read,
// standing in for a Store implementation whose operator list cannot be read.
// The embedded interface makes the remaining store calls fail loudly instead of
// silently returning nothing.
type failingOperatorsStore struct {
	Store
	listErr error
}

func (s *failingOperatorsStore) ListOperators(ctx context.Context, _ ListOpts) ([]*Operator, error) {
	return nil, s.listErr
}

// mapProviderStore is an in-memory provider registry, the read/write surface
// the view builders depend on. Only the provider domain is implemented; the
// embedded nil interface makes any operator, run, or secret call fail loudly.
type mapProviderStore struct {
	Store
	mu        sync.Mutex
	providers map[string]CustomProvider
}

func newMapProviderStore(seed map[string]CustomProvider) *mapProviderStore {
	providers := make(map[string]CustomProvider, len(seed))
	for k, v := range seed {
		providers[k] = v
	}
	return &mapProviderStore{providers: providers}
}

func (s *mapProviderStore) ListProviders(ctx context.Context) (map[string]CustomProvider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]CustomProvider, len(s.providers))
	for k, v := range s.providers {
		out[k] = v
	}
	return out, nil
}

func (s *mapProviderStore) GetProvider(ctx context.Context, name string) (*CustomProvider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.providers[name]
	if !ok {
		return nil, ErrProviderNotFound
	}
	return &p, nil
}

func (s *mapProviderStore) CreateProvider(ctx context.Context, name string, p CustomProvider) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.providers[name]; exists {
		return ErrProviderConflict
	}
	s.providers[name] = p
	return nil
}

func (s *mapProviderStore) UpdateProvider(ctx context.Context, name string, p CustomProvider) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.providers[name]; !ok {
		return ErrProviderNotFound
	}
	s.providers[name] = p
	return nil
}

func (s *mapProviderStore) DeleteProvider(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.providers[name]; !ok {
		return ErrProviderNotFound
	}
	delete(s.providers, name)
	return nil
}

// TestGetHealthToolReportsStoreFailure checks the chat-tool path: when the
// operator list cannot be read, get_health returns the failure result (like
// the other read-only cases) instead of reporting a zero operator count.
func TestGetHealthToolReportsStoreFailure(t *testing.T) {
	srv := &Server{
		store: &failingOperatorsStore{listErr: errors.New("operator list offline")},
		opts:  Options{DataDir: t.TempDir()},
	}
	desc, result := srv.executeChatTool(context.Background(), "get_health", json.RawMessage("{}"), nil, nil)
	if !strings.Contains(desc, "failed to list operators") || !strings.Contains(desc, "operator list offline") {
		t.Fatalf("get_health description = %q, want the store failure", desc)
	}
	m, _ := result.(map[string]any)
	if m == nil {
		t.Fatalf("get_health result = %#v, want an error result map", result)
	}
	if msg, _ := m["error"].(string); !strings.Contains(msg, "operator list offline") {
		t.Fatalf("get_health result = %v, want the store failure surfaced", result)
	}
	if _, ok := m["operators"]; ok {
		t.Fatal("get_health reported an operator count despite the store failure")
	}
}

// TestProviderProposalsSurfaceStoreFailure checks the proposal path: a
// provider create/update proposal runs the mutation, then the shared view
// builder reads the operator list. When that read fails, executeProposal
// returns the error (which the approve endpoint records as a failed proposal)
// instead of returning a result with an empty in_use_by.
func TestProviderProposalsSurfaceStoreFailure(t *testing.T) {
	ctx := context.Background()
	base := newMapProviderStore(map[string]CustomProvider{
		"beta": {BaseURL: "https://beta.example/v1", API: "openai-completions", APIKeyEnv: "BETA_API_KEY", Models: []CustomModel{{ID: "gpt-test", Name: "GPT Test"}}},
	})

	dataDir := t.TempDir()
	st := &failingOperatorsStore{Store: base, listErr: errors.New("operator list offline")}
	srv := &Server{store: st, opts: Options{DataDir: dataDir, MaxConc: 1}}
	srv.sched = newScheduler(srv)
	srv.configSync = NewConfigSync(st, dataDir, srv.sched)
	t.Cleanup(srv.sched.stop)

	t.Run("provider create proposal", func(t *testing.T) {
		body, err := json.Marshal(map[string]any{
			"name": "gamma", "base_url": "https://gamma.example/v1", "api": "openai-completions",
			"api_key_env": "GAMMA_API_KEY", "models": []map[string]any{{"id": "gpt-test", "name": "GPT Test"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = srv.executeProposal(ctx, Proposal{
			ID: "prop_fail_create", Kind: ProposalProviderCreate, Target: "gamma",
			Description: "create gamma", Body: body, Status: ProposalStatusPending,
		})
		if err == nil || !strings.Contains(err.Error(), "operator list offline") {
			t.Fatalf("executeProposal error = %v, want the store failure surfaced", err)
		}
		// The mutation itself was applied; only the view read failed, and the
		// failure is reported rather than hidden behind an empty in_use_by.
		if _, err := base.GetProvider(ctx, "gamma"); err != nil {
			t.Fatalf("provider was not created: %v", err)
		}
	})

	t.Run("provider update proposal", func(t *testing.T) {
		body, err := json.Marshal(map[string]any{"base_url": "https://moved.example/v2"})
		if err != nil {
			t.Fatal(err)
		}
		_, err = srv.executeProposal(ctx, Proposal{
			ID: "prop_fail_update", Kind: ProposalProviderUpdate, Target: "beta",
			Description: "move beta", Body: body, Status: ProposalStatusPending,
		})
		if err == nil || !strings.Contains(err.Error(), "operator list offline") {
			t.Fatalf("executeProposal error = %v, want the store failure surfaced", err)
		}
	})
}

// TestProviderEndpointsSurfaceStoreFailure checks the HTTP half of the policy:
// a store failure on the operator read answers the standard error envelope,
// the same way it did before the view block was consolidated.
func TestProviderEndpointsSurfaceStoreFailure(t *testing.T) {
	ctx := context.Background()
	base := newMapProviderStore(map[string]CustomProvider{
		"beta": {BaseURL: "https://beta.example/v1", API: "openai-completions", APIKeyEnv: "BETA_API_KEY", Models: []CustomModel{{ID: "gpt-test", Name: "GPT Test"}}},
	})
	st := &failingOperatorsStore{Store: base, listErr: errors.New("operator list offline")}

	srv, err := New(Options{DataDir: t.TempDir(), MaxConc: 1, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	do := func(method, path string, body any) (int, []byte) {
		t.Helper()
		var r io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			r = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, ts.URL+path, r)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, data
	}

	// GET /v2/providers: the operator read fails, so the list never renders an
	// empty providers list — the store failure is the answer.
	if status, body := do(http.MethodGet, "/v2/providers", nil); status != http.StatusInternalServerError {
		t.Fatalf("list providers status = %d, want 500 (%s)", status, body)
	} else if !strings.Contains(string(body), "operator list offline") {
		t.Fatalf("list providers body = %s, want the store failure", body)
	}

	// GET /v2/providers/{name}: the provider read succeeds, but the operator
	// read behind the in-use references fails.
	if status, body := do(http.MethodGet, "/v2/providers/beta", nil); status != http.StatusInternalServerError {
		t.Fatalf("get provider status = %d, want 500 (%s)", status, body)
	} else if !strings.Contains(string(body), "operator list offline") {
		t.Fatalf("get provider body = %s, want the store failure", body)
	}

	// PUT /v2/providers/{name}: the update applies, but the view read fails,
	// so the response is the error envelope, not a provider view.
	if status, body := do(http.MethodPut, "/v2/providers/beta", map[string]any{"base_url": "https://moved.example/v2"}); status != http.StatusInternalServerError {
		t.Fatalf("update provider status = %d, want 500 (%s)", status, body)
	} else if !strings.Contains(string(body), "operator list offline") {
		t.Fatalf("update provider body = %s, want the store failure", body)
	}
}
