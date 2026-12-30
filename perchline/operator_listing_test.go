package perchline_test

// Enrichment conformance: the operator listing must make a constant number of
// store calls per request, whatever the operator count — the live numbers come
// from a single batched store call, and the handler only shapes the response.
// The call-counting wrapper below is the test seam: it counts every call that
// reaches the store, and the test asserts the count does not grow with the
// operator count. The old implementation, which made two ListRuns calls per
// operator, fails this test.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// countingStore wraps a Store and counts every call that reaches it, so a test
// can pin that a request makes a constant number of store calls whatever the
// operator count.
type countingStore struct {
	perchline.Store
	mu    sync.Mutex
	calls int
}

func (c *countingStore) count() {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
}

func (c *countingStore) snapshot() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func (c *countingStore) ListOperators(ctx context.Context, opts perchline.ListOpts) ([]*perchline.Operator, error) {
	c.count()
	return c.Store.ListOperators(ctx, opts)
}

func (c *countingStore) GetOperator(ctx context.Context, id string) (*perchline.Operator, error) {
	c.count()
	return c.Store.GetOperator(ctx, id)
}

func (c *countingStore) ListRuns(ctx context.Context, q perchline.RunQuery) ([]*perchline.Run, error) {
	c.count()
	return c.Store.ListRuns(ctx, q)
}

func (c *countingStore) GetRun(ctx context.Context, id string) (*perchline.Run, error) {
	c.count()
	return c.Store.GetRun(ctx, id)
}

func (c *countingStore) ListEvents(ctx context.Context, runID string, afterSeq int) ([]*perchline.RunEvent, error) {
	c.count()
	return c.Store.ListEvents(ctx, runID, afterSeq)
}

func (c *countingStore) RunStats(ctx context.Context, q perchline.RunStatsQuery) (perchline.RunStats, error) {
	c.count()
	return c.Store.RunStats(ctx, q)
}

func (c *countingStore) RunActivity(ctx context.Context, operatorIDs []string) (map[string]*perchline.RunActivity, error) {
	c.count()
	return c.Store.RunActivity(ctx, operatorIDs)
}

func (c *countingStore) ListSecrets(ctx context.Context) ([]perchline.SecretMeta, error) {
	c.count()
	return c.Store.ListSecrets(ctx)
}

func (c *countingStore) ResolveSecret(ctx context.Context, name string) (string, bool) {
	c.count()
	return c.Store.ResolveSecret(ctx, name)
}

func (c *countingStore) ListProviders(ctx context.Context) (map[string]perchline.CustomProvider, error) {
	c.count()
	return c.Store.ListProviders(ctx)
}

func (c *countingStore) GetProvider(ctx context.Context, name string) (*perchline.CustomProvider, error) {
	c.count()
	return c.Store.GetProvider(ctx, name)
}

// TestAPIOperatorListingMakesConstantStoreCalls asserts that GET /v2/operators
// makes the same number of store calls for three operators as for one: the
// enrichment is constant in store calls, and the output is unchanged.
func TestAPIOperatorListingMakesConstantStoreCalls(t *testing.T) {
	base := store.NewMemory()
	counting := &countingStore{Store: base}
	srv, err := perchline.New(perchline.Options{
		DataDir: t.TempDir(), MaxConc: 1, PiBinary: "",
		Store: counting, ReaperInterval: -1,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx := context.Background()
	mustCreate := func(id string) {
		t.Helper()
		if err := base.CreateOperator(ctx, &perchline.Operator{
			ID: id, Name: id, Prompt: "p", Model: "m",
			Enabled: true, Source: perchline.SourceAPI,
		}); err != nil {
			t.Fatal(err)
		}
	}
	seed := func(opID, runID, status string, started time.Time) {
		t.Helper()
		if err := base.InsertRun(ctx, &perchline.Run{
			ID: runID, OperatorID: opID, Trigger: "http",
			Status: status, StartedAt: &started,
		}); err != nil {
			t.Fatal(err)
		}
	}
	list := func() ([]map[string]any, int) {
		t.Helper()
		before := counting.snapshot()
		status, body := doJSON(t, ts, http.MethodGet, "/v2/operators", nil)
		if status != http.StatusOK {
			t.Fatalf("list status = %d (%s)", status, body)
		}
		var views []map[string]any
		if err := json.Unmarshal(body, &views); err != nil {
			t.Fatal(err)
		}
		return views, counting.snapshot() - before
	}

	// One operator, with a running run and a completed run: the view reports
	// running=1 and the completed run (the most recent) as last_run.
	mustCreate("one")
	now := time.Now().UTC()
	seed("one", "one-run-1", perchline.StatusRunning, now)
	seed("one", "one-run-2", perchline.StatusOK, now.Add(time.Minute))
	views, calls := list()
	if len(views) != 1 {
		t.Fatalf("views len = %d, want 1", len(views))
	}
	if v, _ := views[0]["running"].(float64); v != 1 {
		t.Fatalf("running = %v, want 1", views[0]["running"])
	}
	if lr, _ := views[0]["last_run"].(map[string]any); lr == nil || lr["id"] != "one-run-2" {
		t.Fatalf("last_run = %v, want one-run-2", views[0]["last_run"])
	}

	// Two more operators, no runs: the view reports the zero values, and the
	// call count must not grow. The live numbers come from a single batched
	// store call per request, whatever the operator count.
	mustCreate("two")
	mustCreate("three")
	views, calls2 := list()
	if calls != calls2 {
		t.Fatalf("store calls: 1 operator = %d, 3 operators = %d; the listing must make a constant number of store calls per request", calls, calls2)
	}
	if len(views) != 3 {
		t.Fatalf("views len = %d, want 3", len(views))
	}
	for _, view := range views[1:] {
		if v, _ := view["running"].(float64); v != 0 {
			t.Fatalf("operator %v: running = %v, want 0", view["id"], v)
		}
		if view["last_run"] != nil {
			t.Fatalf("operator %v: last_run = %v, want absent", view["id"], view["last_run"])
		}
	}
}
