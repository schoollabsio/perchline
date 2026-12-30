package perchline

import (
	"context"
	"sync"
	"testing"
	"time"
)

// The rules these tests pin down: the missed-run policy is a property of the
// scheduler, not of the *Server — an unknown, soft-deleted, or disabled
// operator, and a full queue, are all recorded as missed with no backfill, and
// no execution is attempted. The scheduler depends on narrow collaborator
// interfaces (OperatorReader, RunWriter, JobQueue), so each rule is exercised
// against fakes of those interfaces, without building a whole Server.

// fakeOperatorRegistry is an in-memory OperatorReader: a map of operator id to
// stored record, with an optional canned error.
type fakeOperatorRegistry struct {
	ops map[string]*Operator
	err error
}

func (f *fakeOperatorRegistry) GetOperator(_ context.Context, id string) (*Operator, error) {
	if f.err != nil {
		return nil, f.err
	}
	a, ok := f.ops[id]
	if !ok {
		return nil, ErrOperatorNotFound
	}
	return a, nil
}

// fakeRunWriter records the run records and events the policy writes. The
// records are snapshotted on the way in: the scheduler mutates the *Run it
// holds in place, and the snapshot must pin the state at write time.
type fakeRunWriter struct {
	inserted []*Run
	updated  []*Run
	events   []*RunEvent
}

func (f *fakeRunWriter) InsertRun(_ context.Context, r *Run) error {
	cp := *r
	f.inserted = append(f.inserted, &cp)
	return nil
}

func (f *fakeRunWriter) UpdateRun(_ context.Context, r *Run) error {
	cp := *r
	f.updated = append(f.updated, &cp)
	return nil
}

func (f *fakeRunWriter) AppendEvent(_ context.Context, e *RunEvent) error {
	f.events = append(f.events, e)
	return nil
}

// fakeJobQueue records the jobs the policy hands to it, and can be made full
// so Enqueue reports the typed queue-full sentinel without blocking.
type fakeJobQueue struct {
	mu   sync.Mutex
	full bool
	jobs []Job
}

func (f *fakeJobQueue) Enqueue(j Job) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.full {
		return ErrQueueFull
	}
	f.jobs = append(f.jobs, j)
	return nil
}

func (f *fakeJobQueue) Enqueued() []Job {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Job(nil), f.jobs...)
}

// newPolicyScheduler builds a scheduler over the fakes. The timing engine is
// the production cron engine, but it is never started: fire is called
// directly, so no timer needs to run.
func newPolicyScheduler(ops OperatorReader, runs RunWriter, queue JobQueue) *scheduler {
	return newScheduler(ops, runs, queue, newCronEngine())
}

// TestSchedulerPolicyUnknownOperatorRecordsNoRun verifies fire() records no
// run for an operator that does not exist (missed-run policy: no backfill).
func TestSchedulerPolicyUnknownOperatorRecordsNoRun(t *testing.T) {
	st := &fakeOperatorRegistry{}
	rw := &fakeRunWriter{}
	q := &fakeJobQueue{}
	sc := newPolicyScheduler(st, rw, q)

	sc.fire("nope", "")

	if len(rw.inserted) != 0 {
		t.Fatalf("expected no inserted runs, got %d", len(rw.inserted))
	}
	if got := q.Enqueued(); len(got) != 0 {
		t.Fatalf("expected no enqueued jobs, got %d", len(got))
	}
}

// TestSchedulerPolicyRegistryErrorIsMissed verifies a store failure at fire
// time is treated as a missed run, never as a retry.
func TestSchedulerPolicyRegistryErrorIsMissed(t *testing.T) {
	st := &fakeOperatorRegistry{err: ErrOperatorNotFound}
	rw := &fakeRunWriter{}
	q := &fakeJobQueue{}
	sc := newPolicyScheduler(st, rw, q)

	sc.fire("any", "")

	if len(rw.inserted) != 0 {
		t.Fatalf("expected no inserted runs, got %d", len(rw.inserted))
	}
	if got := q.Enqueued(); len(got) != 0 {
		t.Fatalf("expected no enqueued jobs, got %d", len(got))
	}
}

// TestSchedulerPolicySoftDeletedOperatorRecordsNoRun verifies fire() records no
// run for a soft-deleted operator at fire time.
func TestSchedulerPolicySoftDeletedOperatorRecordsNoRun(t *testing.T) {
	rw := &fakeRunWriter{}
	q := &fakeJobQueue{}
	sc := newPolicyScheduler(&fakeOperatorRegistry{ops: map[string]*Operator{
		"gone": {ID: "gone", Prompt: "p", DeletedAt: &nowish},
	}}, rw, q)

	sc.fire("gone", "")

	if len(rw.inserted) != 0 {
		t.Fatalf("expected no inserted runs, got %d", len(rw.inserted))
	}
	if got := q.Enqueued(); len(got) != 0 {
		t.Fatalf("expected no enqueued jobs, got %d", len(got))
	}
}

// TestSchedulerPolicyDisabledOperatorRecordsNoRun verifies fire() records no
// run for a disabled operator at fire time.
func TestSchedulerPolicyDisabledOperatorRecordsNoRun(t *testing.T) {
	rw := &fakeRunWriter{}
	q := &fakeJobQueue{}
	sc := newPolicyScheduler(&fakeOperatorRegistry{ops: map[string]*Operator{
		"d": {ID: "d", Prompt: "p", Enabled: false},
	}}, rw, q)

	sc.fire("d", "")

	if len(rw.inserted) != 0 {
		t.Fatalf("expected no inserted runs, got %d", len(rw.inserted))
	}
	if got := q.Enqueued(); len(got) != 0 {
		t.Fatalf("expected no enqueued jobs, got %d", len(got))
	}
}

// TestSchedulerPolicyFullQueueIsRecordedAsMissed verifies fire() records the
// run as an error plus a missed event when the queue is full, instead of
// backfilling.
func TestSchedulerPolicyFullQueueIsRecordedAsMissed(t *testing.T) {
	rw := &fakeRunWriter{}
	q := &fakeJobQueue{full: true}
	sc := newPolicyScheduler(&fakeOperatorRegistry{ops: map[string]*Operator{
		"f": {ID: "f", Prompt: "p", Enabled: true},
	}}, rw, q)

	sc.fire("f", "x")

	if len(rw.inserted) != 1 {
		t.Fatalf("inserted runs = %d, want 1", len(rw.inserted))
	}
	if rw.inserted[0].Status != StatusPending {
		t.Fatalf("inserted run status = %q, want %q", rw.inserted[0].Status, StatusPending)
	}
	if len(rw.updated) != 1 {
		t.Fatalf("updated runs = %d, want 1", len(rw.updated))
	}
	if rw.updated[0].Status != StatusError || rw.updated[0].Error != "queue full" {
		t.Fatalf("updated run status = %q error = %q", rw.updated[0].Status, rw.updated[0].Error)
	}
	if len(rw.events) != 1 || rw.events[0].Type != EventMissed {
		t.Fatalf("events = %+v, want one missed event", rw.events)
	}
	if got := q.Enqueued(); len(got) != 0 {
		t.Fatalf("expected nothing enqueued on a full queue, got %d", len(got))
	}
}

// TestSchedulerPolicyHappyPathEnqueuesScheduledRun verifies the enabled path:
// the run is reserved, and the job reaches the queue with the schedule
// trigger and the reserved run id.
func TestSchedulerPolicyHappyPathEnqueuesScheduledRun(t *testing.T) {
	rw := &fakeRunWriter{}
	q := &fakeJobQueue{}
	sc := newPolicyScheduler(&fakeOperatorRegistry{ops: map[string]*Operator{
		"live": {ID: "live", Prompt: "p", Enabled: true},
	}}, rw, q)

	sc.fire("live", "do the thing")

	if len(rw.inserted) != 1 {
		t.Fatalf("inserted runs = %d, want 1", len(rw.inserted))
	}
	got := q.Enqueued()
	if len(got) != 1 {
		t.Fatalf("enqueued jobs = %d, want 1", len(got))
	}
	if got[0].RunID != rw.inserted[0].ID || got[0].OperatorID != "live" ||
		got[0].Input != "do the thing" || got[0].Trigger != "schedule" {
		t.Fatalf("enqueued job = %+v", got[0])
	}
	if len(rw.updated) != 0 || len(rw.events) != 0 {
		t.Fatalf("expected no missed-run writes, got %d updates and %d events",
			len(rw.updated), len(rw.events))
	}
}

// nowish is a fixed timestamp for the soft-delete marker in the policy tests.
var nowish = time.Now()
