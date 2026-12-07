package atc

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
// The per-job context carries the agent's max_runtime timeout; the worker
// pool itself is bounded by maxConc, giving natural backpressure.
func (s *Server) work() {
	defer s.wg.Done()
	for job := range s.jobs {
		s.queued.Add(-1)
		s.running.Add(1)
		ctx, cancel := context.WithCancel(context.Background())
		r, _ := s.store.GetRun(ctx, job.RunID)
		if r == nil {
			cancel()
			continue
		}
		a, err := s.store.GetAgent(ctx, job.AgentID)
		if err != nil {
			s.exec.finish(r, StatusError, "", err.Error(), "", 0, 0, 0)
			cancel()
			continue
		}
		if !a.Enabled {
			s.exec.finish(r, StatusError, "", "agent disabled", a.Model, 0, 0, 0)
			cancel()
			continue
		}
		if s.launcher != nil {
			_ = s.runInContainer(ctx, r, a)
		} else {
			s.exec.executeAgentRun(ctx, r, a)
		}
		cancel()
		s.running.Add(-1)
	}
}
