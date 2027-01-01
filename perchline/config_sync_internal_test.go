package perchline

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The rules these tests pin down: the agents.yaml snapshot is a derived mirror
// of the store, and a provider edit cannot add, remove, or re-schedule an
// operator. Re-arming on a provider path would unregister and recreate cron
// entries and interval tickers, so a provider-only write could delay or skip
// scheduled runs. Provider mutations must therefore stay on the snapshot-only
// path, while operator mutations keep re-arming.

// probeStore is a minimal in-package Store: maps of operators and providers.
type probeStore struct {
	mu        sync.Mutex
	operators []*Operator
	providers map[string]CustomProvider
}

func (s *probeStore) CreateOperator(ctx context.Context, a *Operator) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, existing := range s.operators {
		if existing.ID == a.ID {
			s.operators[i] = a
			return nil
		}
	}
	s.operators = append(s.operators, a)
	return nil
}
func (s *probeStore) GetOperator(ctx context.Context, id string) (*Operator, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.operators {
		if a.ID == id && !a.Deleted() {
			return a, nil
		}
	}
	return nil, ErrOperatorNotFound
}
func (s *probeStore) UpdateOperator(ctx context.Context, a *Operator) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, existing := range s.operators {
		if existing.ID == a.ID {
			s.operators[i] = a
			return nil
		}
	}
	return ErrOperatorNotFound
}
func (s *probeStore) DeleteOperator(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, a := range s.operators {
		if a.ID == id {
			now := time.Now().UTC()
			a.DeletedAt = &now
			s.operators[i] = a
			return nil
		}
	}
	return ErrOperatorNotFound
}
func (s *probeStore) ListOperators(ctx context.Context, opts ListOpts) ([]*Operator, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Operator, len(s.operators))
	copy(out, s.operators)
	return out, nil
}

func (s *probeStore) ListProviders(ctx context.Context) (map[string]CustomProvider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]CustomProvider, len(s.providers))
	for k, v := range s.providers {
		out[k] = v
	}
	return out, nil
}
func (s *probeStore) GetProvider(ctx context.Context, name string) (*CustomProvider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.providers[name]
	if !ok {
		return nil, ErrProviderNotFound
	}
	return &p, nil
}
func (s *probeStore) CreateProvider(ctx context.Context, name string, p CustomProvider) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.providers[name]; ok {
		return ErrProviderConflict
	}
	s.providers[name] = p
	return nil
}
func (s *probeStore) UpdateProvider(ctx context.Context, name string, p CustomProvider) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.providers[name]; !ok {
		return ErrProviderNotFound
	}
	s.providers[name] = p
	return nil
}
func (s *probeStore) DeleteProvider(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.providers[name]; !ok {
		return ErrProviderNotFound
	}
	delete(s.providers, name)
	return nil
}

func (s *probeStore) InsertRun(ctx context.Context, r *Run) error { return nil }
func (s *probeStore) GetRun(ctx context.Context, id string) (*Run, error) {
	return nil, nil
}
func (s *probeStore) UpdateRun(ctx context.Context, r *Run) error { return nil }
func (s *probeStore) ListRuns(ctx context.Context, q RunQuery) ([]*Run, error) {
	return nil, nil
}
func (s *probeStore) SetContainerID(ctx context.Context, runID, id string) error {
	return nil
}
func (s *probeStore) AppendEvent(ctx context.Context, e *RunEvent) error { return nil }
func (s *probeStore) ListEvents(ctx context.Context, runID string, afterSeq int) ([]*RunEvent, error) {
	return nil, nil
}
func (s *probeStore) ListSecrets(ctx context.Context) ([]SecretMeta, error) {
	return nil, nil
}
func (s *probeStore) ResolveSecret(ctx context.Context, name string) (string, bool) {
	return "", false
}
func (s *probeStore) SeedSecret(ctx context.Context, name, value string) error { return nil }
func (s *probeStore) SetSecret(ctx context.Context, name, value string) error  { return nil }
func (s *probeStore) DeleteSecret(ctx context.Context, name string) error      { return nil }

// newScheduleProbe builds a Server over a stub store and a real scheduler, seeded
// internalTestToken is the shared API token the probe servers accept. These tests
// are about the agents.yaml snapshot, not the auth, so the credential is a fixed
// value that requestServer attaches to every call.
const internalTestToken = "perchline-internal-test-token"

// newScheduleProbe builds a server with two providers and one cron-scheduled
// operator, and returns it together with the path of its agents.yaml snapshot. The
// schedule is armed before the test runs, so a re-arm has something to disturb.
func newScheduleProbe(t *testing.T) (*Server, string) {
	t.Helper()
	ctx := context.Background()
	dataDir := t.TempDir()
	st := &probeStore{
		operators: []*Operator{{
			ID:       "daily-digest",
			Name:     "Daily digest",
			Prompt:   "summarize",
			Model:    "gpt-test",
			Provider: "openai",
			Enabled:  true,
			Schedule: &Schedule{Cron: "0 9 * * *", Input: "run"},
		}},
		providers: map[string]CustomProvider{
			"openai": {BaseURL: "https://api.openai.com/v1", API: "openai-completions", APIKeyEnv: "OPENAI_API_KEY", Models: []CustomModel{{ID: "gpt-test", Name: "GPT Test"}}},
			"acme":   {BaseURL: "https://acme.example/v1", API: "openai-completions", APIKeyEnv: "ACME_API_KEY", Models: []CustomModel{{ID: "gpt-test", Name: "GPT Test"}}},
		},
	}

	srv := &Server{store: st, apiToken: internalTestToken, opts: Options{DataDir: dataDir, MaxConc: 1}}
	srv.sched = newScheduler(srv)
	srv.configSync = NewConfigSync(st, dataDir, srv.sched)
	t.Cleanup(srv.sched.stop)

	if _, err := srv.configSync.OperatorsFile(ctx); err != nil {
		t.Fatal(err)
	}
	// Arm the schedule so there is a live registration to disturb.
	srv.configSync.rearm(ctx)
	return srv, filepath.Join(dataDir, "agents.yaml")
}

// armedFingerprint reports the scheduler's live registrations: the cron entry
// ids and the interval registration generations currently in force. A re-arm
// tears registrations down and rebuilds them, so any re-arm changes this string.
func armedFingerprint(sched *scheduler) string {
	sched.mu.Lock()
	defer sched.mu.Unlock()
	parts := make([]string, 0, len(sched.cronJob)+len(sched.gens)+len(sched.ticks))
	for id, entry := range sched.cronJob {
		parts = append(parts, "cron "+id+"#"+strconv.Itoa(int(entry)))
	}
	ids := make([]string, 0, len(sched.gens))
	for id := range sched.gens {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		parts = append(parts, "gen "+id+"#"+strconv.Itoa(sched.gens[id]))
	}
	tickIDs := make([]string, 0, len(sched.ticks))
	for id := range sched.ticks {
		tickIDs = append(tickIDs, id)
	}
	sort.Strings(tickIDs)
	for _, id := range tickIDs {
		parts = append(parts, "tick "+id)
	}
	return strings.Join(parts, ";")
}

// requestServer performs a request against the server's router without starting
// the worker pool: these paths only touch the store and the config snapshot. Every
// request carries the shared API token, the way a client of the API must.
func requestServer(t *testing.T, srv *Server, method, path string, body any) int {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	req.Header.Set("Authorization", "Bearer "+internalTestToken)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec.Code
}

// corruptSnapshot overwrites the snapshot file so the test can tell a real
// rewrite from a silent no-op.
func corruptSnapshot(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("# stale snapshot\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestProviderMutationDoesNotRearmSchedules is the regression test for the
// review finding: provider create/update/delete must stay on a snapshot-only
// path, so an operator's cron entry and interval registration survive untouched.
func TestProviderMutationDoesNotRearmSchedules(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		body   any
	}{
		{
			name:   "provider create",
			method: http.MethodPost,
			path:   "/v2/providers",
			body: map[string]any{
				"name": "beta", "base_url": "https://beta.example/v1", "api": "openai-completions",
				"api_key_env": "BETA_API_KEY", "models": []map[string]any{{"id": "gpt-test", "name": "GPT Test"}},
			},
		},
		{
			name:   "provider update",
			method: http.MethodPut,
			path:   "/v2/providers/openai",
			body:   map[string]any{"base_url": "https://moved.example/v2"},
		},
		{
			name:   "provider delete",
			method: http.MethodDelete,
			path:   "/v2/providers/acme",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv, snapshotPath := newScheduleProbe(t)
			before := armedFingerprint(srv.sched)
			corruptSnapshot(t, snapshotPath)

			if code := requestServer(t, srv, tc.method, tc.path, tc.body); code < 200 || code > 299 {
				t.Fatalf("%s %s: status = %d, want 2xx", tc.method, tc.path, code)
			}

			if got := armedFingerprint(srv.sched); got != before {
				t.Errorf("%s re-armed the schedule\nbefore: %s\nafter:  %s", tc.name, before, got)
			}
			if len(srv.sched.cronJob) != 1 {
				t.Errorf("cron entries after %s = %d, want 1", tc.name, len(srv.sched.cronJob))
			}

			raw, err := os.ReadFile(snapshotPath)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), "stale snapshot") {
				t.Fatalf("%s did not rewrite the snapshot: %q", tc.name, raw)
			}
			if !strings.Contains(string(raw), "daily-digest") {
				t.Errorf("%s snapshot lost the operator it should mirror:\n%s", tc.name, raw)
			}
		})
	}
}

// TestProviderProposalDoesNotRearmSchedules covers the same rule on the chat
// approval path, and shows the contrast that keeps the fix honest: an operator
// mutation still re-arms, so the snapshot-only path is a narrowing for
// provider writes rather than a removal of the re-arm.
func TestProviderProposalDoesNotRearmSchedules(t *testing.T) {
	for _, tc := range []struct {
		name   string
		kind   string
		target string
		body   map[string]any
	}{
		{
			name: "provider create proposal",
			kind: ProposalProviderCreate,
			body: map[string]any{
				"name": "beta", "base_url": "https://beta.example/v1", "api": "openai-completions",
				"api_key_env": "BETA_API_KEY", "models": []map[string]any{{"id": "gpt-test", "name": "GPT Test"}},
			},
		},
		{
			name:   "provider update proposal",
			kind:   ProposalProviderUpdate,
			target: "openai",
			body:   map[string]any{"base_url": "https://moved.example/v2"},
		},
		{
			name:   "provider delete proposal",
			kind:   ProposalProviderDelete,
			target: "acme",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, snapshotPath := newScheduleProbe(t)
			before := armedFingerprint(srv.sched)
			corruptSnapshot(t, snapshotPath)

			body, err := json.Marshal(tc.body)
			if err != nil {
				t.Fatal(err)
			}
			p := Proposal{
				ID:          "prop-test-1",
				Kind:        tc.kind,
				Target:      tc.target,
				Description: "move the provider registry",
				CreatedAt:   time.Now().UTC(),
				Body:        body,
			}
			if _, err := srv.executeProposal(context.Background(), p); err != nil {
				t.Fatal(err)
			}

			if got := armedFingerprint(srv.sched); got != before {
				t.Errorf("%s re-armed the schedule\nbefore: %s\nafter:  %s", tc.name, before, got)
			}
			raw, err := os.ReadFile(snapshotPath)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), "stale snapshot") {
				t.Fatalf("%s did not rewrite the snapshot:\n%s", tc.name, raw)
			}

			// The operator path still re-arms: the same request as an operator
			// mutation changes the armed registrations.
			if code := requestServer(t, srv, http.MethodPut, "/v2/operators/daily-digest", map[string]any{"prompt": "revised"}); code != 200 {
				t.Fatalf("operator update: status = %d, want 200", code)
			}
			if got := armedFingerprint(srv.sched); got == before {
				t.Fatal("operator update did not re-arm the schedule; want a fresh registration")
			}
		})
	}
}
