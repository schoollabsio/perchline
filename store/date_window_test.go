package store_test

// Date-window conformance at the store boundary: both implementations of
// perchline.Store must answer the same since/before query with the identical
// result set, and must report an unparseable bound with the same typed
// ErrInvalidDateBound sentinel — never with a silently disabled filter and
// never with a raw driver error.
//
// The fixture uses fixed, whole-second start times so both backends receive
// the same instants:
//
//	run-early 2024-01-05T08:00:00Z
//	run-mid   2024-01-05T10:30:00Z
//	run-late  2024-01-05T14:00:00Z

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/schoollabsio/perchline/perchline"
)

// newDateWindowStore returns a fresh store implementation loaded with the
// shared three-run fixture on operator "op-a".
func newDateWindowStore(t *testing.T, impl storeImpl) perchline.Store {
	t.Helper()
	st, done := impl.open(t)
	t.Cleanup(done)
	ctx := context.Background()
	if err := st.CreateOperator(ctx, newTestOperator("op-a")); err != nil {
		t.Fatalf("create operator: %v", err)
	}
	for _, spec := range []struct {
		id   string
		hour int
		min  int
	}{
		{"run-early", 8, 0},
		{"run-mid", 10, 30},
		{"run-late", 14, 0},
	} {
		started := time.Date(2024, 1, 5, spec.hour, spec.min, 0, 0, time.UTC)
		r := &perchline.Run{ID: spec.id, OperatorID: "op-a", Trigger: "http", Status: perchline.StatusOK, StartedAt: &started}
		if err := st.InsertRun(ctx, r); err != nil {
			t.Fatalf("insert run %s: %v", spec.id, err)
		}
	}
	return st
}

// dateWindowRun lists runs with the given bounds and returns a comparable
// key for the outcome: "error" when the store rejects the query with the
// typed sentinel, otherwise the sorted id set.
func dateWindowRun(t *testing.T, st perchline.Store, since, before string) string {
	t.Helper()
	runs, err := st.ListRuns(context.Background(), perchline.RunQuery{Since: since, Before: before})
	if err != nil {
		if !errors.Is(err, perchline.ErrInvalidDateBound) {
			t.Fatalf("ListRuns(since=%q, before=%q): %v, want ErrInvalidDateBound", since, before, err)
		}
		return "error"
	}
	ids := make([]string, 0, len(runs))
	for _, r := range runs {
		ids = append(ids, r.ID)
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}

// dateWindowCase is one since/before variant and its expected outcome on
// both backends. An empty wantIDs means the query must be rejected with the
// typed sentinel (the non-padded and garbage bounds).
type dateWindowCase struct {
	name     string
	since    string
	before   string
	wantIDs  []string
	want_err bool
}

func TestStoreConformanceDateWindow(t *testing.T) {
	all := []string{"run-early", "run-late", "run-mid"}
	tests := []dateWindowCase{
		{name: "empty bounds mean no filter", wantIDs: all},
		{
			name:    "canonical UTC since is inclusive",
			since:   "2024-01-05T09:00:00Z",
			wantIDs: []string{"run-late", "run-mid"},
		},
		{
			// 12:00:00+02:00 is the instant 10:00:00Z: the comparison must
			// happen on the instant, not on the raw text, which a lexicographic
			// comparison of the raw parameter would get wrong.
			name:    "RFC 3339 with a non-UTC offset compares instants, not text",
			since:   "2024-01-05T12:00:00+02:00",
			wantIDs: []string{"run-late", "run-mid"},
		},
		{
			name:    "zero-padded date-only since starts at UTC midnight",
			since:   "2024-01-05",
			wantIDs: all,
		},
		{
			name:    "since bound below every stored timestamp returns all runs",
			since:   "2024-01-01",
			wantIDs: all,
		},
		{
			name:    "since bound above every stored timestamp returns none",
			since:   "2024-01-06",
			wantIDs: []string{},
		},
		{
			// before is exclusive: a run starting exactly at the bound is dropped.
			name:    "before is exclusive: a run starting exactly at the bound is dropped",
			before:  "2024-01-05T08:00:00Z",
			wantIDs: []string{},
		},
		{
			name:    "before bound above every stored timestamp returns all runs",
			before:  "2024-01-06",
			wantIDs: all,
		},
		{
			name:    "before bound below every stored timestamp returns none",
			before:  "2024-01-01",
			wantIDs: []string{},
		},
		{
			// Non-padded and garbage bounds: the typed sentinel, never a
			// silently disabled filter and never a wrong cutoff.
			name:     "non-padded since is the typed error, not a disabled filter",
			since:    "2024-1-5",
			want_err: true,
		},
		{
			name:     "garbage before is the typed error, not a disabled filter",
			before:   "abc",
			want_err: true,
		},
		{
			name:     "non-padded before is the typed error",
			before:   "2024-1-5",
			want_err: true,
		},
		{
			name:     "garbage since is the typed error",
			since:    "abc",
			want_err: true,
		},
	}

	for _, impl := range conformanceStores(t) {
		st := newDateWindowStore(t, impl)
		for _, tc := range tests {
			t.Run(impl.name+"/"+tc.name, func(t *testing.T) {
				got := dateWindowRun(t, st, tc.since, tc.before)
				if tc.want_err {
					if got != "error" {
						t.Fatalf("ListRuns(since=%q, before=%q) = %v, want the typed ErrInvalidDateBound error", tc.since, tc.before, got)
					}
					return
				}
				want := strings.Join(tc.wantIDs, ",")
				if got != want {
					t.Fatalf("ListRuns(since=%q, before=%q) = %v, want %v", tc.since, tc.before, got, want)
				}
			})
		}
	}
}

// TestStoreConformanceDateWindowCrossBackend is the acceptance-criteria
// check in one place: every since/before variant — the offset case, the
// non-padded date, and the garbage string included — returns an identical
// result set and an identical error on both backends.
func TestStoreConformanceDateWindowCrossBackend(t *testing.T) {
	variants := [][2]string{
		{"", ""},
		{"2024-01-05", ""},
		{"2024-01-05T09:00:00Z", ""},
		{"2024-01-05T12:00:00+02:00", ""},
		{"", "2024-01-05T08:00:00Z"},
		{"", "2024-01-06"},
		{"2024-01-05", "2024-01-06"},
		{"2024-1-5", ""},
		{"", "2024-1-5"},
		{"abc", ""},
		{"", "abc"},
	}
	seen := map[string]string{}
	for _, impl := range conformanceStores(t) {
		st := newDateWindowStore(t, impl)
		for _, v := range variants {
			got := dateWindowRun(t, st, v[0], v[1])
			key := "since=" + v[0] + "&before=" + v[1]
			if prev, ok := seen[key]; ok && prev != got {
				t.Fatalf("query %q: %s returned %v, the other backend returned %v", key, impl.name, prev, got)
			}
			seen[key] = got
		}
	}
	// Every variant must produce an outcome on both backends, and the
	// invalid ones must be the typed error rather than a wrong cutoff.
	for _, v := range variants {
		key := "since=" + v[0] + "&before=" + v[1]
		got := seen[key]
		if v[0] == "abc" || v[1] == "abc" || v[0] == "2024-1-5" || v[1] == "2024-1-5" {
			if got != "error" {
				t.Fatalf("query %q: got %v, want the typed ErrInvalidDateBound error on every backend", key, got)
			}
		}
	}
}
