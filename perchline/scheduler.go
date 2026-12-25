package perchline

import (
	"context"
	"hash/fnv"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
)

// scheduler arms recurring jobs for scheduled operators and fires them onto the
// server's job channel. Cron schedules use robfig/cron/v3; interval schedules
// use a per-operator ticker. Missed runs (operator disabled, queue full, or the
// server down at fire time) are logged and never backfilled — the
// missed-run policy avoids run pile-ups after downtime.
type scheduler struct {
	srv     *Server
	cron    *cron.Cron
	mu      sync.Mutex
	cronJob map[string]cron.EntryID  // operator id -> cron entry id
	ticks   map[string]*time.Ticker  // interval operator id -> live ticker
	done    map[string]chan struct{} // interval operator id -> per-registration cancel channel
	gens    map[string]int           // interval operator id -> registration generation
	quit    chan struct{}
}

func newScheduler(s *Server) *scheduler {
	return &scheduler{
		srv:     s,
		cron:    cron.New(),
		cronJob: make(map[string]cron.EntryID),
		ticks:   make(map[string]*time.Ticker),
		done:    make(map[string]chan struct{}),
		gens:    make(map[string]int),
		quit:    make(chan struct{}),
	}
}

// start launches the cron engine. It is safe to call once per Server.
func (sc *scheduler) start() { sc.cron.Start() }

// FireForTest triggers a single scheduled invocation for operatorID, exercising
// the same enqueue-and-missed-run logic the cron/interval timers call. It is a
// documented test seam for deterministically observing the scheduler's
// missed-run policy without waiting for a real timer.
func (s *Server) FireForTest(operatorID, input string) {
	s.sched.fire(operatorID, input)
}

// stop tears down the cron engine and all interval tickers.
func (sc *scheduler) stop() {
	sc.cron.Stop() // returns a context for in-flight jobs; not needed here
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
		// Validate the spec up front so a bad cron expression is reported
		// once at register time rather than silently failing later.
		if _, err := cron.ParseStandard(a.Schedule.Cron); err != nil {
			logf("perchline: scheduler: bad cron for %q (%q): %v", a.ID, a.Schedule.Cron, err)
			return
		}
		id, input := a.ID, a.Schedule.Input
		jobID, err := sc.cron.AddFunc(a.Schedule.Cron, func() { sc.fire(id, input) })
		if err != nil {
			logf("perchline: scheduler: add cron for %q: %v", a.ID, err)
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
		sc.cron.Remove(jobID)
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
	a, err := sc.srv.store.GetOperator(ctx, operatorID)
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
	if err := sc.srv.store.InsertRun(ctx, r); err != nil {
		logf("perchline: scheduled run for %q missed: %v", operatorID, err)
		return
	}
	select {
	case sc.srv.jobs <- Job{RunID: r.ID, OperatorID: operatorID, Input: input, Trigger: "schedule"}:
		sc.srv.queued.Add(1)
	default:
		// Queue full: this scheduled run is missed. Record it and do not
		// retry (missed-run policy).
		logf("perchline: scheduled run for %q missed: queue full", operatorID)
		r.Status = StatusError
		r.Error = "queue full"
		_ = sc.srv.store.UpdateRun(ctx, r)
		_ = sc.srv.store.AppendEvent(ctx, &RunEvent{RunID: r.ID, Type: EventMissed, Data: `{"reason":"queue_full"}`})
	}
}

// rearmSchedules (re)arms the schedule for every scheduled operator, and prunes
// stale schedules for operators that no longer exist (e.g. soft-deleted) so stale
// cron jobs and tickers do not keep firing. Used on startup (resume) and after
// a YAML reload so cron/interval arms stay in sync with the persisted operator set.
func (s *Server) rearmSchedules(ctx context.Context) {
	operators, err := s.store.ListOperators(ctx, ListOpts{})
	if err != nil {
		logf("perchline: scheduler: rearm: list operators: %v", err)
		return
	}
	keep := make(map[string]bool, len(operators))
	for i := range operators {
		keep[operators[i].ID] = true
		if operators[i].Schedule != nil {
			s.sched.register(operators[i])
		}
	}
	s.sched.prune(keep)
}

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
