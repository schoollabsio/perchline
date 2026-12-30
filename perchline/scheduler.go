package perchline

import (
	"context"
	"hash/fnv"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robfig/cron/v3"
)

// The scheduling policy is written against four narrow collaborator
// interfaces — OperatorReader, RunWriter, JobQueue, and TimingEngine — and
// never against the concrete *Server: a scheduled run reads the operator
// registry, writes its own run records, and hands the job to the queue.
// Declaring the seams here means the policy can be exercised (or faked in
// tests) without a whole Server, and the timing engine can be swapped
// without editing the scheduling policy.

// OperatorReader is the registry-lookup surface the scheduling policy depends
// on: the read that decides whether a scheduled invocation may run. Declared
// here in the style of PiSession and PiLauncher, so the policy can be
// exercised against a fake registry without a whole *Server. Satisfied by the
// composed Store (and therefore the OperatorStore domain interface).
type OperatorReader interface {
	// GetOperator returns the stored record, a deleted operator included, or
	// the typed ErrOperatorNotFound sentinel when the id is not in the
	// registry.
	GetOperator(ctx context.Context, id string) (*Operator, error)
}

// RunWriter is the run-persistence surface the scheduling policy depends on:
// a scheduled run reserves its record before enqueuing, and updates it (with
// a missed event) when the run cannot be handed to the queue. Satisfied by
// the composed Store (and therefore the RunStore domain interface).
type RunWriter interface {
	// InsertRun stores the run under a fresh, never-used id.
	InsertRun(ctx context.Context, r *Run) error
	// UpdateRun replaces the stored record in full.
	UpdateRun(ctx context.Context, r *Run) error
	// AppendEvent records an event on an existing run's stream.
	AppendEvent(ctx context.Context, e *RunEvent) error
}

// JobQueue hands one invocation to the worker pool. Declaring the queue as an
// interface keeps the channel and its depth accounting an implementation
// detail, so the policy can be exercised against a fake queue.
type JobQueue interface {
	// Enqueue hands the job to the worker pool without blocking: a full
	// queue is an ordinary failure (an error, and nothing enqueued), so a
	// scheduled run is missed rather than waiting or backfilling.
	Enqueue(j Job) error
}

// TimingEngine arms callback functions on cron expressions. Declaring the
// registration surface as an interface keeps the cron library an
// implementation detail: the timing engine can be swapped (or faked in
// tests) without editing the scheduling policy.
type TimingEngine interface {
	// AddFunc arms fn on the cron expression and returns the registration id
	// that Remove takes; a bad expression is an error, reported at
	// registration time rather than silently failing later.
	AddFunc(expr string, fn func()) (string, error)
	// Remove disarms the registration. Removing an id that is not live is a
	// no-op.
	Remove(id string)
	// Start runs the engine's clock in the background.
	Start()
	// Stop halts the clock and waits for in-flight jobs.
	Stop()
}

// channelQueue is the production JobQueue: the server's worker channel. The
// depth accounting (the queued counter the health endpoint reports) lives
// here, next to the channel it counts.
type channelQueue struct {
	ch     chan Job
	queued *atomic.Int64
}

var _ JobQueue = (*channelQueue)(nil)

// newChannelQueue returns the production JobQueue over the server's worker
// channel and its depth counter.
func newChannelQueue(ch chan Job, queued *atomic.Int64) *channelQueue {
	return &channelQueue{ch: ch, queued: queued}
}

// Enqueue implements JobQueue: a non-blocking send on the worker channel. A
// full queue is ErrQueueFull, and nothing is enqueued.
func (q *channelQueue) Enqueue(j Job) error {
	select {
	case q.ch <- j:
		q.queued.Add(1)
		return nil
	default:
		return ErrQueueFull
	}
}

// cronEngine is the production TimingEngine: robfig/cron/v3 drives the wall
// clock. The library's entry ids never escape into the policy code — they are
// serialized to the opaque string ids this interface deals in.
type cronEngine struct {
	c *cron.Cron
}

var _ TimingEngine = (*cronEngine)(nil)

// newCronEngine returns the production timing engine: an unstarted cron
// engine that the scheduler starts.
func newCronEngine() TimingEngine { return &cronEngine{c: cron.New()} }

// AddFunc implements TimingEngine by arming the expression on the library.
func (e *cronEngine) AddFunc(expr string, fn func()) (string, error) {
	id, err := e.c.AddFunc(expr, fn)
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(int64(id), 10), nil
}

// Remove implements TimingEngine by disarming the library entry.
func (e *cronEngine) Remove(id string) {
	n, err := strconv.ParseInt(id, 10, 32)
	if err != nil {
		return
	}
	e.c.Remove(cron.EntryID(n))
}

// Start implements TimingEngine.
func (e *cronEngine) Start() { e.c.Start() }

// Stop implements TimingEngine.
func (e *cronEngine) Stop() { e.c.Stop() } // waits for in-flight jobs; not needed here

// scheduler arms recurring jobs for scheduled operators and fires them onto the
// job queue. Cron schedules use the injected timing engine (robfig/cron/v3 in
// production); interval schedules use a per-operator ticker. Missed runs
// (operator disabled, queue full, or the server down at fire time) are logged
// and never backfilled — the missed-run policy avoids run pile-ups after
// downtime.
type scheduler struct {
	operators OperatorReader // the registry the policy decides against
	runs      RunWriter      // the run records the policy writes
	queue     JobQueue       // the worker pool the policy hands jobs to
	engine    TimingEngine   // the wall clock the schedules arm on
	mu        sync.Mutex
	cronJob   map[string]string        // operator id -> live registration id
	ticks     map[string]*time.Ticker  // interval operator id -> live ticker
	done      map[string]chan struct{} // interval operator id -> per-registration cancel channel
	gens      map[string]int           // interval operator id -> registration generation
	quit      chan struct{}
}

// newScheduler builds a scheduler over the given collaborators. The
// collaborators are injected rather than read from a *Server, so the policy
// can be exercised on its own.
func newScheduler(ops OperatorReader, runs RunWriter, queue JobQueue, engine TimingEngine) *scheduler {
	return &scheduler{
		operators: ops,
		runs:      runs,
		queue:     queue,
		engine:    engine,
		cronJob:   make(map[string]string),
		ticks:     make(map[string]*time.Ticker),
		done:      make(map[string]chan struct{}),
		gens:      make(map[string]int),
		quit:      make(chan struct{}),
	}
}

// start launches the timing engine. It is safe to call once per Server.
func (sc *scheduler) start() { sc.engine.Start() }

// FireForTest triggers a single scheduled invocation for operatorID, exercising
// the same enqueue-and-missed-run logic the cron/interval timers call. It is a
// documented test seam for deterministically observing the scheduler's
// missed-run policy without waiting for a real timer.
func (s *Server) FireForTest(operatorID, input string) {
	s.sched.fire(operatorID, input)
}

// stop tears down the timing engine and all interval tickers.
func (sc *scheduler) stop() {
	sc.engine.Stop()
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
		// The engine validates the expression up front, so a bad cron
		// expression is reported once at register time rather than silently
		// failing later.
		id, input := a.ID, a.Schedule.Input
		regID, err := sc.engine.AddFunc(a.Schedule.Cron, func() { sc.fire(id, input) })
		if err != nil {
			logf("perchline: scheduler: add cron for %q (%q): %v", a.ID, a.Schedule.Cron, err)
			return
		}
		sc.mu.Lock()
		sc.cronJob[a.ID] = regID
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
	if regID, ok := sc.cronJob[id]; ok {
		sc.engine.Remove(regID)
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
		// Queue full: this scheduled run is missed. Record it and do not
		// retry (missed-run policy).
		logf("perchline: scheduled run for %q missed: queue full", operatorID)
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
