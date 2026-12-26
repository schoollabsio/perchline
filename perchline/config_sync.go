package perchline

import (
	"context"
	"path/filepath"
	"sync"
)

// ConfigSync owns the on-disk mirrors of the config: it writes the canonical
// agents.yaml snapshot from the store and re-arms the scheduler. Mutation
// paths (HTTP handlers and the proposal executor) call AfterMutation once
// instead of repeating the re-arm + snapshot pair by hand, so the two
// side effects cannot drift apart.
type ConfigSync struct {
	store   Store
	dataDir string
	sched   *scheduler
	mu      sync.Mutex
}

// NewConfigSync returns a ConfigSync over the given store, data dir, and
// scheduler.
func NewConfigSync(store Store, dataDir string, sched *scheduler) *ConfigSync {
	return &ConfigSync{store: store, dataDir: dataDir, sched: sched}
}

// AgentsFile writes the store's current (non-deleted) agents as the canonical
// YAML snapshot at <dataDir>/agents.yaml. Returns the number of agents
// written, or an error. Callers must not fail a mutation when this fails —
// the file is a convenience mirror of the store.
func (c *ConfigSync) AgentsFile(ctx context.Context) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	agents, err := c.store.ListAgents(ctx, ListOpts{})
	if err != nil {
		return 0, err
	}
	providers, err := c.store.ListProviders(ctx)
	if err != nil {
		return 0, err
	}
	cfg, err := ConfigFromAgents(agents, providers)
	if err != nil {
		return 0, err
	}
	path := filepath.Join(c.dataDir, "agents.yaml")
	if err := WriteConfigYAML(path, cfg); err != nil {
		return 0, err
	}
	return len(cfg.Agents), nil
}

// snapshot rewrites the canonical agents.yaml snapshot after a mutation.
// Failures are logged and never fail the API write — the file is a
// convenience mirror of the store.
func (c *ConfigSync) snapshot(ctx context.Context) {
	if _, err := c.AgentsFile(ctx); err != nil {
		logfErr("perchline: agents.yaml sync failed: %v", err)
	}
}

// rearm (re)arms the schedule for every scheduled agent, and prunes
// stale schedules for agents that no longer exist (e.g. soft-deleted) so stale
// cron jobs and tickers do not keep firing. Used on startup (resume) and after
// a YAML reload so cron/interval arms stay in sync with the persisted agent set.
func (c *ConfigSync) rearm(ctx context.Context) {
	agents, err := c.store.ListAgents(ctx, ListOpts{})
	if err != nil {
		logfErr("perchline: scheduler: rearm: list agents: %v", err)
		return
	}
	keep := make(map[string]bool, len(agents))
	for i := range agents {
		keep[agents[i].ID] = true
		if agents[i].Schedule != nil {
			c.sched.register(agents[i])
		}
	}
	c.sched.prune(keep)
}

// AfterMutation is the single entry point mutation paths call after changing
// the store: it re-arms the schedules and rewrites the YAML snapshot exactly
// once. Failures are logged, never returned — a mirror write must not fail
// the mutation that triggered it.
func (c *ConfigSync) AfterMutation(ctx context.Context) {
	c.rearm(ctx)
	c.snapshot(ctx)
}
