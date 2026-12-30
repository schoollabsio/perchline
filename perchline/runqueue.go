package perchline

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// jobsBuffer is the depth of the in-process job queue that sits in front of the
// worker pool. The buffer is what gives the API natural backpressure: past it,
// an invocation is rejected with ErrQueueFull instead of being queued without
// bound.
const jobsBuffer = 1024

// queueFullEvent is the data written on the missed event of a run dropped
// because the queue was full.
const queueFullEvent = `{"reason":"queue_full"}`

// queueFullMessage is the terminal error recorded on a run dropped because the
// queue was full.
const queueFullMessage = "queue full"

// runQueue is the single owner of the "create a run and put it on the queue"
// rules. Building the Run record, writing it, handing the job to the worker
// pool, counting the queue depth, and the queue-full outcome all live here, and
// nowhere else.
//
// Both entry points reach the queue only through this type: the scheduler's
// timers (scheduler.fire) and the request handlers (Server.Invoke). A run
// dropped because the queue was full therefore lands in the store the same way
// whichever path noticed the full queue.
//
// The queue also owns the worker-facing state that travels with a queued run:
// the jobs channel, the depth counter reported by /v2/stats, and the per-run
// cancel registry that POST /v2/runs/{id}/stop reaches through.
type runQueue struct {
	store  RunStore
	jobs   chan Job
	queued atomic.Int64

	mu      sync.Mutex
	cancels map[string]context.CancelFunc // run id -> live cancel func
}

// newRunQueue builds a queue over the given store. The jobs channel is owned by
// the queue, so no other module can push a job without going through submit.
func newRunQueue(store RunStore) *runQueue {
	return &runQueue{
		store:   store,
		jobs:    make(chan Job, jobsBuffer),
		cancels: map[string]context.CancelFunc{},
	}
}

// submit builds the run record, writes it, and hands the job to the worker
// pool. It reports the accepted run, or ErrQueueFull when the queue is full.
//
// A run whose job could not be queued is never abandoned in pending: the
// queue-full outcome is written before the error is returned, so the record the
// caller would have received is terminal (error, "queue full") with one missed
// event on it.
func (q *runQueue) submit(ctx context.Context, operatorID, input, trigger string) (*Run, error) {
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
		// Queue full: this run is missed. Record the dropped run and do not
		// retry (missed-run policy: a dropped run is never backfilled).
		q.drop(ctx, r)
		return nil, ErrQueueFull
	}
}

// drop records the queue-full outcome on a run whose job could not be queued:
// the terminal status plus the missed event. It is the one queue-full outcome,
// shared by the scheduled path and the request path.
func (q *runQueue) drop(ctx context.Context, r *Run) {
	r.Status = StatusError
	r.Error = queueFullMessage
	_ = q.store.UpdateRun(ctx, r)
	_ = q.store.AppendEvent(ctx, &RunEvent{RunID: r.ID, Type: EventMissed, Data: queueFullEvent})
}

// count reports how many jobs are queued and not yet picked up by a worker.
func (q *runQueue) count() int64 { return q.queued.Load() }

// pickedUp reports that a worker has taken the job the queue handed it, which is
// the only moment the depth drops.
func (q *runQueue) pickedUp() { q.queued.Add(-1) }

// close hands the jobs channel over to the workers to drain.
func (q *runQueue) close() { close(q.jobs) }

// next returns the jobs channel, for the worker pool to drain.
func (q *runQueue) next() <-chan Job { return q.jobs }

// register tracks the cancel func of a run in flight, so the run can be stopped
// while a worker owns it.
func (q *runQueue) register(runID string, cancel context.CancelFunc) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.cancels[runID] = cancel
}

// release forgets a run's cancel func once its job ends.
func (q *runQueue) release(runID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.cancels, runID)
}

// cancel stops an in-flight run by calling its cancel func, and reports whether
// the run was in flight. A run that is queued but not yet picked up has no
// cancel func: the caller settles the record instead.
func (q *runQueue) cancel(runID string) bool {
	q.mu.Lock()
	cancel, ok := q.cancels[runID]
	q.mu.Unlock()
	if !ok {
		return false
	}
	cancel()
	return true
}
