package perchline

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// The rules these tests pin down: the scheduling policy is decided by the
// scheduler alone, from the collaborators it was handed. Every test here builds
// a scheduler out of the narrow interfaces — a registry to read, a run log to
// write, a queue to hand runs to, and an engine to arm — with no Server, no
// store, and no real clock. That is the point of the seam: the missed-run
// policy can be exercised on its own.

// errReadFailed and errWriteFailed are the sentinel failures the doubles return,
// standing in for a store that cannot be reached.
var (
	errReadFailed  = errors.New("read failed")
	errWriteFailed = errors.New("write failed")
)

// deletedAt stamps an operator as deleted long ago: a soft delete, not a row.
func deletedAt() *time.Time {
	t := time.Now().Add(-time.Hour).UTC()
	return &t
}

// policyRegistry is the OperatorReader a scheduler reads at fire time.
type policyRegistry struct {
	mu  sync.Mutex
	ops map[string]*Operator
	// err, when set, fails every read so the "the store could not be reached"
	// branch can be exercised.
	err error
}

func (r *policyRegistry) GetOperator(_ context.Context, id string) (*Operator, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return nil, r.err
	}
	a, ok := r.ops[id]
	if !ok {
		return nil, ErrOperatorNotFound
	}
	return a, nil
}

// policyRuns is the RunWriter a scheduler writes to. It records the runs and
// events the policy produced, in the order they were written, and snapshots each
// write the way a store would (a later mutation of the same *Run is not
// visible through an earlier write).
type policyRuns struct {
	mu     sync.Mutex
	runs   map[string]*Run
	order  []string
	events []RunEvent
	// err, when set, fails every write so the "the run could not be recorded"
	// branch can be exercised.
	err error
}

func (w *policyRuns) InsertRun(_ context.Context, r *Run) error {
	if w.err != nil {
		return w.err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.runs[r.ID] = snapshotRun(r)
	w.order = append(w.order, r.ID)
	return nil
}

func (w *policyRuns) UpdateRun(_ context.Context, r *Run) error {
	if w.err != nil {
		return w.err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.runs[r.ID]; !ok {
		return ErrRunNotFound
	}
	w.runs[r.ID] = snapshotRun(r)
	return nil
}

func (w *policyRuns) AppendEvent(_ context.Context, e *RunEvent) error {
	if w.err != nil {
		return w.err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.events = append(w.events, *e)
	return nil
}

// wrote reports the runs and events recorded so far.
func (w *policyRuns) wrote() (runs []*Run, events []RunEvent) {
	w.mu.Lock()
	defer w.mu.Unlock()
	runs = make([]*Run, 0, len(w.order))
	for _, id := range w.order {
		if r, ok := w.runs[id]; ok {
			runs = append(runs, snapshotRun(r))
		}
	}
	return runs, append([]RunEvent(nil), w.events...)
}

func snapshotRun(r *Run) *Run {
	if r == nil {
		return nil
	}
	c := *r
	return &c
}

// stalledQueue is the JobQueue a scheduler hands runs to. A test fills it: while
// it is full, every enqueue reports the typed ErrQueueFull sentinel, the way a
// worker pool with no free slot would.
type stalledQueue struct {
	mu   sync.Mutex
	jobs []Job
	full bool
}

func (q *stalledQueue) Enqueue(j Job) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.full {
		return ErrQueueFull
	}
	q.jobs = append(q.jobs, j)
	return nil
}

func (q *stalledQueue) len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.jobs)
}

func (q *stalledQueue) fill() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.full = true
}

// engineEntry is one spec the engine holds.
type engineEntry struct {
	spec string
	fn   func()
}

// recordingEngine is the TimingEngine a scheduler arms. It keeps the specs and
// the jobs the policy registered, and a test fires them by hand: the policy is
// exercised through the interface, with no library and no clock involved.
type recordingEngine struct {
	mu      sync.Mutex
	next    ScheduleID
	entries map[ScheduleID]engineEntry
	starts  int
	stops   int
	// err, when set, makes every arm fail, the way an expression the library
	// cannot parse would.
	err error
}

func (e *recordingEngine) Add(spec string, fn func()) (ScheduleID, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.err != nil {
		return 0, e.err
	}
	e.next++
	e.entries[e.next] = engineEntry{spec: spec, fn: fn}
	return e.next, nil
}

func (e *recordingEngine) Remove(id ScheduleID) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.entries, id)
}

func (e *recordingEngine) Start() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.starts++
}

func (e *recordingEngine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stops++
}

// fire calls the job the policy registered for spec, the way the engine's own
// timer would.
func (e *recordingEngine) fire(spec string) {
	e.mu.Lock()
	fn := func() {}
	for _, en := range e.entries {
		if en.spec == spec {
			fn = en.fn
			break
		}
	}
	e.mu.Unlock()
	fn()
}

// armed reports the specs the engine currently holds, in registration order.
func (e *recordingEngine) armed() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	specs := make([]string, 0, len(e.entries))
	for _, en := range e.entries {
		specs = append(specs, en.spec)
	}
	return specs
}

// policyHarness is a scheduler wired to the doubles above.
type policyHarness struct {
	sched  *scheduler
	ops    *policyRegistry
	runs   *policyRuns
	queue  *stalledQueue
	engine *recordingEngine
}

func newPolicyHarness() *policyHarness {
	h := &policyHarness{
		ops:    &policyRegistry{ops: map[string]*Operator{}},
		runs:   &policyRuns{runs: map[string]*Run{}},
		queue:  &stalledQueue{},
		engine: &recordingEngine{entries: map[ScheduleID]engineEntry{}},
	}
	h.sched = newScheduler(schedulerDeps{
		operators: h.ops,
		runs:      h.runs,
		queue:     h.queue,
		timing:    h.engine,
	})
	return h
}

// operator adds an enabled operator to the registry and returns it, so a test can
// tweak the record (a schedule, a delete marker) before it is armed.
func (h *policyHarness) operator(id string) *Operator {
	a := &Operator{ID: id, Enabled: true}
	h.ops.mu.Lock()
	defer h.ops.mu.Unlock()
	h.ops.ops[id] = a
	return a
}

// operatorWith adds an operator the test has already shaped to the registry and
// returns it, so a test can hand the exact record to register.
func (h *policyHarness) operatorWith(id string, enabled bool, schedule string, input string, deleted bool) *Operator {
	a := &Operator{ID: id, Enabled: enabled, Schedule: &Schedule{Cron: schedule, Input: input}}
	if deleted {
		a.DeletedAt = deletedAt()
	}
	h.ops.mu.Lock()
	h.ops.ops[id] = a
	h.ops.mu.Unlock()
	return a
}

// TestSchedulerPolicyUnknownOperatorIsMissed: an id the registry does not hold
// leaves no run and no job behind.
func TestSchedulerPolicyUnknownOperatorIsMissed(t *testing.T) {
	h := newPolicyHarness()
	h.sched.fire("ghost", "input")

	runs, events := h.runs.wrote()
	if len(runs) != 0 || len(events) != 0 {
		t.Fatalf("unknown operator wrote records: runs=%d events=%d", len(runs), len(events))
	}
	if h.queue.len() != 0 {
		t.Fatalf("unknown operator enqueued %d jobs, want 0", h.queue.len())
	}
}

// TestSchedulerPolicySoftDeletedOperatorIsMissed: a soft-deleted operator is
// torn down, never fired.
func TestSchedulerPolicySoftDeletedOperatorIsMissed(t *testing.T) {
	h := newPolicyHarness()
	h.operatorWith("gone", true, "0 9 * * *", "input", true)

	h.sched.fire("gone", "input")

	runs, events := h.runs.wrote()
	if len(runs) != 0 || len(events) != 0 {
		t.Fatalf("soft-deleted operator wrote records: runs=%d events=%d", len(runs), len(events))
	}
	if h.queue.len() != 0 {
		t.Fatalf("soft-deleted operator enqueued %d jobs, want 0", h.queue.len())
	}
}

// TestSchedulerPolicyDisabledOperatorIsMissed: a disabled operator is skipped at
// fire time, and the rule is read from the record, not from the request.
func TestSchedulerPolicyDisabledOperatorIsMissed(t *testing.T) {
	h := newPolicyHarness()
	h.operatorWith("off", false, "0 9 * * *", "input", false)

	h.sched.fire("off", "input")

	runs, events := h.runs.wrote()
	if len(runs) != 0 || len(events) != 0 {
		t.Fatalf("disabled operator wrote records: runs=%d events=%d", len(runs), len(events))
	}
	if h.queue.len() != 0 {
		t.Fatalf("disabled operator enqueued %d jobs, want 0", h.queue.len())
	}
}

// TestSchedulerPolicyQueueFullIsMissed: a queue that cannot take another run
// records the run as missed and keeps the job off the pool.
func TestSchedulerPolicyQueueFullIsMissed(t *testing.T) {
	h := newPolicyHarness()
	h.operator("busy")
	h.queue.fill()

	h.sched.fire("busy", "input")

	runs, events := h.runs.wrote()
	if len(runs) != 1 {
		t.Fatalf("queue full wrote %d runs, want 1", len(runs))
	}
	if got := runs[0].Status; got != StatusError {
		t.Errorf("queue full run status = %q, want %q", got, StatusError)
	}
	if runs[0].Error != "queue full" {
		t.Errorf("queue full run error = %q, want %q", runs[0].Error, "queue full")
	}
	if len(events) != 1 || events[0].Type != EventMissed {
		t.Fatalf("queue full events = %+v, want one missed event", events)
	}
	if h.queue.len() != 0 {
		t.Fatalf("queue took %d jobs, want 0 on a full queue", h.queue.len())
	}
}

// TestSchedulerPolicyStoreReadFailureIsMissed: a registry that cannot be read is
// a miss, not a crash and not a retry.
func TestSchedulerPolicyStoreReadFailureIsMissed(t *testing.T) {
	h := newPolicyHarness()
	h.ops.err = errReadFailed
	h.sched.fire("any", "input")

	runs, events := h.runs.wrote()
	if len(runs) != 0 || len(events) != 0 {
		t.Fatalf("read failure wrote records: runs=%d events=%d", len(runs), len(events))
	}
	if h.queue.len() != 0 {
		t.Fatalf("read failure enqueued %d jobs, want 0", h.queue.len())
	}
}

// TestSchedulerPolicyWriteFailureIsMissed: a run log that refuses the write does
// not hand the job to the worker pool.
func TestSchedulerPolicyWriteFailureIsMissed(t *testing.T) {
	h := newPolicyHarness()
	h.operator("busy")
	h.runs.err = errWriteFailed

	h.sched.fire("busy", "input")

	if h.queue.len() != 0 {
		t.Fatalf("write failure enqueued %d jobs, want 0", h.queue.len())
	}
}

// TestSchedulerPolicyEnabledOperatorIsEnqueued: the happy path reserves the run
// and hands the job to the queue with the schedule trigger.
func TestSchedulerPolicyEnabledOperatorIsEnqueued(t *testing.T) {
	h := newPolicyHarness()
	h.operator("on")

	h.sched.fire("on", "delta")

	runs, _ := h.runs.wrote()
	if len(runs) != 1 {
		t.Fatalf("wrote %d runs, want 1", len(runs))
	}
	if runs[0].Status != StatusPending {
		t.Errorf("run status = %q, want %q", runs[0].Status, StatusPending)
	}
	if runs[0].OperatorID != "on" {
		t.Errorf("run operator = %q, want %q", runs[0].OperatorID, "on")
	}
	if runs[0].Trigger != "schedule" {
		t.Errorf("run trigger = %q, want %q", runs[0].Trigger, "schedule")
	}
	if h.queue.len() != 1 {
		t.Fatalf("queue took %d jobs, want 1", h.queue.len())
	}
}

// TestSchedulerPolicyRegisterArmsTheEngine: registering an operator hands the
// spec to the engine, and unregistering takes it back.
func TestSchedulerPolicyRegisterArmsTheEngine(t *testing.T) {
	h := newPolicyHarness()
	daily := h.operatorWith("daily", true, "0 9 * * *", "", false)

	h.sched.register(daily)

	if got := h.engine.armed(); len(got) != 1 || got[0] != "0 9 * * *" {
		t.Fatalf("armed specs = %v, want [0 9 * * *]", got)
	}

	h.sched.unregister("daily")

	if got := h.engine.armed(); len(got) != 0 {
		t.Fatalf("armed specs after unregister = %v, want []", got)
	}
}

// TestSchedulerPolicyFiredFromTheEngineReachesTheQueue: the job the policy
// registered is the one the engine calls, so an armed spec ends up on the
// worker pool.
func TestSchedulerPolicyFiredFromTheEngineReachesTheQueue(t *testing.T) {
	h := newPolicyHarness()
	daily := h.operatorWith("daily", true, "0 9 * * *", "report", false)

	h.sched.register(daily)
	h.engine.fire("0 9 * * *")

	runs, _ := h.runs.wrote()
	if len(runs) != 1 {
		t.Fatalf("engine fire wrote %d runs, want 1", len(runs))
	}
	if h.queue.len() != 1 {
		t.Fatalf("engine fire enqueued %d jobs, want 1", h.queue.len())
	}
}

// TestSchedulerPolicyRegisterDisabledOperatorIsNotArmed: a disabled operator is
// torn down instead of armed, and its stale registration does not survive.
func TestSchedulerPolicyRegisterDisabledOperatorIsNotArmed(t *testing.T) {
	h := newPolicyHarness()
	off := h.operatorWith("off", false, "0 9 * * *", "input", false)

	h.sched.register(off)

	if got := h.engine.armed(); len(got) != 0 {
		t.Fatalf("armed specs = %v, want []", got)
	}
	if len(h.runs.order) != 0 {
		t.Fatalf("register wrote %d runs, want 0", len(h.runs.order))
	}
}

// TestSchedulerPolicyStartStopReachesTheEngine: the scheduler's lifecycle calls
// reach the engine and nothing else.
func TestSchedulerPolicyStartStopReachesTheEngine(t *testing.T) {
	h := newPolicyHarness()
	h.sched.start()
	h.sched.stop()

	if h.engine.starts != 1 || h.engine.stops != 1 {
		t.Fatalf("engine lifecycle = %d starts, %d stops, want 1 and 1", h.engine.starts, h.engine.stops)
	}
	if len(h.engine.armed()) != 0 {
		t.Fatalf("engine armed %d specs after stop, want 0", len(h.engine.armed()))
	}
}
