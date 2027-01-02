package perchline

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// runQueue is the single owner of the "create a run and enqueue it" rules:
// operator validation, building the Run, the store.InsertRun call, the jobs
// channel send, the queued counter, the per-run cancel registry, and
// queue-full handling. Both entry points — the scheduler (scheduler.fire) and
// the request handlers (Server.Invoke) — reach the queue only through this
// collaborator; no other module builds a Run record and pushes to the jobs
// channel on its own.
//
// A run dropped because the queue is full is never left pending: runQueue
// settles it to a terminal status (error, "queue full") and appends one
// missed event with {"reason":"queue_full"}. The stored outcome is identical
// whether the drop arrived from a timer or from an HTTP request. The only
// difference between the entry points is what they do with the error: the
// request path surfaces ErrQueueFull to its caller (HTTP 429); the timer path
// has no caller and only records the dropped run.
type runQueue struct {
	store     Store
	jobs      chan Job
	queued    atomic.Int64
	cancelsMu sync.Mutex
	cancels   map[string]context.CancelFunc
}

// newRunQueue builds the run queue with a fixed jobs channel capacity.
func newRunQueue(store Store, capacity int) *runQueue {
	return &runQueue{
		store:   store,
		jobs:    make(chan Job, capacity),
		cancels: map[string]context.CancelFunc{},
	}
}

// enqueue validates the operator, persists the pending Run, and sends the job
// to the worker pool. On success it returns the created run and bumps the
// queued counter. On a full queue the run is NOT abandoned in pending:
// runQueue settles it to a terminal status (error, "queue full"), appends one
// missed event recording the drop, and returns ErrQueueFull so the caller
// (HTTP 429) knows the invocation was rejected. The run is never retried —
// the missed-run policy applies to both entry points.
func (q *runQueue) enqueue(ctx context.Context, operatorID, input, trigger string) (*Run, error) {
	a, err := q.store.GetOperator(ctx, operatorID)
	if err != nil {
		return nil, err
	}
	if a.Deleted() {
		return nil, ErrOperatorNotFound
	}
	if !a.Enabled {
		return nil, ErrOperatorDisabled
	}
	now := time.Now().UTC()
	r := &Run{
		ID:         newID(),
		OperatorID: operatorID,
		Trigger:    trigger,
		Input:      input,
		Status:     StatusPending,
		StartedAt:  &now,
	}
	if err := q.store.InsertRun(ctx, r); err != nil {
		return nil, err
	}
	select {
	case q.jobs <- Job{RunID: r.ID, OperatorID: operatorID, Input: input, Trigger: trigger}:
		q.queued.Add(1)
		return r, nil
	default:
		q.drop(ctx, r)
		return nil, ErrQueueFull
	}
}

// drop settles a run that could not be enqueued: terminal status (error,
// "queue full") plus exactly one missed event explaining the drop. A
// queue-full drop looks identical in the store whether it arrived from a timer
// or from an HTTP request.
func (q *runQueue) drop(ctx context.Context, r *Run) {
	now := time.Now().UTC()
	r.Status = StatusError
	r.Error = "queue full"
	r.EndedAt = &now
	if r.StartedAt != nil {
		r.DurationMs = now.Sub(*r.StartedAt).Milliseconds()
	}
	_ = q.store.UpdateRun(ctx, r)
	_ = q.store.AppendEvent(ctx, &RunEvent{RunID: r.ID, Type: EventMissed, Data: `{"reason":"queue_full"}`})
}

// registerCancel tracks a per-job cancel func for a run in flight.
func (q *runQueue) registerCancel(runID string, cancel context.CancelFunc) {
	q.cancelsMu.Lock()
	defer q.cancelsMu.Unlock()
	q.cancels[runID] = cancel
}

// unregisterCancel drops a run's cancel func after the job ends.
func (q *runQueue) unregisterCancel(runID string) {
	q.cancelsMu.Lock()
	defer q.cancelsMu.Unlock()
	delete(q.cancels, runID)
}

// cancelRun invokes the cancel func of an in-flight run and reports whether
// the run was in flight (i.e. had a live cancel func registered).
func (q *runQueue) cancelRun(runID string) bool {
	q.cancelsMu.Lock()
	defer q.cancelsMu.Unlock()
	cancel, ok := q.cancels[runID]
	if !ok {
		return false
	}
	cancel()
	return true
}
