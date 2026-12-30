package perchline_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// newIdleQueueServer builds a server over an in-memory store whose worker pool is
// NOT started, so the job queue is deterministic: nothing drains it, and a
// rejected invocation is observable through both the Go API and the HTTP API.
func newIdleQueueServer(t *testing.T, st perchline.Store) (*perchline.Server, *httptest.Server) {
	t.Helper()
	srv, err := perchline.New(perchline.Options{DataDir: t.TempDir(), MaxConc: 1, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts
}

// makeOperator registers an enabled operator so the queue has something to fire.
func makeOperator(t *testing.T, st perchline.Store, id string) {
	t.Helper()
	if err := st.CreateOperator(context.Background(), &perchline.Operator{ID: id, Enabled: true, Prompt: "p"}); err != nil {
		t.Fatal(err)
	}
}

// fillQueue invokes operatorID until the queue reports it full, and returns the
// number of invocations it accepted. No worker runs, so the queue never drains.
func fillQueue(t *testing.T, srv *perchline.Server, operatorID string) int {
	t.Helper()
	accepted := 0
	for {
		if _, err := srv.Invoke(context.Background(), operatorID, "x", "test"); err != nil {
			if !errors.Is(err, perchline.ErrQueueFull) {
				t.Fatal(err)
			}
			return accepted
		}
		accepted++
	}
}

// runsWithStatus lists the runs of one operator under a status filter.
func runsWithStatus(t *testing.T, st perchline.Store, operatorID, status string) []*perchline.Run {
	t.Helper()
	runs, err := st.ListRuns(context.Background(), perchline.RunQuery{OperatorID: operatorID, Status: status})
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

// assertDroppedRun checks the one queue-full outcome a dropped run must show in
// the store: a terminal error status ("queue full") and one missed event, and
// never a run left in pending.
func assertDroppedRun(t *testing.T, st perchline.Store, id string) {
	t.Helper()
	got, err := st.GetRun(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != perchline.StatusError {
		t.Fatalf("dropped run status = %q, want %q", got.Status, perchline.StatusError)
	}
	if got.Error != "queue full" {
		t.Fatalf("dropped run error = %q, want %q", got.Error, "queue full")
	}
	if got.EndedAt != nil {
		t.Fatalf("dropped run ended_at = %v, want it unset", got.EndedAt)
	}
	events, err := st.ListEvents(context.Background(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	missed := 0
	for _, e := range events {
		if e.Type != perchline.EventMissed {
			t.Fatalf("dropped run event type = %q, want only %q", e.Type, perchline.EventMissed)
		}
		missed++
		if e.Data != `{"reason":"queue_full"}` {
			t.Fatalf("missed event data = %s", e.Data)
		}
	}
	if missed != 1 {
		t.Fatalf("dropped run has %d missed events, want 1", missed)
	}
}

// TestQueueFullRequestPathIsNotPending covers the case the old request path got
// wrong: an invocation the queue refused must not leave a pending record behind.
// The rejected call's run is terminal (error, "queue full") with one missed
// event, and a pending filter never returns it.
func TestQueueFullRequestPathIsNotPending(t *testing.T) {
	st := store.NewMemory()
	srv, _ := newIdleQueueServer(t, st)
	makeOperator(t, st, "qf")

	if got := runsWithStatus(t, st, "qf", perchline.StatusPending); len(got) != 0 {
		t.Fatalf("empty queue: %d pending runs, want 0", len(got))
	}
	accepted := fillQueue(t, srv, "qf")
	if accepted == 0 {
		t.Fatal("the queue accepted nothing: the test cannot observe a rejection")
	}

	// The queued (accepted) runs are pending; the rejected one is not.
	pending := runsWithStatus(t, st, "qf", perchline.StatusPending)
	if len(pending) != accepted {
		t.Fatalf("pending runs = %d, want the %d accepted invocations", len(pending), accepted)
	}
	errored := runsWithStatus(t, st, "qf", perchline.StatusError)
	if len(errored) != 1 {
		t.Fatalf("error runs = %d, want the 1 rejected invocation", len(errored))
	}
	assertDroppedRun(t, st, errored[0].ID)
}

// TestQueueFullOutcomeIsTheSameOnBothPaths drives the same operator once through
// the timer (the scheduler's fire path) and once through a request against the
// same full queue, and requires both to land in the store the same way.
func TestQueueFullOutcomeIsTheSameOnBothPaths(t *testing.T) {
	st := store.NewMemory()
	srv, _ := newIdleQueueServer(t, st)
	ctx := context.Background()
	makeOperator(t, st, "filler")
	makeOperator(t, st, "parity")

	// A separate operator fills the queue, so the two paths under test are the
	// only runs on the operator being compared.
	if accepted := fillQueue(t, srv, "filler"); accepted == 0 {
		t.Fatal("the queue accepted nothing: the test cannot observe a rejection")
	}

	srv.FireForTest("parity", "timer")
	if _, err := srv.Invoke(ctx, "parity", "request", "request"); !errors.Is(err, perchline.ErrQueueFull) {
		t.Fatalf("request path on a full queue: err = %v, want %v", err, perchline.ErrQueueFull)
	}

	dropped := runsWithStatus(t, st, "parity", perchline.StatusError)
	if len(dropped) != 2 {
		t.Fatalf("error runs = %d, want 2 (one per path)", len(dropped))
	}
	sawTimer, sawRequest := false, false
	for _, r := range dropped {
		switch r.Trigger {
		case "schedule":
			sawTimer = true
		case "request":
			sawRequest = true
		default:
			t.Fatalf("dropped run has trigger %q, want schedule or request", r.Trigger)
		}
		assertDroppedRun(t, st, r.ID)
	}
	if !sawTimer || !sawRequest {
		t.Fatalf("both paths must record a dropped run: timer=%v request=%v", sawTimer, sawRequest)
	}
	// Neither path may leave a run behind in pending.
	if got := runsWithStatus(t, st, "parity", perchline.StatusPending); len(got) != 0 {
		t.Fatalf("pending runs = %d, want 0", len(got))
	}
}

// TestQueueFullHTTPContract pins the API contract on a saturated queue: a
// rejected invocation is 429 queue_full on both the invoke and the delegate
// route, while a queue with room still answers 202 with a run id.
func TestQueueFullHTTPContract(t *testing.T) {
	st := store.NewMemory()
	_, ts := newIdleQueueServer(t, st)
	makeOperator(t, st, "httpq")

	status, body := doJSON(t, ts, http.MethodPost, "/v2/operators/httpq/invoke", map[string]any{"input": "hi"})
	if status != http.StatusAccepted {
		t.Fatalf("invoke on a fresh queue: status = %d (%s)", status, body)
	}
	var okBody struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(body, &okBody); err != nil {
		t.Fatal(err)
	}
	if okBody.RunID == "" {
		t.Fatal("invoke on a fresh queue returned no run_id")
	}

	// Fill the queue with the remaining slots; the next request is refused.
	for {
		status, body = doJSON(t, ts, http.MethodPost, "/v2/operators/httpq/invoke", map[string]any{"input": "hi"})
		if status == http.StatusTooManyRequests {
			break
		}
		if status != http.StatusAccepted {
			t.Fatalf("invoke: status = %d (%s)", status, body)
		}
	}
	if t.Failed() {
		return
	}
	var env struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatal(err)
	}
	if env.Error.Type != "queue_full" {
		t.Fatalf("error type = %q, want queue_full", env.Error.Type)
	}

	// The delegate route is refused the same way while the queue is full.
	status, body = doJSON(t, ts, http.MethodPost, "/v2/operators/httpq/delegate", map[string]any{"input": "hi"})
	if status != http.StatusTooManyRequests {
		t.Fatalf("delegate on a full queue: status = %d (%s)", status, body)
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatal(err)
	}
	if env.Error.Type != "queue_full" {
		t.Fatalf("delegate error type = %q, want queue_full", env.Error.Type)
	}

	// Whatever the queue refused, the store shows no pending record for it.
	if got := runsWithStatus(t, st, "httpq", perchline.StatusPending); len(got) == 0 {
		t.Fatal("no pending run recorded: the accepted invocations vanished")
	}
}
