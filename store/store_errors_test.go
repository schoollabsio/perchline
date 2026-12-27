package store_test

// Store conformance suite: both implementations of the perchline.Store
// interface must return the same typed sentinel errors under the same
// conditions, so no caller can depend on which store is injected.
//
// The typed sentinels (ErrOperatorNotFound, ErrOperatorConflict,
// ErrRunNotFound, ...) are the contract the HTTP layer codes against
// (writeAPIError / NewAPIError map them to status codes), so an ad-hoc
// error string or a raw driver error crossing the Store boundary is a
// bug this suite fails.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// storeImpl pairs a store constructor with the scenario the suite runs.
type storeImpl struct {
	name string
	// open returns a fresh store and a cleanup func.
	open func(t *testing.T) (perchline.Store, func())
}

// conformanceStores returns one entry per Store implementation the suite
// must cover. Adding a new implementation means adding an entry here — the
// scenarios then run against it automatically, so the two (or three) stores
// can never drift apart silently.
func conformanceStores(t *testing.T) []storeImpl {
	t.Helper()
	return []storeImpl{
		{
			name: "memory",
			open: func(t *testing.T) (perchline.Store, func()) {
				return store.NewMemory(), func() {}
			},
		},
		{
			name: "sqlite",
			open: func(t *testing.T) (perchline.Store, func()) {
				path := filepath.Join(t.TempDir(), "test.db")
				st, err := store.OpenSQLite(path)
				if err != nil {
					t.Fatalf("open sqlite: %v", err)
				}
				return st, func() { _ = st.Close() }
			},
		},
	}
}

// newTestOperator returns a minimal enabled operator with the given id.
func newTestOperator(id string) *perchline.Operator {
	return &perchline.Operator{
		ID:      id,
		Name:    "Op " + id,
		Prompt:  "p",
		Model:   "anthropic/claude-sonnet-4-6",
		Enabled: true,
		Source:  perchline.SourceAPI,
	}
}

// TestStoreConformanceDuplicateOperatorCreate: a duplicate CreateOperator
// must return the typed ErrOperatorConflict sentinel (matched via
// errors.Is), never a raw driver error, and must leave the existing record
// untouched.
func TestStoreConformanceDuplicateOperatorCreate(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			a := newTestOperator("dupe")
			if err := st.CreateOperator(ctx, a); err != nil {
				t.Fatalf("create operator: %v", err)
			}
			err := st.CreateOperator(ctx, newTestOperator("dupe"))
			if err == nil {
				t.Fatal("duplicate create returned nil, want ErrOperatorConflict")
			}
			if !errors.Is(err, perchline.ErrOperatorConflict) {
				t.Fatalf("duplicate create error %v (%T) does not match ErrOperatorConflict", err, err)
			}
			// The existing record is unchanged by the failed create.
			got, err := st.GetOperator(ctx, "dupe")
			if err != nil {
				t.Fatalf("get operator: %v", err)
			}
			if got.ID != "dupe" {
				t.Fatalf("operator id = %q, want dupe", got.ID)
			}
		})
	}
}

// TestStoreConformanceUpdateOperatorMissingID: an update on a missing id
// must return ErrOperatorNotFound and must not create the row.
func TestStoreConformanceUpdateOperatorMissingID(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			err := st.UpdateOperator(ctx, newTestOperator("ghost"))
			if err == nil {
				t.Fatal("update on missing id returned nil, want ErrOperatorNotFound")
			}
			if !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("update error %v (%T) does not match ErrOperatorNotFound", err, err)
			}
			// No row may have been materialized by the failed update.
			if _, err := st.GetOperator(ctx, "ghost"); !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("get after failed update: %v, want ErrOperatorNotFound", err)
			}
		})
	}
}

// TestStoreConformanceDuplicateRunInsert: a duplicate InsertRun must return
// the typed ErrRunConflict sentinel (matched via errors.Is), never a raw
// driver error and never a silent overwrite, and must leave the existing run
// (and its listing position) untouched.
func TestStoreConformanceDuplicateRunInsert(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			if err := st.CreateOperator(ctx, newTestOperator("owner")); err != nil {
				t.Fatalf("create operator: %v", err)
			}
			first := &perchline.Run{ID: "r-dupe", OperatorID: "owner", Trigger: "http", Status: perchline.StatusRunning, Output: "first"}
			if err := st.InsertRun(ctx, first); err != nil {
				t.Fatalf("insert run: %v", err)
			}

			err := st.InsertRun(ctx, &perchline.Run{ID: "r-dupe", OperatorID: "owner", Trigger: "http", Status: perchline.StatusRunning, Output: "second"})
			if err == nil {
				t.Fatal("duplicate insert returned nil, want ErrRunConflict")
			}
			if !errors.Is(err, perchline.ErrRunConflict) {
				t.Fatalf("duplicate insert error %v (%T) does not match ErrRunConflict", err, err)
			}

			// The existing record is unchanged by the failed insert.
			got, err := st.GetRun(ctx, "r-dupe")
			if err != nil {
				t.Fatalf("get run: %v", err)
			}
			if got.Output != "first" {
				t.Fatalf("run output = %q, want first (the duplicate must not overwrite)", got.Output)
			}

			// The run appears exactly once in listings: a rejected duplicate
			// never adds a second entry for the same id.
			runs, err := st.ListRuns(ctx, perchline.RunQuery{OperatorID: "owner"})
			if err != nil {
				t.Fatalf("list runs: %v", err)
			}
			seen := 0
			for _, r := range runs {
				if r.ID == "r-dupe" {
					seen++
				}
			}
			if seen != 1 {
				t.Fatalf("ListRuns returned %d entries for r-dupe, want 1", seen)
			}
		})
	}
}

// assertTypedSentinel fails the test unless err matches one of the typed
// sentinels declared in errors.go. A bare driver error crossing the Store
// boundary is the bug this suite exists to catch: it would surface as an HTTP
// 500 carrying an internal message instead of a typed envelope.
func assertTypedSentinel(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected a typed sentinel error, got nil")
	}
	typed := []error{
		perchline.ErrOperatorNotFound,
		perchline.ErrOperatorConflict,
		perchline.ErrProviderNotFound,
		perchline.ErrProviderConflict,
		perchline.ErrProviderInUse,
		perchline.ErrRunNotFound,
		perchline.ErrRunConflict,
	}
	for _, s := range typed {
		if errors.Is(err, s) {
			return
		}
	}
	t.Fatalf("error %v does not match any typed sentinel (a raw driver error leaked across the Store boundary)", err)
}

// TestStoreConformanceInsertRunMissingOperator: a run cannot point at an
// operator that does not exist. Both stores must return the typed
// ErrOperatorNotFound sentinel — never a raw FOREIGN KEY driver error, and
// never a silently accepted orphan run — and must leave no run behind.
func TestStoreConformanceInsertRunMissingOperator(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			err := st.InsertRun(ctx, &perchline.Run{ID: "r-orphan", OperatorID: "ghost-operator", Trigger: "http", Status: perchline.StatusRunning})
			if err == nil {
				t.Fatal("InsertRun under a missing operator returned nil, want ErrOperatorNotFound")
			}
			if !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("InsertRun error %v (%T) does not match ErrOperatorNotFound", err, err)
			}
			assertTypedSentinel(t, err)

			// The rejected insert materializes nothing: the run is not readable
			// and does not appear in any listing.
			if _, err := st.GetRun(ctx, "r-orphan"); !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("get run after a rejected insert: %v, want ErrRunNotFound", err)
			}
			runs, err := st.ListRuns(ctx, perchline.RunQuery{OperatorID: "ghost-operator"})
			if err != nil {
				t.Fatalf("list runs: %v", err)
			}
			if len(runs) != 0 {
				t.Fatalf("ListRuns returned %d runs for a missing operator, want 0", len(runs))
			}
		})
	}
}

// TestStoreConformanceUpdateRunMissingOperator: re-pointing a run at an
// operator that does not exist returns the typed ErrOperatorNotFound on both
// stores, and the stored run is left untouched.
func TestStoreConformanceUpdateRunMissingOperator(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			if err := st.CreateOperator(ctx, newTestOperator("owner")); err != nil {
				t.Fatalf("create operator: %v", err)
			}
			r := &perchline.Run{ID: "r-live", OperatorID: "owner", Trigger: "http", Status: perchline.StatusRunning, Output: "first"}
			if err := st.InsertRun(ctx, r); err != nil {
				t.Fatalf("insert run: %v", err)
			}

			// Re-point the run at an operator that does not exist.
			r.OperatorID = "ghost-operator"
			err := st.UpdateRun(ctx, r)
			if err == nil {
				t.Fatal("UpdateRun under a missing operator returned nil, want ErrOperatorNotFound")
			}
			if !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("UpdateRun error %v (%T) does not match ErrOperatorNotFound", err, err)
			}
			assertTypedSentinel(t, err)

			// The rejected update changed nothing: the run still belongs to its
			// original operator and keeps its recorded output.
			got, err := st.GetRun(ctx, "r-live")
			if err != nil {
				t.Fatalf("get run: %v", err)
			}
			if got.OperatorID != "owner" {
				t.Fatalf("run operator = %q, want owner (the rejected update must not re-point it)", got.OperatorID)
			}
			if got.Output != "first" {
				t.Fatalf("run output = %q, want first", got.Output)
			}
		})
	}
}

// TestStoreConformanceMissingOperatorVersusMissingRun: the two stores must
// answer the same way for the same missing id, whichever domain it belongs
// to. A run under a missing operator is ErrOperatorNotFound; an event under a
// missing run is ErrRunNotFound; neither is a raw driver error.
func TestStoreConformanceMissingOperatorVersusMissingRun(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			if err := st.CreateOperator(ctx, newTestOperator("owner")); err != nil {
				t.Fatalf("create operator: %v", err)
			}
			if err := st.InsertRun(ctx, &perchline.Run{ID: "r-ok", OperatorID: "owner", Trigger: "http", Status: perchline.StatusRunning}); err != nil {
				t.Fatalf("insert run: %v", err)
			}

			// A missing operator id is reported as ErrOperatorNotFound ...
			if err := st.InsertRun(ctx, &perchline.Run{ID: "r-x", OperatorID: "ghost"}); !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("InsertRun under a missing operator: %v, want ErrOperatorNotFound", err)
			}
			// ... while a missing run id is reported as ErrRunNotFound, and the
			// two are never confused for one another.
			if err := st.AppendEvent(ctx, &perchline.RunEvent{RunID: "ghost-run"}); !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("AppendEvent under a missing run: %v, want ErrRunNotFound", err)
			}
			if err := st.SetContainerID(ctx, "ghost-run", "c"); !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("SetContainerID under a missing run: %v, want ErrRunNotFound", err)
			}

			// An event under the run that does exist is accepted, and the run's
			// own id is never mistaken for an operator id.
			if err := st.AppendEvent(ctx, &perchline.RunEvent{RunID: "r-ok", Type: perchline.EventText, Data: "{}"}); err != nil {
				t.Fatalf("append event: %v", err)
			}
			events, err := st.ListEvents(ctx, "r-ok", 0)
			if err != nil {
				t.Fatalf("list events: %v", err)
			}
			if len(events) != 1 {
				t.Fatalf("ListEvents returned %d events, want 1", len(events))
			}
		})
	}
}

// TestStoreConformanceUpdateRunMissingID: an update on a missing run id
// must return the typed ErrRunNotFound sentinel and must not create the row.
func TestStoreConformanceUpdateRunMissingID(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			if err := st.CreateOperator(ctx, newTestOperator("owner")); err != nil {
				t.Fatalf("create operator: %v", err)
			}
			r := &perchline.Run{ID: "ghost", OperatorID: "owner", Trigger: "http", Status: perchline.StatusRunning}
			err := st.UpdateRun(ctx, r)
			if err == nil {
				t.Fatal("update on missing id returned nil, want ErrRunNotFound")
			}
			if !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("update error %v (%T) does not match ErrRunNotFound", err, err)
			}
			// No row may have been materialized by the failed update.
			if _, err := st.GetRun(ctx, "ghost"); !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("get after failed update: %v, want ErrRunNotFound", err)
			}
		})
	}
}

// TestStoreConformanceSetContainerIDMissingRun: SetContainerID on a missing
// run must return ErrRunNotFound (never a silent no-op).
func TestStoreConformanceSetContainerIDMissingRun(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			err := st.SetContainerID(ctx, "ghost", "ctr-1")
			if err == nil {
				t.Fatal("SetContainerID on missing run returned nil, want ErrRunNotFound")
			}
			if !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("SetContainerID error %v (%T) does not match ErrRunNotFound", err, err)
			}
		})
	}
}

// TestStoreConformanceAppendEventMissingRun: AppendEvent on a missing run id
// must return the typed ErrRunNotFound sentinel (never a raw driver error and
// never a silently created event stream) and must record no events.
func TestStoreConformanceAppendEventMissingRun(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			err := st.AppendEvent(ctx, &perchline.RunEvent{RunID: "ghost", Type: perchline.EventText, Data: `{}`})
			if err == nil {
				t.Fatal("AppendEvent on missing run returned nil, want ErrRunNotFound")
			}
			if !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("AppendEvent error %v (%T) does not match ErrRunNotFound", err, err)
			}
			// No event stream may have been materialized by the failed append.
			events, err := st.ListEvents(ctx, "ghost", 0)
			if err != nil {
				t.Fatalf("list events after failed append: %v", err)
			}
			if len(events) != 0 {
				t.Fatalf("ListEvents returned %d events after a failed append, want 0", len(events))
			}
		})
	}
}

// TestStoreConformanceMissingIDLookups: GetRun and GetOperator on a missing
// id must return the typed sentinels, not ad-hoc error strings.
func TestStoreConformanceMissingIDLookups(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			if _, err := st.GetOperator(ctx, "ghost"); !errors.Is(err, perchline.ErrOperatorNotFound) {
				t.Fatalf("GetOperator on missing id: %v, want ErrOperatorNotFound", err)
			}
			if _, err := st.GetRun(ctx, "ghost"); !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("GetRun on missing id: %v, want ErrRunNotFound", err)
			}
		})
	}
}

// TestStoreConformanceHappyPathUpdate: the update and SetContainerID paths
// behave identically on both stores — an update on an existing row applies,
// and an empty incoming container_id preserves the stored one (it must not
// wipe the ID the launcher recorded).
func TestStoreConformanceHappyPathUpdate(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			if err := st.CreateOperator(ctx, newTestOperator("live")); err != nil {
				t.Fatalf("create operator: %v", err)
			}
			if err := st.SetContainerID(ctx, "nope", "ctr"); !errors.Is(err, perchline.ErrRunNotFound) {
				t.Fatalf("SetContainerID on missing run: %v, want ErrRunNotFound", err)
			}

			a := &perchline.Run{ID: "r-live", OperatorID: "live", Trigger: "http", Status: perchline.StatusRunning, ContainerID: "ctr-1"}
			if err := st.InsertRun(ctx, a); err != nil {
				t.Fatalf("insert run: %v", err)
			}

			// Update applies: status and output persist.
			a.Status = perchline.StatusOK
			a.Output = "done"
			if err := st.UpdateRun(ctx, a); err != nil {
				t.Fatalf("update run: %v", err)
			}
			got, err := st.GetRun(ctx, "r-live")
			if err != nil {
				t.Fatalf("get run: %v", err)
			}
			if got.Status != perchline.StatusOK || got.Output != "done" {
				t.Fatalf("run round-trip mismatch: %+v", got)
			}
			if got.ContainerID != "ctr-1" {
				t.Fatalf("container_id = %q, want ctr-1", got.ContainerID)
			}

			// An update carrying an empty container_id preserves the stored one.
			a.Status = perchline.StatusError
			a.ContainerID = ""
			if err := st.UpdateRun(ctx, a); err != nil {
				t.Fatalf("update run: %v", err)
			}
			got, err = st.GetRun(ctx, "r-live")
			if err != nil {
				t.Fatalf("get run: %v", err)
			}
			if got.ContainerID != "ctr-1" {
				t.Fatalf("container_id = %q after empty update, want it preserved as ctr-1", got.ContainerID)
			}
			if got.Status != perchline.StatusError {
				t.Fatalf("status = %q, want error", got.Status)
			}

			// SetContainerID on an existing run applies.
			if err := st.SetContainerID(ctx, "r-live", "ctr-2"); err != nil {
				t.Fatalf("set container id: %v", err)
			}
			got, err = st.GetRun(ctx, "r-live")
			if err != nil {
				t.Fatalf("get run: %v", err)
			}
			if got.ContainerID != "ctr-2" {
				t.Fatalf("container_id = %q, want ctr-2", got.ContainerID)
			}
		})
	}
}
