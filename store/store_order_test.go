package store_test

// Ordering conformance: both Store implementations must return ListRuns in
// exactly the same order, so "the most recent run" is the same run whichever
// store is injected. The rule (defined once in store/order.go) is:
//
//   - results are ordered by start time, most recent first;
//   - runs with no start time sort last;
//   - ties on start time are broken by id, descending.
//
// Every scenario inserts runs in an order deliberately opposite to their
// timestamps, so a store that answers by insertion order (or by raw string
// order over trimmed timestamps) fails here.

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"

	_ "modernc.org/sqlite"
)

// utcAt builds a UTC timestamp with whole-second precision plus the given
// fractional seconds, in nanoseconds.
func utcAt(second int64, nano int64) *time.Time {
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	t := base.Add(time.Duration(second)*time.Second + time.Duration(nano))
	return &t
}

// listRunIDs inserts the runs under the given operator (in slice order) and
// returns the ids in the order the store returned them. Calling it twice with
// the same operator id re-lists the runs already stored.
func listRunIDs(t *testing.T, st perchline.Store, opID string, runs []*perchline.Run, q perchline.RunQuery) []string {
	t.Helper()
	ctx := context.Background()
	if err := st.CreateOperator(ctx, newTestOperator(opID)); err != nil && !errors.Is(err, perchline.ErrOperatorConflict) {
		t.Fatalf("create operator: %v", err)
	}
	for _, r := range runs {
		r.OperatorID = opID
		if err := st.InsertRun(ctx, r); err != nil {
			t.Fatalf("insert run %q: %v", r.ID, err)
		}
	}
	got, err := st.ListRuns(ctx, q)
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	out := make([]string, 0, len(got))
	for _, r := range got {
		out = append(out, r.ID)
	}
	return out
}

func assertIDOrder(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("ListRuns returned %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("ListRuns order = %v, want %v", got, want)
		}
	}
}

// TestStoreConformanceListRunsMostRecentFirst: the two stores must disagree on
// nothing — the run with the latest start time always comes first, even when
// it was inserted before an earlier run. A Limit applied to the correctly
// ordered result really returns the first row.
func TestStoreConformanceListRunsMostRecentFirst(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()

			// Insert run "a" (10:00:05) first, then run "b" (10:00:01):
			// insertion order and chronological order disagree.
			runs := []*perchline.Run{
				{ID: "a", Trigger: "http", Status: perchline.StatusRunning, StartedAt: utcAt(5, 0)},
				{ID: "b", Trigger: "http", Status: perchline.StatusRunning, StartedAt: utcAt(1, 0)},
			}
			got := listRunIDs(t, st, "order-op", runs, perchline.RunQuery{OperatorID: "order-op"})
			assertIDOrder(t, got, []string{"a", "b"})

			// The limit applies to the correctly ordered result: Limit 1
			// returns the run with the latest start time, not the last run
			// inserted.
			got = listRunIDs(t, st, "order-op", nil, perchline.RunQuery{OperatorID: "order-op", Limit: 1})
			assertIDOrder(t, got, []string{"a"})

			// A limit larger than the result returns everything, in order.
			got = listRunIDs(t, st, "order-op", nil, perchline.RunQuery{OperatorID: "order-op", Limit: 10})
			assertIDOrder(t, got, []string{"a", "b"})
		})
	}
}

// TestStoreConformanceListRunsFractionalOrder: two runs in the same second
// whose only difference is the fractional part. The run that started later
// (…05.500) must come first, on both stores — trimmed fractional digits must
// never flip the order (a "." vs digit comparison trap in the stored form).
func TestStoreConformanceListRunsFractionalOrder(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()

			// Insert the later-starting run first: chronological and
			// insertion order disagree again.
			runs := []*perchline.Run{
				{ID: "f-late", Trigger: "http", Status: perchline.StatusRunning, StartedAt: utcAt(5, 500_000_000)},
				{ID: "f-early", Trigger: "http", Status: perchline.StatusRunning, StartedAt: utcAt(5, 0)},
			}
			got := listRunIDs(t, st, "frac-op", runs, perchline.RunQuery{OperatorID: "frac-op"})
			assertIDOrder(t, got, []string{"f-late", "f-early"})
		})
	}
}

// TestStoreConformanceListRunsNoStartLast: a run with no start time has one
// defined position — last — on both stores, ahead of nothing and behind every
// timed run, whatever the insertion order.
func TestStoreConformanceListRunsNoStartLast(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()

			runs := []*perchline.Run{
				{ID: "no-start-1", Trigger: "http", Status: perchline.StatusRunning},
				{ID: "timed", Trigger: "http", Status: perchline.StatusRunning, StartedAt: utcAt(5, 0)},
				{ID: "no-start-2", Trigger: "http", Status: perchline.StatusRunning},
			}
			got := listRunIDs(t, st, "nostart-op", runs, perchline.RunQuery{OperatorID: "nostart-op"})
			// The timed run comes first; the two untimed runs sort last,
			// broken by id, descending ("no-start-2" > "no-start-1").
			assertIDOrder(t, got, []string{"timed", "no-start-2", "no-start-1"})
		})
	}
}

// TestStoreConformanceListRunsTieBreakByID: two runs that share a start time
// are broken by id, descending, on both stores — the order is total, so the
// "most recent run" is well defined even when timestamps tie.
func TestStoreConformanceListRunsTieBreakByID(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()

			same := utcAt(5, 0)
			runs := []*perchline.Run{
				{ID: "t-1", Trigger: "http", Status: perchline.StatusRunning, StartedAt: same},
				{ID: "t-2", Trigger: "http", Status: perchline.StatusRunning, StartedAt: same},
				{ID: "t-3", Trigger: "http", Status: perchline.StatusRunning, StartedAt: same},
			}
			got := listRunIDs(t, st, "tie-op", runs, perchline.RunQuery{OperatorID: "tie-op"})
			assertIDOrder(t, got, []string{"t-3", "t-2", "t-1"})

			// A limit on a tied result returns the highest ids, in order.
			got = listRunIDs(t, st, "tie-op", nil, perchline.RunQuery{OperatorID: "tie-op", Limit: 2})
			assertIDOrder(t, got, []string{"t-3", "t-2"})
		})
	}
}

// TestStoreConformanceListRunsCutoffBoundary: since/before cutoffs are
// compared as instants, not as raw strings, on both stores. A cutoff expressed
// with fewer fractional digits than the stored value (the zero-trimmed form a
// user may type by hand) must include a run that started exactly at the
// cutoff — a "."-vs-"Z" string comparison would drop it.
func TestStoreConformanceListRunsCutoffBoundary(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()

			runs := []*perchline.Run{
				{ID: "at-cutoff", Trigger: "http", Status: perchline.StatusRunning, StartedAt: utcAt(2, 0)},
				{ID: "before-cutoff", Trigger: "http", Status: perchline.StatusRunning, StartedAt: utcAt(1, 999_999_999)},
				{ID: "after-cutoff", Trigger: "http", Status: perchline.StatusRunning, StartedAt: utcAt(2, 500_000_000)},
			}
			// The cutoff is inclusive: both runs at or after 10:00:02 remain,
			// ordered by start time, most recent first; the earlier run is
			// filtered out.
			got := listRunIDs(t, st, "cut-op", runs, perchline.RunQuery{OperatorID: "cut-op", Since: "2026-01-01T10:00:02Z"})
			assertIDOrder(t, got, []string{"after-cutoff", "at-cutoff"})

			// A date-only cutoff keeps every run started on that day, newest
			// first, on both stores.
			listed, err := st.ListRuns(context.Background(), perchline.RunQuery{OperatorID: "cut-op", Since: "2026-01-01"})
			if err != nil {
				t.Fatalf("ListRuns date-only: %v", err)
			}
			if len(listed) != 3 || listed[0].ID != "after-cutoff" || listed[1].ID != "at-cutoff" || listed[2].ID != "before-cutoff" {
				t.Fatalf("date-only cutoff returned %+v, want all three runs, newest first", listed)
			}
		})
	}
}

// TestSQLiteLegacyTimestampsNormalizeOnOpen covers the upgrade path: an
// existing database holds timestamps in the legacy zero-trimmed form, which
// does not compare lexicographically in chronological order. Reopening the
// store must not silently reorder or make run history unreadable: the
// normalization on open rewrites legacy rows into the canonical form, and
// both the raw column and the store's own ordering are chronological.
func TestSQLiteLegacyTimestampsNormalizeOnOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	ctx := context.Background()

	// Create a database with one run per timestamp shape.
	st, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := st.CreateOperator(ctx, newTestOperator("legacy")); err != nil {
		t.Fatalf("create operator: %v", err)
	}
	if err := st.InsertRun(ctx, &perchline.Run{ID: "a", OperatorID: "legacy", Trigger: "http", Status: perchline.StatusRunning, StartedAt: utcAt(5, 0)}); err != nil {
		t.Fatalf("insert run a: %v", err)
	}
	if err := st.InsertRun(ctx, &perchline.Run{ID: "b", OperatorID: "legacy", Trigger: "http", Status: perchline.StatusRunning, StartedAt: utcAt(5, 500_000_000)}); err != nil {
		t.Fatalf("insert run b: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Downgrade the stored values to the legacy zero-trimmed form, the way an
	// old write would have left them.
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open raw: %v", err)
	}
	defer raw.Close()
	if _, err := raw.Exec("UPDATE runs SET started_at='2026-01-01T10:00:05Z' WHERE id='a'"); err != nil {
		t.Fatalf("downgrade a: %v", err)
	}
	if _, err := raw.Exec("UPDATE runs SET started_at='2026-01-01T10:00:05.5Z' WHERE id='b'"); err != nil {
		t.Fatalf("downgrade b: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw: %v", err)
	}

	// Reopen: the normalization on open must rewrite the legacy rows, and the
	// ordering must be chronological (b, the later fractional part, first)
	// on both the raw column and the store's own result.
	st, err = store.OpenSQLite(path)
	if err != nil {
		t.Fatalf("reopen sqlite: %v", err)
	}
	defer st.Close()

	got, err := st.ListRuns(ctx, perchline.RunQuery{OperatorID: "legacy"})
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(got) != 2 || got[0].ID != "b" || got[1].ID != "a" {
		ids := make([]string, 0, len(got))
		for _, r := range got {
			ids = append(ids, r.ID)
		}
		t.Fatalf("ListRuns after upgrade = %v, want [b a]", ids)
	}

	// The values read back are the instants that were stored, to the
	// nanosecond: nothing was lost or shifted by the rewrite.
	if got[0].StartedAt == nil || !got[0].StartedAt.Equal(*utcAt(5, 500_000_000)) {
		t.Fatalf("run b started_at = %v, want 10:00:05.500", got[0].StartedAt)
	}
	if got[1].StartedAt == nil || !got[1].StartedAt.Equal(*utcAt(5, 0)) {
		t.Fatalf("run a started_at = %v, want 10:00:05.000", got[1].StartedAt)
	}

	// The column itself now holds the canonical form, so the ORDER BY (and
	// the indexes on it) see a chronological order.
	var stored string
	if err := raw2Query(t, path, "SELECT started_at FROM runs WHERE id='b'", &stored); err != nil {
		t.Fatalf("read stored started_at: %v", err)
	}
	if stored != "2026-01-01T10:00:05.500000000Z" {
		t.Fatalf("stored started_at = %q, want the canonical fixed-width form", stored)
	}
}

// raw2Query opens the database file directly and scans one column of one row.
func raw2Query(t *testing.T, path, query string, dest *string) error {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		return err
	}
	defer db.Close()
	return db.QueryRow(query).Scan(dest)
}
