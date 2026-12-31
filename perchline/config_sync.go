package perchline

import (
	"context"
	"path/filepath"
	"sync"
)

// ConfigSync owns the on-disk mirrors of the config: it writes the canonical
// agents.yaml snapshot from the store and, when a mutation can change which
// operators exist, re-arms the scheduler. Mutation paths (HTTP handlers and
// the proposal executor) call one of the two entry points below — AfterMutation
// for operator mutations, SyncSnapshot for provider mutations — instead of
// repeating the snapshot write by hand, so the side effects cannot drift apart.
//
// The rule is "a provider change must not touch the scheduler": a provider
// edit cannot add, remove, or re-schedule an operator, so re-arming on that
// path would only unregister and recreate cron entries and interval tickers,
// delaying or skipping scheduled runs for no benefit.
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

// OperatorsFile writes the store's current (non-deleted) operators as the
// canonical YAML snapshot at <dataDir>/agents.yaml. Returns the number of
// operators written, or an error. Callers must not fail a mutation when this
// fails — the file is a convenience mirror of the store.
func (c *ConfigSync) OperatorsFile(ctx context.Context) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	operators, err := c.store.ListOperators(ctx, ListOpts{})
	if err != nil {
		return 0, err
	}
	providers, err := c.store.ListProviders(ctx)
	if err != nil {
		return 0, err
	}
	lines, err := c.store.ListLines(ctx)
	if err != nil {
		return 0, err
	}
	cfg, err := ConfigFromOperatorsAndLines(operators, lines, providers)
	if err != nil {
		return 0, err
	}
	path := filepath.Join(c.dataDir, "agents.yaml")
	if err := WriteConfigYAML(path, cfg); err != nil {
		return 0, err
	}
	return len(cfg.Operators), nil
}

// SyncSnapshot is the snapshot-only mutation side effect: it rewrites the
// canonical agents.yaml mirror from the store and leaves the scheduler
// untouched. Provider mutations call it, because the set of operators and
// their schedules are unchanged by a provider write. Failures are logged and
// never returned — a mirror write must not fail the mutation that triggered it.
func (c *ConfigSync) SyncSnapshot(ctx context.Context) {
	c.snapshot(ctx)
}

// snapshot rewrites the canonical agents.yaml snapshot after a mutation.
// Failures are logged and never fail the API write — the file is a
// convenience mirror of the store.
func (c *ConfigSync) snapshot(ctx context.Context) {
	if _, err := c.OperatorsFile(ctx); err != nil {
		logfErr("perchline: agents.yaml sync failed: %v", err)
	}
}

// rearm (re)arms the schedule for every scheduled operator, and prunes
// stale schedules for operators that no longer exist (e.g. soft-deleted) so
// stale cron jobs and tickers do not keep firing. Used on startup (resume)
// and after a YAML reload so cron/interval arms stay in sync with the
// persisted operator set.
func (c *ConfigSync) rearm(ctx context.Context) {
	operators, err := c.store.ListOperators(ctx, ListOpts{})
	if err != nil {
		logfErr("perchline: scheduler: rearm: list operators: %v", err)
		return
	}
	keep := make(map[string]bool, len(operators))
	for i := range operators {
		keep[operators[i].ID] = true
		if operators[i].Schedule != nil {
			c.sched.register(operators[i])
		}
	}
	c.sched.prune(keep)
}

// AfterMutation is the entry point operator mutations call after changing the
// store: it re-arms the schedules and rewrites the YAML snapshot exactly once.
// Provider mutations use SyncSnapshot instead, since they cannot change the
// scheduled operator set. Failures are logged, never returned — a mirror write
// must not fail the mutation that triggered it.
func (c *ConfigSync) AfterMutation(ctx context.Context) {
	c.rearm(ctx)
	c.snapshot(ctx)
}
