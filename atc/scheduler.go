package atc

import (
	"context"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
)

// scheduler arms recurring jobs for scheduled agents and fires them onto the
// server's job channel. Cron schedules use robfig/cron/v3; interval schedules
// use a per-agent ticker. Missed runs (agent disabled, queue full, or the
// server down at fire time) are logged and never backfilled — the
// missed-run policy avoids run pile-ups after downtime.
type scheduler struct {
	srv     *Server
	cron    *cron.Cron
	mu      sync.Mutex
	cronJob map[string]cron.EntryID // agent id -> cron entry id
	ticks   map[string]*time.Ticker
	quit    chan struct{}
}

func newScheduler(s *Server) *scheduler {
	return &scheduler{
		srv:     s,
		cron:    cron.New(),
		cronJob: make(map[string]cron.EntryID),
		ticks:   make(map[string]*time.Ticker),
		quit:    make(chan struct{}),
	}
}

// start launches the cron engine. It is safe to call once per Server.
func (sc *scheduler) start() { sc.cron.Start() }

// FireForTest triggers a single scheduled invocation for agentID, exercising
// the same enqueue-and-missed-run logic the cron/interval timers call. It is a
// documented test seam for deterministically observing the scheduler's
// missed-run policy without waiting for a real timer.
func (s *Server) FireForTest(agentID, input string) {
	s.sched.fire(agentID, input)
}

// stop tears down the cron engine and all interval tickers.
func (sc *scheduler) stop() {
	sc.cron.Stop() // returns a context for in-flight jobs; not needed here
	sc.mu.Lock()
	for id, t := range sc.ticks {
		t.Stop()
		delete(sc.ticks, id)
	}
	sc.mu.Unlock()
	close(sc.quit)
}

// register (re)arms the schedule for a single agent. A disabled agent or one
// with no schedule is torn down instead.
func (sc *scheduler) register(a *Agent) {
	sc.unregister(a.ID)
	if !a.Enabled || a.Schedule == nil {
		return
	}
	if a.Schedule.Cron != "" {
		// Validate the spec up front so a bad cron expression is reported
		// once at register time rather than silently failing later.
		if _, err := cron.ParseStandard(a.Schedule.Cron); err != nil {
			logf("atc: scheduler: bad cron for %q (%q): %v", a.ID, a.Schedule.Cron, err)
			return
		}
		id, input := a.ID, a.Schedule.Input
		jobID, err := sc.cron.AddFunc(a.Schedule.Cron, func() { sc.fire(id, input) })
		if err != nil {
			logf("atc: scheduler: add cron for %q: %v", a.ID, err)
			return
		}
		sc.mu.Lock()
		sc.cronJob[a.ID] = jobID
		sc.mu.Unlock()
		return
	}

	// Interval schedule: a per-agent ticker.
	d, err := time.ParseDuration(a.Schedule.Interval)
	if err != nil || d <= 0 {
		logf("atc: scheduler: bad interval for %q (%q): %v", a.ID, a.Schedule.Interval, err)
		return
	}
	id, input := a.ID, a.Schedule.Input
	tick := time.NewTicker(d)
	sc.mu.Lock()
	sc.ticks[id] = tick
	sc.mu.Unlock()
	go func() {
		for {
			select {
			case <-tick.C:
				sc.fire(id, input)
			case <-sc.quit:
				tick.Stop()
				sc.mu.Lock()
				delete(sc.ticks, id)
				sc.mu.Unlock()
				return
			}
		}
	}()
}

// unregister tears down any schedule (cron or interval) for an agent.
func (sc *scheduler) unregister(id string) {
	sc.mu.Lock()
	if jobID, ok := sc.cronJob[id]; ok {
		sc.cron.Remove(jobID)
		delete(sc.cronJob, id)
	}
	if t, ok := sc.ticks[id]; ok {
		t.Stop()
		delete(sc.ticks, id)
	}
	sc.mu.Unlock()
}

// fire enqueues one scheduled invocation. It does not backfill: if the agent
// is disabled, unknown, or the queue is full, the run is recorded as missed
// and no execution is attempted.
func (sc *scheduler) fire(agentID, input string) {
	ctx := context.Background()
	a, err := sc.srv.store.GetAgent(ctx, agentID)
	if err != nil {
		logf("atc: scheduled run for %q missed: %v", agentID, err)
		return
	}
	if !a.Enabled {
		logf("atc: scheduled run for %q missed: agent disabled", agentID)
		return
	}
	now := time.Now().UTC()
	r := &Run{
		ID:        newID(),
		AgentID:   agentID,
		Trigger:   "schedule",
		Input:     input,
		Status:    StatusPending,
		StartedAt: &now,
	}
	if err := sc.srv.store.InsertRun(ctx, r); err != nil {
		logf("atc: scheduled run for %q missed: %v", agentID, err)
		return
	}
	select {
	case sc.srv.jobs <- Job{RunID: r.ID, AgentID: agentID, Input: input, Trigger: "schedule"}:
		sc.srv.queued.Add(1)
	default:
		// Queue full: this scheduled run is missed. Record it and do not
		// retry (missed-run policy).
		logf("atc: scheduled run for %q missed: queue full", agentID)
		r.Status = StatusError
		r.Error = "queue full"
		_ = sc.srv.store.UpdateRun(ctx, r)
		_ = sc.srv.store.AppendEvent(ctx, &RunEvent{RunID: r.ID, Type: EventMissed, Data: `{"reason":"queue_full"}`})
	}
}

// rearmSchedules (re)arms the schedule for every scheduled agent. Used on
// startup (resume) and after a YAML reload so cron/interval arms stay in sync
// with the persisted agent set.
func (s *Server) rearmSchedules(ctx context.Context) {
	agents, err := s.store.ListAgents(ctx, ListOpts{})
	if err != nil {
		logf("atc: scheduler: rearm: list agents: %v", err)
		return
	}
	for i := range agents {
		if agents[i].Schedule != nil {
			s.sched.register(agents[i])
		}
	}
}
