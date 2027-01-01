package perchline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// newIdleServer builds a server with a memory store but does NOT start the
// worker pool or scheduler, so the job queue behaves deterministically in
// tests (nothing drains it).
func newIdleServer(t *testing.T, st perchline.Store) *perchline.Server {
	t.Helper()
	srv, err := perchline.New(perchline.Options{APIToken: testAPIToken, DataDir: t.TempDir(), MaxConc: 1, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return srv
}

// TestSchedulerFireMissedUnknownOperator verifies fire() records no run for an
// operator that does not exist (missed-run policy: no backfill).
func TestSchedulerFireMissedUnknownOperator(t *testing.T) {
	srv := newIdleServer(t, store.NewMemory())
	ctx := context.Background()
	srv.FireForTest("nope", "")
	runs, err := srv.Store().ListRuns(ctx, perchline.RunQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 0 {
		t.Fatalf("expected no runs, got %d", len(runs))
	}
}

// TestSchedulerFireMissedDisabledOperator verifies fire() records no run for a
// disabled operator at fire time.
func TestSchedulerFireMissedDisabledOperator(t *testing.T) {
	srv := newIdleServer(t, store.NewMemory())
	ctx := context.Background()
	if err := srv.Store().CreateOperator(ctx, &perchline.Operator{ID: "d", Enabled: false, Prompt: "p"}); err != nil {
		t.Fatal(err)
	}
	srv.FireForTest("d", "")
	runs, err := srv.Store().ListRuns(ctx, perchline.RunQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 0 {
		t.Fatalf("expected no runs for disabled operator, got %d", len(runs))
	}
}

// TestSchedulerFireMissedQueueFull verifies fire() records a missed run (error
// status + missed event) when the job queue is full instead of backfilling.
func TestSchedulerFireMissedQueueFull(t *testing.T) {
	srv := newIdleServer(t, store.NewMemory())
	ctx := context.Background()
	if err := srv.Store().CreateOperator(ctx, &perchline.Operator{ID: "f", Enabled: true, Prompt: "p"}); err != nil {
		t.Fatal(err)
	}
	// Fill the job queue until Invoke reports it full (no workers running).
	for {
		_, err := srv.Invoke(ctx, "f", "x", "test")
		if err != nil {
			if errors.Is(err, perchline.ErrQueueFull) {
				break
			}
			t.Fatal(err)
		}
	}
	srv.FireForTest("f", "")
	runs, err := srv.Store().ListRuns(ctx, perchline.RunQuery{})
	if err != nil {
		t.Fatal(err)
	}
	var missed *perchline.Run
	for _, r := range runs {
		if r.Trigger == "schedule" {
			missed = r
		}
	}
	if missed == nil {
		t.Fatalf("expected a missed scheduled run, got %d runs", len(runs))
	}
	if missed.Status != perchline.StatusError || missed.Error != "queue full" {
		t.Fatalf("missed run status = %q error = %q", missed.Status, missed.Error)
	}
	events, err := srv.Store().ListEvents(ctx, missed.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	sawMissed := false
	for _, e := range events {
		if e.Type == perchline.EventMissed {
			sawMissed = true
		}
	}
	if !sawMissed {
		t.Fatalf("expected a missed event, got %d events", len(events))
	}
}
