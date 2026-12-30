package perchline

import (
	"context"
	"encoding/json"
	"time"
)

// runLifecycle is the single owner of the "mark a Run terminal and persist it"
// rule. It computes the terminal field set on a Run, persists it through the
// RunStore, and records the closing event on the run's stream, so "terminal
// status written" and "terminal event recorded" can never drift apart.
//
// The terminal field set is fixed: Status, Output, Error, TokensIn, TokensOut,
// CostUSD, EndedAt, and DurationMs (derived from StartedAt). Nothing else is
// assigned, and ContainerID is never touched: an empty incoming value
// preserves the stored one, because the finish record written by the streaming
// goroutine never knows the container ID.
type runLifecycle struct {
	runs RunStore
	hub  *eventHub
}

func newRunLifecycle(runs RunStore, hub *eventHub) *runLifecycle {
	return &runLifecycle{runs: runs, hub: hub}
}

// terminalFields computes the terminal field set on r: Status, Output, Error,
// TokensIn, TokensOut, CostUSD, EndedAt, and DurationMs (derived from
// StartedAt). It assigns nothing else, and never touches ContainerID: an empty
// incoming value preserves the stored one, because the finish record written by
// the streaming goroutine never knows the container ID.
//
// This is the one place the terminal field set is computed. Every writer of a
// run outcome — the executor's settle, the container runner's finish records,
// the stop path, and the scheduler's dropped runs — routes through it, so the
// set cannot drift between call sites.
func terminalFields(r *Run, status, output, errMsg string, in, out int, cost float64) {
	now := time.Now().UTC()
	r.Status, r.Output, r.Error = status, output, errMsg
	r.TokensIn, r.TokensOut, r.CostUSD = in, out, cost
	r.EndedAt = &now
	if r.StartedAt != nil {
		r.DurationMs = now.Sub(*r.StartedAt).Milliseconds()
	}
}

// publish records an event on the run's stream and fans it out over SSE. It is
// the only writer of run events: the executor, the container runner, and the
// scheduler all route their events through it, so a recorded event always
// reaches SSE subscribers.
func (l *runLifecycle) publish(ctx context.Context, ev *RunEvent) {
	if err := l.runs.AppendEvent(ctx, ev); err != nil {
		logfErr("perchline: append event for run %s: %v", ev.RunID, err)
	}
	if l.hub != nil {
		l.hub.notify(ev.RunID, *ev)
	}
}

// finalize computes the terminal field set on r, persists it, and records the
// closing event on the run's stream. It refuses to overwrite a Run that is
// already terminal, so a finish record's status is never clobbered, and it
// returns the store's error (a typed sentinel on a missing id) to the caller.
//
// A run that did not reach "ok" always records its outcome on the stream, so
// a cancelled, timed-out, or dropped run is visible in the stored stream and
// over SSE just like a completed one. A run that reached "ok" has already
// recorded its "complete" event upstream (pi's agent_settled, or the
// container's stream record), so there is nothing left to close.
func (l *runLifecycle) finalize(ctx context.Context, r *Run, status, output, errMsg string, in, out int, cost float64) error {
	if IsTerminalStatus(r.Status) {
		return nil // a terminal record is never overwritten
	}
	terminalFields(r, status, output, errMsg, in, out, cost)
	if err := l.runs.UpdateRun(ctx, r); err != nil {
		return err
	}
	if status != StatusOK {
		l.publish(ctx, &RunEvent{
			RunID: r.ID,
			Type:  EventError,
			Data:  closingData(status, errMsg),
		})
	}
	return nil
}

// closingData is the payload of the stream's closing event: the terminal status
// and the failure detail, so a subscriber reading the stream alone knows why a
// run stopped without re-fetching the run.
func closingData(status, errMsg string) string {
	b, _ := json.Marshal(map[string]any{"status": status, "error": errMsg})
	return string(b)
}
