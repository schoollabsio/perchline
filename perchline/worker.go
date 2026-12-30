package perchline

import "context"

// startWorkers launches the bounded worker pool (maxConc goroutines) that
// drains the job channel. It is idempotent per Start call.
func (s *Server) startWorkers() {
	for i := 0; i < s.maxConc; i++ {
		s.wg.Add(1)
		go s.work()
	}
}

// work is one worker: pulls jobs and executes them with a per-job context.
// The per-job context carries the operator's max_runtime timeout; the worker
// pool itself is bounded by maxConc, giving natural backpressure.
func (s *Server) work() {
	defer s.wg.Done()
	for job := range s.jobs {
		s.queued.Add(-1)
		s.running.Add(1)
		s.processJob(job)
		s.running.Add(-1)
	}
}

// processJob executes one queued job with a per-job cancellable context.
// The cancel func is registered in the server so StopRun can stop an
// in-flight run.
func (s *Server) processJob(job Job) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer s.unregisterCancel(job.RunID)
	s.registerCancel(job.RunID, cancel)
	r, _ := s.store.GetRun(ctx, job.RunID)
	if r == nil {
		return
	}
	// The run may have been stopped while queued: skip it entirely.
	if IsTerminalStatus(r.Status) {
		return
	}
	// The operator must still be visible at launch time: an operator that is
	// missing or soft-deleted is never started, the same rule the API enforces.
	a, err := s.getLiveOperator(ctx, job.OperatorID)
	if err != nil {
		s.exec.finish(r, StatusError, "", err.Error(), "", 0, 0, 0)
		return
	}
	if !a.Enabled {
		s.exec.finish(r, StatusError, "", "operator disabled", a.Model, 0, 0, 0)
		return
	}
	if s.launcher != nil {
		_ = s.runInContainer(ctx, r, a)
	} else {
		s.exec.executeOperatorRun(ctx, r, a)
	}
}
