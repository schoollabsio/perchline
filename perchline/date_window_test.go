package perchline_test

// Date-window conformance for the run-listing filter. The since/before rule
// has one owner — perchline.ParseDateBound — and both store backends must
// answer the same RunQuery identically: the same result set for well-formed
// bounds and the same typed ErrInvalidDateBound error (HTTP 400 with the
// error envelope) for an unparseable one. No filter is ever silently
// disabled by a bound the server cannot parse.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// --- unit tests for the shared helper ---

func TestParseDateBound(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want time.Time // the parsed instant; ignored when wantErr is true
		err  bool
	}{
		{
			name: "canonical UTC RFC 3339",
			in:   "2024-01-05T12:00:00Z",
			want: time.Date(2024, 1, 5, 12, 0, 0, 0, time.UTC),
		},
		{
			name: "RFC 3339 with a non-UTC offset",
			in:   "2024-01-05T12:00:00+02:00",
			want: time.Date(2024, 1, 5, 10, 0, 0, 0, time.UTC),
		},
		{
			name: "zero-padded date-only is UTC midnight",
			in:   "2024-01-05",
			want: time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "non-padded date is rejected",
			in:   "2024-1-5",
			err:  true,
		},
		{
			name: "garbage is rejected",
			in:   "abc",
			err:  true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := perchline.ParseDateBound(tc.in)
			if tc.err {
				if err == nil {
					t.Fatalf("ParseDateBound(%q) = %v, want an error", tc.in, got)
				}
				if !errors.Is(err, perchline.ErrInvalidDateBound) {
					t.Fatalf("ParseDateBound(%q) error %v does not match ErrInvalidDateBound", tc.in, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseDateBound(%q): %v", tc.in, err)
			}
			if !got.Equal(tc.want) {
				t.Fatalf("ParseDateBound(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

// --- fixtures and helpers shared by the HTTP-level tests ---

// dateWindowFixture inserts three runs with fixed, distinct start times on
// one operator, so a date window can be probed against known boundaries:
//
//	run-early 2024-01-05T08:00:00Z
//	run-mid   2024-01-05T10:30:00Z
//	run-late  2024-01-05T14:00:00Z
func dateWindowFixture(t *testing.T, st perchline.Store) {
	t.Helper()
	ctx := context.Background()
	if err := st.CreateOperator(ctx, &perchline.Operator{ID: "op-a", Name: "A", Prompt: "p", Model: "m", Enabled: true, Source: perchline.SourceAPI}); err != nil {
		t.Fatal(err)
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
			t.Fatal(err)
		}
	}
}

// newDateWindowStore returns a fresh store implementation of the given kind
// (memory or sqlite) loaded with the shared fixture.
func newDateWindowStore(t *testing.T, kind string) perchline.Store {
	t.Helper()
	var st perchline.Store
	switch kind {
	case "memory":
		st = store.NewMemory()
	case "sqlite":
		db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
		if err != nil {
			t.Fatal(err)
		}
		st = db
		t.Cleanup(func() { _ = db.Close() })
	default:
		t.Fatalf("unknown store kind %q", kind)
	}
	dateWindowFixture(t, st)
	return st
}

// listRunIDs issues GET on the given path and returns the run ids in the
// response body, sorted, or an empty set when the status is not 200. The
// row order is not part of the cross-store contract, so the tests compare
// sets.
func listRunIDs(t *testing.T, ts *httptest.Server, path string) (int, []string) {
	t.Helper()
	status, body := doJSON(t, ts, http.MethodGet, path, nil)
	if status != http.StatusOK {
		return status, nil
	}
	var runs []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &runs); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(runs))
	for _, r := range runs {
		ids = append(ids, r.ID)
	}
	sort.Strings(ids)
	return status, ids
}

// TestAPIDateWindowQueryParameters pins the user-facing contract of the
// since/before parameters: each well-formed layout filters on instants (not
// on the raw text), and both store backends return the identical result set
// for the same query — the UTC-offset case included, which a raw text
// comparison in SQL used to get wrong.
func TestAPIDateWindowQueryParameters(t *testing.T) {
	all := []string{"run-early", "run-late", "run-mid"}
	tests := []struct {
		name  string
		query string
		want  []string
	}{
		{
			name:  "no date window returns every run",
			query: "",
			want:  all,
		},
		{
			name:  "canonical UTC since is inclusive",
			query: "since=2024-01-05T09:00:00Z",
			want:  []string{"run-late", "run-mid"},
		},
		{
			name:  "RFC 3339 with a non-UTC offset compares instants, not text",
			query: "since=2024-01-05T12:00:00%2B02:00",
			want:  []string{"run-late", "run-mid"},
		},
		{
			name:  "date-only since starts at UTC midnight",
			query: "since=2024-01-05",
			want:  all,
		},
		{
			name:  "before is exclusive: a run starting exactly at the bound is dropped",
			query: "before=2024-01-05T08:00:00Z",
			want:  []string{},
		},
		{
			name:  "a since bound below every stored timestamp returns all runs",
			query: "since=2024-01-01",
			want:  all,
		},
		{
			name:  "a before bound above every stored timestamp returns all runs",
			query: "before=2024-01-06",
			want:  all,
		},
	}
	for _, kind := range []string{"memory", "sqlite"} {
		st := newDateWindowStore(t, kind)
		ts := newAPIServer(t, st, "")
		for _, tc := range tests {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				path := "/v2/runs"
				if tc.query != "" {
					path += "?" + tc.query
				}
				status, ids := listRunIDs(t, ts, path)
				if status != http.StatusOK {
					t.Fatalf("status = %d, want 200", status)
				}
				if len(ids) != len(tc.want) {
					t.Fatalf("%s ids = %v, want %v", kind, ids, tc.want)
				}
				for i := range ids {
					if ids[i] != tc.want[i] {
						t.Fatalf("%s ids = %v, want %v", kind, ids, tc.want)
					}
				}
			})
		}
	}
}

// queryParamSet parses a query string and returns the since/before pair.
func queryParamSet(t *testing.T, query string) (since, before string) {
	t.Helper()
	v, err := url.ParseQuery(query)
	if err != nil {
		t.Fatal(err)
	}
	return v.Get("since"), v.Get("before")
}

// TestAPIDateWindowBackendsAgree is the acceptance-criteria check in one
// place: for every date-window variant, the two backends must answer the
// same RunQuery with the identical result set — or the identical typed error.
func TestAPIDateWindowBackendsAgree(t *testing.T) {
	queries := []string{
		"",
		"since=2024-01-05",
		"since=2024-01-05T09:00:00Z",
		"since=2024-01-05T12:00:00%2B02:00",
		"before=2024-01-05T08:00:00Z",
		"before=2024-01-06",
		"since=2024-01-05&before=2024-01-06",
		// Non-padded and garbage bounds: the same typed error on both backends.
		"since=2024-1-5",
		"before=2024-1-5",
		"since=abc",
		"before=abc",
	}
	for _, q := range queries {
		since, before := queryParamSet(t, q)
		results := map[string]string{}
		for _, kind := range []string{"memory", "sqlite"} {
			st := newDateWindowStore(t, kind)
			runs, err := st.ListRuns(context.Background(), perchline.RunQuery{Since: since, Before: before})
			if err != nil {
				if !errors.Is(err, perchline.ErrInvalidDateBound) {
					t.Fatalf("%s ListRuns(%q): %v, want ErrInvalidDateBound", kind, q, err)
				}
				// The typed error, never a raw error and never a 200 with an
				// unbounded result: both backends agree by failing the same way.
				results[kind] = "error:" + err.Error()
				continue
			}
			ids := make([]string, 0, len(runs))
			for _, r := range runs {
				ids = append(ids, r.ID)
			}
			// The row order is not part of the cross-store contract, so compare
			// sets by sorting the ids.
			sort.Strings(ids)
			results[kind] = fmt.Sprint(ids)
		}
		if results["memory"] != results["sqlite"] {
			t.Fatalf("query %q: memory result %v, sqlite result %v", q, results["memory"], results["sqlite"])
		}
		// An invalid bound must fail on both backends, not filter silently.
		if since == "abc" || since == "2024-1-5" || before == "abc" || before == "2024-1-5" {
			for _, kind := range []string{"memory", "sqlite"} {
				if !strings.HasPrefix(results[kind], "error:") {
					t.Fatalf("query %q: %s returned %v, want the typed ErrInvalidDateBound error", q, kind, results[kind])
				}
			}
		}
	}
}

// TestAPIInvalidDateBoundReturns400 pins the error envelope: an unparseable
// since/before parameter returns 400 with the invalid_date_bound envelope on
// both run-listing endpoints, on both backends. No endpoint returns 200 for
// a bound it cannot parse.
func TestAPIInvalidDateBoundReturns400(t *testing.T) {
	invalid := []string{
		"since=abc",
		"before=abc",
		"since=2024-1-5",
		"before=2024-1-5",
	}
	endpoints := []string{"/v2/runs", "/v2/operators/op-a/runs"}
	for _, kind := range []string{"memory", "sqlite"} {
		st := newDateWindowStore(t, kind)
		ts := newAPIServer(t, st, "")
		for _, ep := range endpoints {
			for _, bad := range invalid {
				t.Run(kind+ep+"?"+bad, func(t *testing.T) {
					status, body := doJSON(t, ts, http.MethodGet, ep+"?"+bad, nil)
					if status != http.StatusBadRequest {
						t.Fatalf("status = %d, want 400 (%s)", status, body)
					}
					var envelope struct {
						Error struct {
							Type    string `json:"type"`
							Message string `json:"message"`
						} `json:"error"`
					}
					if err := json.Unmarshal(body, &envelope); err != nil {
						t.Fatal(err)
					}
					if envelope.Error.Type != "invalid_date_bound" {
						t.Fatalf("envelope type = %q, want invalid_date_bound (%s)", envelope.Error.Type, body)
					}
					if envelope.Error.Message == "" {
						t.Fatalf("envelope has no message (%s)", body)
					}
				})
			}
		}
	}
}
