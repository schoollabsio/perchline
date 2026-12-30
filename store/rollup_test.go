// Roll-up and batched-activity conformance: the new RunStore methods must
// answer identically on both implementations. The roll-up is uncapped by
// construction — the filter type has no Limit field, so the totals are never
// silently truncated by a row cap — and both methods exclude runs of a missing
// or soft-deleted operator, exactly as ListRuns does.
package store_test

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/schoollabsio/perchline/perchline"
)

// TestStoreConformanceRunStats pins the roll-up on both implementations: the
// totals are computed over the whole match set (uncapped by construction —
// the filter type has no Limit field), the status asymmetry is deliberate
// (cost sums every run, the completed count only the "ok" ones), and runs of
// a missing or soft-deleted operator are excluded, exactly as in ListRuns.
func TestStoreConformanceRunStats(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			if err := st.CreateOperator(ctx, newTestOperator("stats-op")); err != nil {
				t.Fatal(err)
			}

			// Seed 250 runs on one day: 100 ok, 100 error, 50 running, each
			// with a distinct cost. The listing is capped — a limit of 100
			// truncates — but the roll-up is not.
			day := time.Date(2030, 1, 15, 0, 0, 0, 0, time.UTC)
			var wantTotal, wantCompleted int
			var wantCost float64
			for i := 0; i < 250; i++ {
				var status string
				switch {
				case i < 100:
					status = perchline.StatusOK
				case i < 200:
					status = perchline.StatusError
				default:
					status = perchline.StatusRunning
				}
				cost := 0.001 * float64(i+1)
				started := day.Add(time.Duration(i) * time.Minute)
				if err := st.InsertRun(ctx, &perchline.Run{
					ID:         fmt.Sprintf("stats-%03d", i),
					OperatorID: "stats-op",
					Trigger:    "http",
					Status:     status,
					CostUSD:    cost,
					StartedAt:  &started,
				}); err != nil {
					t.Fatal(err)
				}
				wantTotal++
				if status == perchline.StatusOK {
					wantCompleted++
				}
				wantCost += cost
			}

			// The listing is capped: 250 runs on the day, but a limit of 100
			// truncates the result.
			listed, err := st.ListRuns(ctx, perchline.RunQuery{OperatorID: "stats-op", Limit: 100})
			if err != nil {
				t.Fatal(err)
			}
			if len(listed) != 100 {
				t.Fatalf("ListRuns with limit 100 returned %d runs, want 100", len(listed))
			}

			// The roll-up is uncapped by construction: it reports all 250 and
			// the exact summed cost. The asymmetry is deliberate: the 150
			// non-ok runs contribute their cost, but are not counted as
			// completed.
			got, err := st.RunStats(ctx, perchline.RunStatsQuery{Since: "2030-01-15"})
			if err != nil {
				t.Fatal(err)
			}
			if got.Total != 250 {
				t.Fatalf("RunStats total = %d, want 250", got.Total)
			}
			if got.Completed != 100 {
				t.Fatalf("RunStats completed = %d, want 100", got.Completed)
			}
			if math.Abs(got.CostUSD-wantCost) > 1e-9 {
				t.Fatalf("RunStats cost = %v, want %v", got.CostUSD, wantCost)
			}

			// Runs before the cutoff are excluded, and a run of a soft-deleted
			// operator is invisible to the roll-up, exactly as in ListRuns.
			if err := st.CreateOperator(ctx, newTestOperator("gone-op")); err != nil {
				t.Fatal(err)
			}
			yesterday := day.AddDate(0, 0, -1)
			if err := st.InsertRun(ctx, &perchline.Run{
				ID: "stale-1", OperatorID: "stats-op", Trigger: "http",
				Status: perchline.StatusOK, CostUSD: 777, StartedAt: &yesterday,
			}); err != nil {
				t.Fatal(err)
			}
			if err := st.InsertRun(ctx, &perchline.Run{
				ID: "gone-1", OperatorID: "gone-op", Trigger: "http",
				Status: perchline.StatusOK, CostUSD: 999, StartedAt: &day,
			}); err != nil {
				t.Fatal(err)
			}
			if err := st.DeleteOperator(ctx, "gone-op"); err != nil {
				t.Fatal(err)
			}
			got, err = st.RunStats(ctx, perchline.RunStatsQuery{Since: "2030-01-15"})
			if err != nil {
				t.Fatal(err)
			}
			if got.Total != 250 || got.Completed != 100 || math.Abs(got.CostUSD-wantCost) > 1e-9 {
				t.Fatalf("a run before the cutoff or of a deleted operator leaked into the roll-up: %+v", got)
			}
		})
	}
}

// TestStoreConformanceRunActivity pins the batched method on both
// implementations: it returns the same counts and the same latest run that the
// per-operator ListRuns pairing produced, in one call, and it excludes runs of
// a missing or soft-deleted operator exactly as ListRuns does.
func TestStoreConformanceRunActivity(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			// Three operators, five runs between them; the third is
			// soft-deleted after seeding, so its runs must stay invisible.
			base := time.Date(2030, 2, 1, 0, 0, 0, 0, time.UTC)
			seed := func(opID, runID, status string, minute int) {
				t.Helper()
				started := base.Add(time.Duration(minute) * time.Minute)
				if err := st.InsertRun(ctx, &perchline.Run{
					ID: runID, OperatorID: opID, Trigger: "http",
					Status: status, StartedAt: &started,
				}); err != nil {
					t.Fatal(err)
				}
			}
			for _, op := range []string{"act-a", "act-b", "act-gone"} {
				if err := st.CreateOperator(ctx, newTestOperator(op)); err != nil {
					t.Fatal(err)
				}
			}
			seed("act-a", "a-run-1", perchline.StatusRunning, 0)
			seed("act-a", "a-run-2", perchline.StatusRunning, 1)
			seed("act-a", "a-run-3", perchline.StatusOK, 2)
			seed("act-b", "b-run-1", perchline.StatusError, 3)
			seed("act-gone", "g-run-1", perchline.StatusOK, 4)
			if err := st.DeleteOperator(ctx, "act-gone"); err != nil {
				t.Fatal(err)
			}

			act, err := st.RunActivity(ctx, []string{"act-a", "act-b", "act-gone", "act-ghost"})
			if err != nil {
				t.Fatal(err)
			}

			// Every requested id has an entry, and the counts and the latest
			// run match the per-operator ListRuns pairing on the same store:
			// the batched call returns the same numbers, in one call.
			for _, op := range []string{"act-a", "act-b", "act-gone", "act-ghost"} {
				active, err := st.ListRuns(ctx, perchline.RunQuery{OperatorID: op, Status: perchline.StatusRunning})
				if err != nil {
					t.Fatal(err)
				}
				latest, err := st.ListRuns(ctx, perchline.RunQuery{OperatorID: op, Limit: 1})
				if err != nil {
					t.Fatal(err)
				}
				got := act[op]
				if got == nil {
					t.Fatalf("RunActivity: operator %q has no entry", op)
				}
				if got.Running != len(active) {
					t.Fatalf("RunActivity(%q).Running = %d, want %d", op, got.Running, len(active))
				}
				if len(latest) == 0 {
					if got.LatestRun != nil {
						t.Fatalf("RunActivity(%q).LatestRun = %+v, want nil", op, got.LatestRun)
					}
					continue
				}
				if got.LatestRun == nil {
					t.Fatalf("RunActivity(%q).LatestRun = nil, want %s", op, latest[0].ID)
				}
				if got.LatestRun.ID != latest[0].ID {
					t.Fatalf("RunActivity(%q).LatestRun = %s, want %s", op, got.LatestRun.ID, latest[0].ID)
				}
			}

			// The deleted operator's runs are invisible, and an operator that
			// is not in the registry gets the zero value, never an error.
			if act["act-gone"].Running != 0 || act["act-gone"].LatestRun != nil {
				t.Fatalf("runs of a deleted operator leaked into RunActivity: %+v", act["act-gone"])
			}
			if act["act-ghost"].Running != 0 || act["act-ghost"].LatestRun != nil {
				t.Fatalf("an unknown operator must get the zero value: %+v", act["act-ghost"])
			}

			// An empty request is a no-op, never an error.
			empty, err := st.RunActivity(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(empty) != 0 {
				t.Fatalf("RunActivity(nil) returned %d entries, want 0", len(empty))
			}
		})
	}
}
