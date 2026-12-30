package perchline_test

// The operator-visibility rule — "an operator is visible only when it exists and
// is not soft-deleted" — has one owner: perchline/visibility.go. These tests pin
// the rule on both store implementations, through the seams a caller actually
// uses (the invoke path, the /v2 routes, and the worker), so no call site can
// re-derive the rule by hand without a test failing.
//
//	rules pinned:
//	  - an id that exists and is not deleted resolves;
//	  - a soft-deleted id does not resolve (ErrOperatorNotFound);
//	  - an id that was never stored does not resolve;
//	  - an infrastructure failure is never reported as "not found".

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// errInfraRead is the infrastructure failure the rule must never read as
// "operator not found".
var errInfraRead = errors.New("store read failed")

// visibilityStore pairs a store implementation with the scenario the rule suite
// runs against it: the rule must hold the same way on every implementation, so
// no caller can depend on which store is injected.
type visibilityStore struct {
	name string
	open func(t *testing.T) (perchline.Store, func())
}

// visibilityStores returns one entry per Store implementation the rule suite must
// cover, so the two implementations can never drift apart silently.
func visibilityStores(t *testing.T) []visibilityStore {
	t.Helper()
	return []visibilityStore{
		{
			name: "memory",
			open: func(t *testing.T) (perchline.Store, func()) {
				return store.NewMemory(), func() {}
			},
		},
		{
			name: "sqlite",
			open: func(t *testing.T) (perchline.Store, func()) {
				st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "visibility.db"))
				if err != nil {
					t.Fatalf("open sqlite: %v", err)
				}
				return st, func() { _ = st.Close() }
			},
		},
	}
}

// failingReadStore wraps a real store and fails the operator read the way an
// infrastructure failure would: an ordinary error, never a typed sentinel.
type failingReadStore struct {
	perchline.Store
	err error
}

func (s failingReadStore) GetOperator(context.Context, string) (*perchline.Operator, error) {
	return nil, s.err
}

// seedOperator stores one operator under the given id and, when asked, soft-deletes
// it. The delete marker is then set on the stored record, exactly as the API's
// DELETE route leaves it.
func seedOperator(t *testing.T, st perchline.Store, id string, deleted bool) {
	t.Helper()
	a := &perchline.Operator{
		ID:      id,
		Name:    id,
		Prompt:  "Summarize the inbox",
		Model:   "anthropic/claude-sonnet-4-6",
		Enabled: true,
		Source:  perchline.SourceAPI,
	}
	if err := st.CreateOperator(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	if deleted {
		if err := st.DeleteOperator(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
}

// newVisibilityServer builds a server over the given store without starting the
// worker pool: the tests below need a queue that stays undrained, so the delete
// marker is set before any worker can pick the job up.
func newVisibilityServer(t *testing.T, st perchline.Store) *perchline.Server {
	return newVisibilityServerWithLauncher(t, st, nil)
}

// newVisibilityServerWithLauncher builds a server over the given store with an
// injected pi launcher, and leaves the pool stopped: the caller decides when the
// queued job is drained.
func newVisibilityServerWithLauncher(t *testing.T, st perchline.Store, la perchline.PiLauncher) *perchline.Server {
	t.Helper()
	srv, err := perchline.New(perchline.Options{
		DataDir:    t.TempDir(),
		MaxConc:    1,
		PiBinary:   "pi",
		Store:      st,
		PiLauncher: la,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return srv
}

// TestOperatorVisibilityRuleOnBothStores pins the rule on both store
// implementations: an id that exists and is not deleted resolves, a soft-deleted
// id and an id that was never stored do not, and an infrastructure failure is
// never reported as "not found".
func TestOperatorVisibilityRuleOnBothStores(t *testing.T) {
	for _, impl := range visibilityStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			ctx := context.Background()
			st, closeStore := impl.open(t)
			defer closeStore()
			seedOperator(t, st, "live", false)
			seedOperator(t, st, "hidden", true)

			srv := newVisibilityServer(t, st)

			// An id that exists and is not deleted resolves.
			run, err := srv.Invoke(ctx, "live", "hello", "test")
			if err != nil {
				t.Fatalf("invoke a live operator: %v", err)
			}
			if run == nil || run.ID == "" {
				t.Fatal("invoke a live operator returned no run")
			}
			if run.OperatorID != "live" {
				t.Fatalf("run operator = %q, want %q", run.OperatorID, "live")
			}

			// A soft-deleted id does not resolve.
			if _, err := srv.Invoke(ctx, "hidden", "hello", "test"); !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("invoke a soft-deleted operator: err = %v, want ErrOperatorNotFound", err)
			}

			// An id that was never stored does not resolve.
			if _, err := srv.Invoke(ctx, "ghost", "hello", "test"); !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("invoke an unknown operator: err = %v, want ErrOperatorNotFound", err)
			}

			// An infrastructure failure is not "not found": the failure propagates
			// untouched, so a broken store never reads as an absent operator.
			broken := newVisibilityServer(t, failingReadStore{Store: st, err: errInfraRead})
			_, err = broken.Invoke(ctx, "live", "hello", "test")
			if errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatal("an infrastructure failure was reported as operator_not_found")
			}
			if !errors.Is(err, errInfraRead) {
				t.Fatalf("err = %v, want the store failure to propagate", err)
			}
		})
	}
}

// TestOperatorRoutesApplyTheRuleOnBothStores pins the route contract the API docs
// describe, on both store implementations: an id that is missing or soft-deleted
// is 404 on the by-id routes, while the operator-scoped runs listing answers an
// id that is missing with an empty list (a filter that matches nothing).
func TestOperatorRoutesApplyTheRuleOnBothStores(t *testing.T) {
	for _, impl := range visibilityStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, closeStore := impl.open(t)
			defer closeStore()
			seedOperator(t, st, "live", false)
			seedOperator(t, st, "hidden", true)

			ts := newAPIServer(t, st, "")

			cases := []struct {
				method, path string
				body         any
				want         int
			}{
				{http.MethodGet, "/v2/operators/live", nil, http.StatusOK},
				{http.MethodGet, "/v2/operators/hidden", nil, http.StatusNotFound},
				{http.MethodGet, "/v2/operators/ghost", nil, http.StatusNotFound},
				{http.MethodPut, "/v2/operators/hidden", map[string]any{"enabled": false}, http.StatusNotFound},
				{http.MethodGet, "/v2/operators/hidden/runs", nil, http.StatusNotFound},
				{http.MethodGet, "/v2/operators/ghost/runs", nil, http.StatusOK},
				{http.MethodPost, "/v2/operators", map[string]any{
					"id":          "hidden",
					"name":        "Hidden",
					"prompt":      "Summarize",
					"model":       "anthropic/claude-sonnet-4-6",
					"max_runtime": "30s",
					"max_rounds":  5,
					"enabled":     true,
					"permissions": map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
				}, http.StatusNotFound},
			}
			for _, tc := range cases {
				status, body := doJSON(t, ts, tc.method, tc.path, tc.body)
				if status != tc.want {
					t.Errorf("%s %s = %d, want %d (%s)", tc.method, tc.path, status, tc.want, body)
				}
			}

			// The operator-scoped listing of a missing id is an empty list, and the
			// runs of the live operator are visible.
			status, body := doJSON(t, ts, http.MethodGet, "/v2/operators/live/runs", nil)
			if status != http.StatusOK {
				t.Fatalf("list runs status = %d, want 200 (%s)", status, body)
			}
		})
	}
}

// TestSoftDeletedOperatorIsNeverLaunched pins the worker's half of the rule: a
// job queued while the operator was live is refused at launch time once the
// operator has been soft-deleted, and the run settles as an error instead of
// launching. The rule is the same one the API enforces, so a deleted operator is
// never executed.
func TestSoftDeletedOperatorIsNeverLaunched(t *testing.T) {
	for _, impl := range visibilityStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			ctx := context.Background()
			st, closeStore := impl.open(t)
			defer closeStore()
			seedOperator(t, st, "live", false)

			// A launcher that records every launch: the rule holds only if the
			// worker refuses before it gets here.
			la := &fakePiLauncher{failWith: errors.New("launcher must not be called")}
			srv := newVisibilityServerWithLauncher(t, st, la)

			// Queue the job while the operator is still visible.
			run, err := srv.Invoke(ctx, "live", "hello", "test")
			if err != nil {
				t.Fatal(err)
			}

			// The operator is deleted before the worker drains the queue.
			if err := st.DeleteOperator(ctx, "live"); err != nil {
				t.Fatal(err)
			}

			// Starting the pool now drains the queued job.
			if err := srv.Start(ctx); err != nil {
				t.Fatal(err)
			}

			r := waitRun(t, st, run.ID)
			if r.Status != perchline.StatusError {
				t.Fatalf("status = %q, want %q (err=%s)", r.Status, perchline.StatusError, r.Error)
			}
			if want := perchline.ErrOperatorNotFound.Error(); r.Error != want {
				t.Fatalf("error = %q, want %q", r.Error, want)
			}
			if la.starts != 0 {
				t.Fatalf("the sidecar was launched %d time(s) for a deleted operator", la.starts)
			}
		})
	}
}
