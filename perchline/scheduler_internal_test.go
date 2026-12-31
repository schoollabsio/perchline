package perchline

import (
	"context"
	"sync"
	"testing"
	"time"
)

// TestIntervalStaggerChecks the hash-based de-phasing of interval schedules:
// offsets stay within [0, interval), are stable across calls, and actually
// spread distinct operators apart so identically-intervalled operators never fire
// in the same instant.
func TestIntervalStagger(t *testing.T) {
	interval := 5 * time.Minute
	ids := []string{
		"builder", "cocnut-product-operator", "alpha", "beta", "gamma",
		"delta", "epsilon", "zeta", "eta", "theta",
	}
	seen := map[time.Duration]bool{}
	for _, id := range ids {
		off := intervalStagger(id, interval)
		if off < 0 || off >= interval {
			t.Fatalf("offset for %q = %v, want [0, %v)", id, off, interval)
		}
		// Stable across calls (re-arms keep the same offset).
		if off != intervalStagger(id, interval) {
			t.Fatalf("offset for %q is not stable", id)
		}
		seen[off] = true
	}
	// The two operators scheduled together in the reference config must de-phase.
	if intervalStagger("builder", interval) == intervalStagger("cocnut-product-operator", interval) {
		t.Fatal("builder and cocnut-product-operator share the same stagger offset")
	}
	// Offsets are spread, not constant, across distinct operators.
	if len(seen) < 2 {
		t.Fatalf("stagger offsets do not spread operators: %v", seen)
	}
	// Degenerate intervals produce no offset.
	if off := intervalStagger("builder", 0); off != 0 {
		t.Fatalf("zero interval offset = %v, want 0", off)
	}
	if off := intervalStagger("builder", -time.Second); off != 0 {
		t.Fatalf("negative interval offset = %v, want 0", off)
	}
}

// lifecycleStoreStub is a minimal in-package Store that always reports the
// operator as missing, so the scheduler's ticker path can be exercised without
// the (perchline-importing) real store. It counts GetOperator visits so the test can
// observe that the ticker fired.
type lifecycleStoreStub struct {
	mu     sync.Mutex
	visits int
}

func (s *lifecycleStoreStub) CreateOperator(ctx context.Context, a *Operator) error { return nil }
func (s *lifecycleStoreStub) GetOperator(ctx context.Context, id string) (*Operator, error) {
	s.mu.Lock()
	s.visits++
	s.mu.Unlock()
	return nil, ErrOperatorNotFound
}
func (s *lifecycleStoreStub) UpdateOperator(ctx context.Context, a *Operator) error { return nil }
func (s *lifecycleStoreStub) DeleteOperator(ctx context.Context, id string) error   { return nil }
func (s *lifecycleStoreStub) ListOperators(ctx context.Context, opts ListOpts) ([]*Operator, error) {
	return nil, nil
}
func (s *lifecycleStoreStub) CreateLine(ctx context.Context, l *Line) error { return nil }
func (s *lifecycleStoreStub) GetLine(ctx context.Context, id string) (*Line, error) {
	return nil, ErrLineNotFound
}
func (s *lifecycleStoreStub) UpdateLine(ctx context.Context, l *Line) error   { return ErrLineNotFound }
func (s *lifecycleStoreStub) DeleteLine(ctx context.Context, id string) error { return ErrLineNotFound }
func (s *lifecycleStoreStub) ListLines(ctx context.Context) ([]*Line, error)  { return nil, nil }
func (s *lifecycleStoreStub) ListProviders(ctx context.Context) (map[string]CustomProvider, error) {
	return map[string]CustomProvider{}, nil
}
func (s *lifecycleStoreStub) GetProvider(ctx context.Context, name string) (*CustomProvider, error) {
	return nil, ErrProviderNotFound
}
func (s *lifecycleStoreStub) CreateProvider(ctx context.Context, name string, p CustomProvider) error {
	return nil
}
func (s *lifecycleStoreStub) UpdateProvider(ctx context.Context, name string, p CustomProvider) error {
	return nil
}
func (s *lifecycleStoreStub) DeleteProvider(ctx context.Context, name string) error { return nil }
func (s *lifecycleStoreStub) InsertRun(ctx context.Context, r *Run) error           { return nil }
func (s *lifecycleStoreStub) GetRun(ctx context.Context, id string) (*Run, error) {
	return nil, nil
}
func (s *lifecycleStoreStub) UpdateRun(ctx context.Context, r *Run) error { return nil }
func (s *lifecycleStoreStub) ListRuns(ctx context.Context, q RunQuery) ([]*Run, error) {
	return nil, nil
}
func (s *lifecycleStoreStub) SetContainerID(ctx context.Context, runID, id string) error {
	return nil
}
func (s *lifecycleStoreStub) AppendEvent(ctx context.Context, e *RunEvent) error { return nil }
func (s *lifecycleStoreStub) ListEvents(ctx context.Context, runID string, afterSeq int) ([]*RunEvent, error) {
	return nil, nil
}

func (s *lifecycleStoreStub) ListSecrets(ctx context.Context) ([]SecretMeta, error) {
	return nil, nil
}
func (s *lifecycleStoreStub) ResolveSecret(ctx context.Context, name string) (string, bool) {
	return "", false
}
func (s *lifecycleStoreStub) SeedSecret(ctx context.Context, name, value string) error { return nil }
func (s *lifecycleStoreStub) SetSecret(ctx context.Context, name, value string) error  { return nil }
func (s *lifecycleStoreStub) DeleteSecret(ctx context.Context, name string) error      { return nil }

// TestIntervalTickerLifecycle registers an interval operator on a real scheduler
// (with a short interval) and verifies the ticker goroutine starts, fires,
// and tears down cleanly on unregister.
func TestIntervalTickerLifecycle(t *testing.T) {
	st := &lifecycleStoreStub{}
	srv := &Server{store: st}
	sched := newScheduler(srv)
	defer sched.stop()

	operator := &Operator{
		ID:       "lifecycle-operator",
		Name:     "Lifecycle",
		Prompt:   "p",
		Model:    "m",
		Enabled:  true,
		Schedule: &Schedule{Interval: "2ms"},
	}
	sched.register(operator)

	live := func() *time.Ticker {
		sched.mu.Lock()
		defer sched.mu.Unlock()
		return sched.ticks["lifecycle-operator"]
	}

	// The ticker is created asynchronously (after the hash-derived stagger).
	deadline := time.Now().Add(2 * time.Second)
	for live() == nil {
		if time.Now().After(deadline) {
			t.Fatal("interval ticker was not created")
		}
		time.Sleep(time.Millisecond)
	}

	// The ticker fires: the stub store observes GetOperator calls.
	deadline = time.Now().Add(2 * time.Second)
	for {
		st.mu.Lock()
		visits := st.visits
		st.mu.Unlock()
		if visits > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scheduled operator did not fire")
		}
		time.Sleep(time.Millisecond)
	}

	// unregister tears the registration down; the goroutine's defer removes
	// the ticker and unregister closes the done channel.
	sched.unregister("lifecycle-operator")
	deadline = time.Now().Add(2 * time.Second)
	for live() != nil {
		if time.Now().After(deadline) {
			t.Fatal("interval ticker was not torn down after unregister")
		}
		time.Sleep(time.Millisecond)
	}
	sched.mu.Lock()
	_, leaked := sched.done["lifecycle-operator"]
	sched.mu.Unlock()
	if leaked {
		t.Fatal("done channel leaked after unregister")
	}
}
