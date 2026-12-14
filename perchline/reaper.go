package perchline

import (
	"context"
	"time"
)

// defaultReaperInterval is how often the reaper scans the store for runs
// whose status is terminal but whose container is still running.
const defaultReaperInterval = 3 * time.Second

// reaperLoop is the periodic container reap: every opts.ReaperInterval it
// lists runs carrying a container ID (HasContainerID) and kills any whose
// status is terminal. This is the safety net that reaps containers of runs
// that ended without a successful teardown — e.g. killed host process,
// SIGKILLed server, or any leak the Close path missed.
// It is a no-op for in-process runs (no launcher) and for not-yet-terminal
// runs (their containers are still in use).
func (s *Server) reaperLoop(ctx context.Context) {
	interval := s.opts.ReaperInterval
	if interval <= 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.reapOnce(ctx)
		}
	}
}

// reapOnce performs a single reap pass over runs with a stored container ID.
// Terminal runs → Kill + clear the stored ID. Non-terminal runs are left
// alone. Errors are logged and ignored — the reaper must never crash.
func (s *Server) reapOnce(ctx context.Context) {
	runs, err := s.store.ListRuns(ctx, RunQuery{HasContainerID: true})
	if err != nil {
		logfErr("reaper: list runs: %v", err)
		return
	}
	for _, r := range runs {
		if r == nil || r.ContainerID == "" {
			continue
		}
		if !isTerminalStatus(r.Status) {
			continue
		}
		if s.launcher != nil {
			if err := s.launcher.Kill(ctx, r.ContainerID); err != nil {
				logfErr("reaper: kill %s: %v", r.ContainerID, err)
			}
		}
		if err := s.store.SetContainerID(ctx, r.ID, ""); err != nil {
			logfErr("reaper: clear container id for %s: %v", r.ID, err)
		}
	}
}
