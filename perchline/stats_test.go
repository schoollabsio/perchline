package perchline_test

// The /v2/stats endpoint pins the documented keys and the deliberate
// asymmetry: completed_today counts only runs with status "ok", while
// cost_today_usd sums cost over every run started today, whatever its status.
// The roll-up is computed in the store over the whole match set, so the
// endpoint never under-reports past a row cap.
//
// No stats coverage existed before this file: the endpoint had no test at all.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

func TestAPIStats(t *testing.T) {
	st := store.NewMemory()
	ctx := context.Background()

	// op-ok: one completed run today — counted in both numbers.
	// op-fail: one failed run today — its cost is counted, but it is not
	// counted as completed (the asymmetry, deliberately).
	// op-stale: one completed run two days ago — excluded (before the cutoff).
	// op-gone: one completed run today of a soft-deleted operator — excluded.
	mustCreate := func(id string) {
		t.Helper()
		if err := st.CreateOperator(ctx, &perchline.Operator{
			ID: id, Name: id, Prompt: "p", Model: "m",
			Enabled: true, Source: perchline.SourceAPI,
		}); err != nil {
			t.Fatal(err)
		}
	}
	seed := func(opID, runID, status string, cost float64, started time.Time) {
		t.Helper()
		if err := st.InsertRun(ctx, &perchline.Run{
			ID: runID, OperatorID: opID, Trigger: "http",
			Status: status, CostUSD: cost, StartedAt: &started,
		}); err != nil {
			t.Fatal(err)
		}
	}
	mustCreate("ok-op")
	mustCreate("fail-op")
	mustCreate("stale-op")
	mustCreate("gone-op")

	now := time.Now().UTC()
	twoDaysAgo := now.Add(-48 * time.Hour)
	seed("ok-op", "ok-1", perchline.StatusOK, 0.25, now)
	seed("fail-op", "fail-1", perchline.StatusError, 0.5, now)
	seed("stale-op", "stale-1", perchline.StatusOK, 777, twoDaysAgo)
	seed("gone-op", "gone-1", perchline.StatusOK, 999, now)
	if err := st.DeleteOperator(ctx, "gone-op"); err != nil {
		t.Fatal(err)
	}

	ts := newAPIServer(t, st, "")
	status, body := doJSON(t, ts, http.MethodGet, "/v2/stats", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d (%s)", status, body)
	}
	var stats map[string]any
	if err := json.Unmarshal(body, &stats); err != nil {
		t.Fatal(err)
	}

	// The response carries exactly the documented keys, and nothing else.
	if len(stats) != 4 {
		t.Fatalf("stats keys = %v, want exactly running, queued, completed_today, cost_today_usd", stats)
	}
	for _, key := range []string{"running", "queued", "completed_today", "cost_today_usd"} {
		if _, ok := stats[key]; !ok {
			t.Fatalf("stats response missing key %q: %v", key, stats)
		}
	}
	num := func(key string) float64 {
		v, _ := stats[key].(float64)
		return v
	}

	// The idle server reports no live runs.
	if num("running") != 0 || num("queued") != 0 {
		t.Fatalf("idle server: running = %v, queued = %v, want 0 and 0", num("running"), num("queued"))
	}
	// completed_today counts only the "ok" run: the failed run, the run from
	// two days ago, and the deleted operator's run are not counted.
	if num("completed_today") != 1 {
		t.Fatalf("completed_today = %v, want 1", num("completed_today"))
	}
	// cost_today_usd sums every run started today, whatever its status: 0.25 +
	// 0.50. The run from two days ago and the deleted operator's run are
	// excluded.
	if math.Abs(num("cost_today_usd")-0.75) > 1e-9 {
		t.Fatalf("cost_today_usd = %v, want 0.75", num("cost_today_usd"))
	}
}

// TestAPIStatsUncappedByConstruction pins the point of the roll-up: the
// endpoint reports the whole match set, not a truncated slice. A day with more
// runs than any listing limit still reports every run and the exact summed
// cost — the old handler loaded at most 10,000 rows and silently capped the
// totals past that.
func TestAPIStatsUncappedByConstruction(t *testing.T) {
	st := store.NewMemory()
	ctx := context.Background()
	if err := st.CreateOperator(ctx, &perchline.Operator{
		ID: "bulk-op", Name: "bulk-op", Prompt: "p", Model: "m",
		Enabled: true, Source: perchline.SourceAPI,
	}); err != nil {
		t.Fatal(err)
	}

	// 250 completed runs today, each costing 0.001 * (i+1): a listing limit
	// would truncate, the roll-up must not.
	today := time.Now().UTC()
	var wantCost float64
	for i := 0; i < 250; i++ {
		cost := 0.001 * float64(i+1)
		wantCost += cost
		if err := st.InsertRun(ctx, &perchline.Run{
			ID:         fmt.Sprintf("bulk-%03d", i),
			OperatorID: "bulk-op",
			Trigger:    "http",
			Status:     perchline.StatusOK,
			CostUSD:    cost,
			StartedAt:  &today,
		}); err != nil {
			t.Fatal(err)
		}
	}

	ts := newAPIServer(t, st, "")
	status, body := doJSON(t, ts, http.MethodGet, "/v2/stats", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d (%s)", status, body)
	}
	var stats map[string]any
	if err := json.Unmarshal(body, &stats); err != nil {
		t.Fatal(err)
	}
	if v, _ := stats["completed_today"].(float64); v != 250 {
		t.Fatalf("completed_today = %v, want 250", v)
	}
	if v, _ := stats["cost_today_usd"].(float64); math.Abs(v-wantCost) > 1e-9 {
		t.Fatalf("cost_today_usd = %v, want %v", v, wantCost)
	}
}
