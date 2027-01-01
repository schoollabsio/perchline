package perchline

import (
	"context"
	"hash/fnv"
	"sync"
	"sync/atomic"
	"time"
)

// JobQueue is the seam between the scheduling policy and the worker pool: it
// hands one reserved run to a worker and reports a queue that cannot take it.
// Declaring it here means the policy depends on the queue, not on the whole
// server, so the hand-off can be substituted (or faked in a test) without
// editing the policy code.
type JobQueue interface {
	// Enqueue hands the job to the worker pool without waiting for a free
	// worker. A queue with no free slot is the typed ErrQueueFull sentinel,
	// never a silent drop and never a block.
	Enqueue(j Job) error
}

// channelQueue is the production JobQueue: the worker's own channel, plus the
// counter the server reports as its pending-run depth.
type channelQueue struct {
	jobs   chan Job
	queued *atomic.Int64
}

// Enqueue sends the job on the worker channel. A worker that is idle takes it
// immediately; a channel that is already full is the typed ErrQueueFull
// sentinel, the same one the HTTP path returns.
func (q *channelQueue) Enqueue(j Job) error {
	select {
	case q.jobs <- j:
		q.queued.Add(1)
		return nil
	default:
		return ErrQueueFull
	}
}

// ScheduleID identifies one registration on a TimingEngine. The value is opaque
// to the policy: only the engine that handed it out can resolve it.
type ScheduleID uint

// TimingEngine is the seam between the scheduling policy and the library that
// drives it: it arms a recurring job from a spec and reports when that
// registration is torn down. Declaring the engine here keeps the timing library
// an implementation detail — the policy names no type from it, and the engine
// can be swapped (or faked in a test, with the clock under the test's control)
// without editing the scheduling policy.
type TimingEngine interface {
	// Add arms spec as a recurring job calling fn, and returns the id the
	// engine uses to refer to it. A spec the engine cannot parse is reported
	// here, at arm time, so a bad expression is caught when the schedule is
	// registered rather than failing silently later.
	Add(spec string, fn func()) (ScheduleID, error)
	// Remove disarms the job registered under id. Removing an id the engine does
	// not hold is not an error.
	Remove(id ScheduleID)
	// Start begins firing the armed schedules. It is safe to call more than
	// once: an engine that is already running is left running.
	Start()
	// Stop halts the engine. It returns without waiting for in-flight jobs, so
	// a run that has already been handed to a worker finishes on its own.
	Stop()
}

// schedulerDeps are the collaborators a scheduler fires into: the registry it
// reads, the run log it writes, the pool it hands runs to, and the engine that
// decides when a run is due.
//
// Every field is a narrow interface, so a scheduler is built from the pieces it
// needs and never from a concrete server. An empty engine field means the
// production one.
type schedulerDeps struct {
	operators OperatorReader
	runs      RunWriter
	queue     JobQueue
	timing    TimingEngine // nil means the production timing engine
}

// scheduler arms recurring jobs for scheduled operators and fires them onto the
// server's job channel. Cron schedules use the injected timing engine; interval
// schedules use a per-operator ticker. Missed runs (operator disabled, queue
// full, or the server down at fire time) are logged and never backfilled — the
// missed-run policy avoids run pile-ups after downtime.
//
// The scheduler holds the narrow collaborators it fires into, never the
// concrete *Server, so its policy can be exercised on its own.
type scheduler struct {
	operators OperatorReader
	runs      RunWriter
	queue     JobQueue
	timing    TimingEngine
	mu        sync.Mutex
	cronJob   map[string]ScheduleID // operator id -> engine entry id
	ticks     map[string]*time.Ticker
	done      map[string]chan struct{} // interval operator id -> per-registration cancel channel
	gens      map[string]int           // interval operator id -> registration generation
	quit      chan struct{}
}

// newScheduler builds a scheduler over the collaborators it fires into. The
// timing engine defaults to the production one; a caller that supplies its own
// engine keeps the policy code untouched.
func newScheduler(d schedulerDeps) *scheduler {
	if d.timing == nil {
		d.timing = newCronEngine()
	}
	return &scheduler{
		operators: d.operators,
		runs:      d.runs,
		queue:     d.queue,
		timing:    d.timing,
		cronJob:   make(map[string]ScheduleID),
		ticks:     make(map[string]*time.Ticker),
		done:      make(map[string]chan struct{}),
		gens:      make(map[string]int),
		quit:      make(chan struct{}),
	}
}

// start launches the timing engine. It is safe to call once per Server.
func (sc *scheduler) start() { sc.timing.Start() }

// FireForTest triggers a single scheduled invocation for operatorID, exercising
// the same enqueue-and-missed-run logic the cron/interval timers call. It is a
// documented test seam for deterministically observing the scheduler's
// missed-run policy without waiting for a real timer.
func (s *Server) FireForTest(operatorID, input string) {
	s.sched.fire(operatorID, input)
}

// stop tears down the timing engine and all interval tickers.
func (sc *scheduler) stop() {
	sc.timing.Stop() // in-flight jobs are not waited on; the workers finish them
	sc.mu.Lock()
	for id, t := range sc.ticks {
		t.Stop()
		delete(sc.ticks, id)
	}
	for id, done := range sc.done {
		close(done)
		delete(sc.done, id)
	}
	sc.mu.Unlock()
	close(sc.quit)
}

// register (re)arms the schedule for a single operator. A disabled operator or one
// with no schedule is torn down instead.
func (sc *scheduler) register(a *Operator) {
	sc.unregister(a.ID)
	if !a.Enabled || a.Schedule == nil || a.Deleted() {
		return
	}
	if a.Schedule.Cron != "" {
		// The engine parses the spec, so a bad expression is reported once at
		// register time rather than silently failing later.
		id, input := a.ID, a.Schedule.Input
		jobID, err := sc.timing.Add(a.Schedule.Cron, func() { sc.fire(id, input) })
		if err != nil {
			logf("perchline: scheduler: bad cron for %q (%q): %v", a.ID, a.Schedule.Cron, err)
			return
		}
		sc.mu.Lock()
		sc.cronJob[a.ID] = jobID
		sc.mu.Unlock()
		return
	}

	// Interval schedule: a per-operator ticker with a hash-derived stagger offset,
	// so operators with identical intervals don't fire at the same instant and
	// contend on the store in the same microsecond.
	d, err := time.ParseDuration(a.Schedule.Interval)
	if err != nil || d <= 0 {
		logf("perchline: scheduler: bad interval for %q (%q): %v", a.ID, a.Schedule.Interval, err)
		return
	}
	id, input := a.ID, a.Schedule.Input
	offset := intervalStagger(id, d)
	done := make(chan struct{})
	sc.mu.Lock()
	sc.gens[id]++
	myGen := sc.gens[id]
	sc.done[id] = done
	sc.mu.Unlock()

	go func() {
		// Staggered start: wait the hash-derived offset before creating the
		// ticker. A registration torn down while waiting exits here without
		// creating a ticker.
		select {
		case <-time.After(offset):
		case <-done:
			return
		case <-sc.quit:
			return
		}
		tick := time.NewTicker(d)
		sc.mu.Lock()
		if sc.gens[id] != myGen {
			// Superseded by an unregister/re-register while waiting.
			sc.mu.Unlock()
			tick.Stop()
			return
		}
		sc.ticks[id] = tick
		sc.mu.Unlock()
		defer func() {
			tick.Stop()
			sc.mu.Lock()
			if sc.gens[id] == myGen {
				delete(sc.ticks, id)
			}
			sc.mu.Unlock()
		}()
		for {
			select {
			case <-tick.C:
				sc.fire(id, input)
			case <-done:
				return
			case <-sc.quit:
				return
			}
		}
	}()
}

// unregister tears down any schedule (cron or interval) for an operator.
func (sc *scheduler) unregister(id string) {
	sc.mu.Lock()
	if jobID, ok := sc.cronJob[id]; ok {
		sc.timing.Remove(jobID)
		delete(sc.cronJob, id)
	}
	// Invalidate any in-flight stagger wait, then stop the live ticker.
	sc.gens[id]++
	if done, ok := sc.done[id]; ok {
		delete(sc.done, id)
		close(done)
	}
	if t, ok := sc.ticks[id]; ok {
		t.Stop()
		delete(sc.ticks, id)
	}
	sc.mu.Unlock()
}

// intervalStagger returns a stable pseudo-random offset in [0, interval)
// derived from the operator ID. Operators with identical intervals are de-phased by
// this offset so they never fire in the same instant. The offset is stable
// across re-arms: the same operator ID always yields the same delay.
func intervalStagger(operatorID string, interval time.Duration) time.Duration {
	if interval <= 0 {
		return 0
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(operatorID))
	return time.Duration(h.Sum64() % uint64(interval))
}

// fire enqueues one scheduled invocation. It does not backfill: if the operator
// is disabled, unknown, or the queue is full, the run is recorded as missed
// and no execution is attempted.
func (sc *scheduler) fire(operatorID, input string) {
	ctx := context.Background()
	a, err := sc.operators.GetOperator(ctx, operatorID)
	if err != nil {
		logf("perchline: scheduled run for %q missed: %v", operatorID, err)
		return
	}
	if a.Deleted() {
		logf("perchline: scheduled run for %q missed: operator soft-deleted", operatorID)
		return
	}
	if !a.Enabled {
		logf("perchline: scheduled run for %q missed: operator disabled", operatorID)
		return
	}
	now := time.Now().UTC()
	r := &Run{
		ID:         newID(),
		OperatorID: operatorID,
		Trigger:    "schedule",
		Input:      input,
		Status:     StatusPending,
		StartedAt:  &now,
	}
	if err := sc.runs.InsertRun(ctx, r); err != nil {
		logf("perchline: scheduled run for %q missed: %v", operatorID, err)
		return
	}
	if err := sc.queue.Enqueue(Job{RunID: r.ID, OperatorID: operatorID, Input: input, Trigger: "schedule"}); err != nil {
		// The queue could not take the run: this scheduled run is missed.
		// Record it and do not retry (missed-run policy).
		logf("perchline: scheduled run for %q missed: %v", operatorID, err)
		r.Status = StatusError
		r.Error = "queue full"
		_ = sc.runs.UpdateRun(ctx, r)
		_ = sc.runs.AppendEvent(ctx, &RunEvent{RunID: r.ID, Type: EventMissed, Data: `{"reason":"queue_full"}`})
	}
}

// The re-arm choreography lives on ConfigSync (config_sync.go): the scheduler
// arming and the YAML snapshot write are one side effect, owned by the
// collaborator.

// prune unregisters schedules for operators that are no longer present (e.g.
// soft-deleted) so stale cron jobs and tickers do not keep firing.
func (sc *scheduler) prune(keep map[string]bool) {
	sc.mu.Lock()
	ids := make(map[string]bool)
	for id := range sc.cronJob {
		ids[id] = true
	}
	for id := range sc.ticks {
		ids[id] = true
	}
	for id := range sc.gens {
		ids[id] = true
	}
	sc.mu.Unlock()
	for id := range ids {
		if !keep[id] {
			sc.unregister(id)
		}
	}
}
