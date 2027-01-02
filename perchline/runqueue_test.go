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

// The tests in this file pin the single queue-full outcome owned by the run
// queue (perchline/runqueue.go): a rejected invocation leaves no run in
// pending, the dropped run reaches terminal status error ("queue full") with
// exactly one missed event, and the stored result is identical whether the
// drop arrived from a timer or from an HTTP request.

// newIdleAPIServer builds a server with a memory store and an httptest server
// wrapping its HTTP API, but does NOT start the worker pool, so the 1024-slot
// job channel fills deterministically and stays full.
func newIdleAPIServer(t *testing.T, st perchline.Store) (*perchline.Server, *httptest.Server) {
	t.Helper()
	srv, err := perchline.New(perchline.Options{DataDir: t.TempDir(), MaxConc: 1, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		_ = srv.Stop()
	})
	return srv, ts
}

// listRunsByStatus lists all runs of an operator keyed by their status.
func listRunsByStatus(t *testing.T, st perchline.Store, operatorID string) map[string][]*perchline.Run {
	t.Helper()
	runs, err := st.ListRuns(context.Background(), perchline.RunQuery{OperatorID: operatorID, Limit: 10_000})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]*perchline.Run{}
	for _, r := range runs {
		out[r.Status] = append(out[r.Status], r)
	}
	return out
}

// countMissedEvents returns the events of a run whose type is missed, and
// fails the test if any of them carries the wrong data or the run has any
// other event type mixed in.
func assertDroppedRunShape(t *testing.T, st perchline.Store, r *perchline.Run) {
	t.Helper()
	if r.Status != perchline.StatusError {
		t.Fatalf("dropped run status = %q, want %q", r.Status, perchline.StatusError)
	}
	if r.Error != "queue full" {
		t.Fatalf("dropped run error = %q, want %q", r.Error, "queue full")
	}
	events, err := st.ListEvents(context.Background(), r.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	missed := 0
	for _, e := range events {
		if e.Type != perchline.EventMissed {
			t.Fatalf("dropped run has event type %q, want only missed events", e.Type)
		}
		missed++
		if e.Data != `{"reason":"queue_full"}` {
			t.Fatalf("missed event data = %s, want the queue-full reason", e.Data)
		}
	}
	if missed != 1 {
		t.Fatalf("dropped run has %d missed events, want 1", missed)
	}
}

// TestRequestPathQueueFullLeavesNoPendingRun verifies that an invocation
// rejected because the queue is full never leaves a run in pending: the
// request path returns 429 queue_full, and the run record the rejected
// invocation would have received is settled to terminal error status
// ("queue full") with exactly one missed event. This is the case missing
// before the run queue existed: the rejected request's record used to be
// abandoned in pending forever.
func TestRequestPathQueueFullLeavesNoPendingRun(t *testing.T) {
	st := store.NewMemory()
	_, ts := newIdleAPIServer(t, st)
	if err := st.CreateOperator(context.Background(), &perchline.Operator{ID: "f", Name: "F", Prompt: "p", Model: "m", Enabled: true, Source: perchline.SourceAPI}); err != nil {
		t.Fatal(err)
	}

	// Drive the request path until the queue rejects an invocation. No
	// workers run (idle server), so the 1024-slot channel fills and stays
	// full. The accepting path is unchanged: 202 Accepted with run_id.
	var lastBody []byte
	var lastStatus int
	for i := 0; i < 4096; i++ {
		lastStatus, lastBody = doJSON(t, ts, http.MethodPost, "/v2/operators/f/invoke", map[string]any{"input": "x"})
		if lastStatus == http.StatusTooManyRequests {
			break
		}
		if lastStatus != http.StatusAccepted {
			t.Fatalf("invoke #%d status = %d, want 202 or 429 (%s)", i, lastStatus, lastBody)
		}
	}
	if lastStatus != http.StatusTooManyRequests {
		t.Fatal("queue never filled: expected a 429 rejection")
	}

	// The rejection reports the queue-full envelope.
	var env struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	if err := json.Unmarshal(lastBody, &env); err != nil {
		t.Fatal(err)
	}
	if env.Error.Type != "queue_full" {
		t.Fatalf("error.type = %q, want queue_full", env.Error.Type)
	}

	byStatus := listRunsByStatus(t, st, "f")

	// The accepted attempts are pending; none of them is the rejected
	// invocation (its record is terminal, never left pending).
	pending := byStatus[perchline.StatusPending]
	if len(pending) != 1024 {
		t.Fatalf("pending runs = %d, want 1024 (the accepted invocations)", len(pending))
	}
	for _, r := range pending {
		if r.Status != perchline.StatusPending {
			t.Fatal("a run appears under both pending and error status")
		}
	}

	// Exactly one run reached the rejected invocation's slot: the request
	// whose send failed. It is settled to terminal error ("queue full") with
	// exactly one missed event.
	errored := byStatus[perchline.StatusError]
	if len(errored) != 1 {
		t.Fatalf("error runs = %d, want 1 (the rejected invocation's settled record)", len(errored))
	}
	dropped := errored[0]
	if dropped.Trigger != "http" {
		t.Fatalf("dropped run trigger = %q, want %q", dropped.Trigger, "http")
	}
	assertDroppedRunShape(t, st, dropped)
}

// TestRunQueueFullParityTimerAndRequest drives the same operator once through
// the timer (fire) and once through a request (invoke) against the same full
// queue: both paths record the identical stored outcome for a queue-full drop
// — terminal status error ("queue full") plus exactly one missed event — and
// the request path additionally returns ErrQueueFull to its caller.
func TestRunQueueFullParityTimerAndRequest(t *testing.T) {
	st := store.NewMemory()
	srv, err := perchline.New(perchline.Options{DataDir: t.TempDir(), MaxConc: 1, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ctx := context.Background()
	if err := st.CreateOperator(ctx, &perchline.Operator{ID: "p", Name: "P", Prompt: "p", Model: "m", Enabled: true, Source: perchline.SourceAPI}); err != nil {
		t.Fatal(err)
	}

	// Fill the queue through the request path (no workers, nothing drains
	// it). The call that ends the fill loop is itself rejected; that is the
	// first "fill" drop.
	dropped := 0
	for {
		_, err := srv.Invoke(ctx, "p", "x", "fill")
		if err != nil {
			if errors.Is(err, perchline.ErrQueueFull) {
				dropped++
				break
			}
			t.Fatal(err)
		}
	}

	// The request path rejects: the caller gets ErrQueueFull, and the run is
	// settled to terminal — never left in pending.
	if _, err := srv.Invoke(ctx, "p", "x", "request"); !errors.Is(err, perchline.ErrQueueFull) {
		t.Fatalf("request-path invoke error = %v, want ErrQueueFull", err)
	}
	dropped++
	// The timer path has no caller: fire only records the dropped run.
	srv.FireForTest("p", "y")
	dropped++

	byStatus := listRunsByStatus(t, st, "p")

	// Every accepted invocation is pending; every rejection settled the run.
	if len(byStatus[perchline.StatusPending]) != 1024 {
		t.Fatalf("pending runs = %d, want 1024 (the accepted invocations)", len(byStatus[perchline.StatusPending]))
	}
	if len(byStatus[perchline.StatusError]) != dropped {
		t.Fatalf("error runs = %d, want %d (one per rejected invocation)", len(byStatus[perchline.StatusError]), dropped)
	}

	// In the store, a queue-full drop looks identical whether it arrived from
	// a timer or from an HTTP request: the same terminal status, the same
	// error, and exactly one missed event per dropped run.
	triggers := map[string]int{}
	for _, r := range byStatus[perchline.StatusError] {
		triggers[r.Trigger]++
		assertDroppedRunShape(t, st, r)
	}
	for _, want := range []string{"fill", "request", "schedule"} {
		if triggers[want] != 1 {
			t.Fatalf("dropped runs with trigger %q = %d, want 1", want, triggers[want])
		}
	}
}

// TestRunQueueFullRejectedCallWritesNoPendingRecord verifies the rejection
// contract at the store level for the request path: after an invocation is
// rejected with ErrQueueFull, ListRuns with status=pending returns no run for
// that invocation, and the run the caller would have received is terminal
// (error, "queue full") with one missed event.
func TestRunQueueFullRejectedCallWritesNoPendingRecord(t *testing.T) {
	st := store.NewMemory()
	srv, err := perchline.New(perchline.Options{DataDir: t.TempDir(), MaxConc: 1, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ctx := context.Background()
	if err := st.CreateOperator(ctx, &perchline.Operator{ID: "rj", Name: "R", Prompt: "p", Model: "m", Enabled: true, Source: perchline.SourceAPI}); err != nil {
		t.Fatal(err)
	}

	// Fill the queue, then one more invocation is rejected.
	for {
		_, err := srv.Invoke(ctx, "rj", "x", "fill")
		if err != nil {
			if errors.Is(err, perchline.ErrQueueFull) {
				break
			}
			t.Fatal(err)
		}
	}
	// The queue is full: the next request-path invocation cannot be pending.
	_, err = srv.Invoke(ctx, "rj", "x", "reject")
	if !errors.Is(err, perchline.ErrQueueFull) {
		t.Fatalf("invoke error = %v, want ErrQueueFull", err)
	}

	// A pending listing holds only the accepted invocations: none of them is
	// the rejected invocation, whose record was settled to terminal.
	runs, err := st.ListRuns(ctx, perchline.RunQuery{Status: perchline.StatusPending, Limit: 10_000})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range runs {
		if r.Status != perchline.StatusPending {
			t.Fatalf("ListRuns(status=pending) returned a %q run", r.Status)
		}
		if r.Error == "queue full" {
			t.Fatal("ListRuns(status=pending) returned the rejected invocation's settled run")
		}
	}
	errored, err := st.ListRuns(ctx, perchline.RunQuery{Status: perchline.StatusError, Limit: 10_000})
	if err != nil {
		t.Fatal(err)
	}
	if len(errored) != 2 {
		t.Fatalf("error runs = %d, want 2 (the two rejected invocations)", len(errored))
	}
	for _, r := range errored {
		assertDroppedRunShape(t, st, r)
	}
}

// TestRunQueueFullDelegateRouteRejected verifies the delegate route follows
// the same single queue-full outcome: a full queue returns 429 queue_full on
// /v2/operators/{id}/delegate, and the rejected delegate invocation's run is
// settled to terminal ("queue full") with one missed event — never left in
// pending.
func TestRunQueueFullDelegateRouteRejected(t *testing.T) {
	st := store.NewMemory()
	srv, ts := newIdleAPIServer(t, st)
	ctx := context.Background()
	if err := st.CreateOperator(ctx, &perchline.Operator{ID: "d", Name: "D", Prompt: "p", Model: "m", Enabled: true, Source: perchline.SourceAPI}); err != nil {
		t.Fatal(err)
	}

	// Fill the queue through the request path (trigger "http", operator "d").
	for {
		_, err := srv.Invoke(ctx, "d", "x", "http")
		if err != nil {
			if errors.Is(err, perchline.ErrQueueFull) {
				break
			}
			t.Fatal(err)
		}
	}

	// A full queue rejects the delegate route with 429 queue_full.
	status, body := doJSON(t, ts, http.MethodPost, "/v2/operators/d/delegate", map[string]any{"input": "x"})
	if status != http.StatusTooManyRequests {
		t.Fatalf("delegate status = %d, want 429 (%s)", status, body)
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
		t.Fatalf("error.type = %q, want queue_full", env.Error.Type)
	}

	byStatus := listRunsByStatus(t, st, "d")
	if len(byStatus[perchline.StatusPending]) != 1024 {
		t.Fatalf("pending runs = %d, want 1024 (the accepted invocations)", len(byStatus[perchline.StatusPending]))
	}
	errored := byStatus[perchline.StatusError]
	if len(errored) != 2 {
		t.Fatalf("error runs = %d, want 2 (the fill-loop's rejected call and the rejected delegate call)", len(errored))
	}
	triggers := map[string]bool{}
	for _, r := range errored {
		triggers[r.Trigger] = true
		assertDroppedRunShape(t, st, r)
	}
	if !triggers["delegate"] || !triggers["http"] {
		t.Fatalf("rejected runs triggers = %v, want delegate and http", triggers)
	}
}
