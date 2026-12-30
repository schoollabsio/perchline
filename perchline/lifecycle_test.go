package perchline

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"
)

// recordingRunStore is a minimal in-memory RunStore used to exercise the
// run-lifecycle owner without the (perchline-importing) real store. It keeps
// runs and their event streams in maps and assigns sequence numbers the same
// way the memory store does, so tests can assert the exact terminal field set
// and the closing event a writer produced.
type recordingRunStore struct {
	mu       sync.Mutex
	runs     map[string]*Run
	events   map[string][]*RunEvent
	nextSeq  map[string]int
	failEdit error // when non-nil, UpdateRun returns this error to simulate a store failure
}

func newRecordingRunStore() *recordingRunStore {
	return &recordingRunStore{
		runs:    map[string]*Run{},
		events:  map[string][]*RunEvent{},
		nextSeq: map[string]int{},
	}
}

func (s *recordingRunStore) InsertRun(ctx context.Context, r *Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	clone := *r
	s.runs[r.ID] = &clone
	return nil
}

func (s *recordingRunStore) GetRun(ctx context.Context, id string) (*Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[id]
	if !ok {
		return nil, ErrRunNotFound
	}
	clone := *r
	return &clone, nil
}

func (s *recordingRunStore) UpdateRun(ctx context.Context, r *Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failEdit != nil {
		return s.failEdit
	}
	clone := *r
	s.runs[r.ID] = &clone
	return nil
}

func (s *recordingRunStore) ListRuns(ctx context.Context, q RunQuery) ([]*Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Run
	for _, r := range s.runs {
		clone := *r
		out = append(out, &clone)
	}
	return out, nil
}

func (s *recordingRunStore) SetContainerID(ctx context.Context, runID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[runID]
	if !ok {
		return ErrRunNotFound
	}
	r.ContainerID = id
	return nil
}

func (s *recordingRunStore) AppendEvent(ctx context.Context, e *RunEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextSeq[e.RunID]++
	e.Seq = s.nextSeq[e.RunID]
	if e.CreatedAt == nil {
		now := time.Now().UTC()
		e.CreatedAt = &now
	}
	clone := *e
	s.events[e.RunID] = append(s.events[e.RunID], &clone)
	return nil
}

func (s *recordingRunStore) ListEvents(ctx context.Context, runID string, afterSeq int) ([]*RunEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*RunEvent
	for _, e := range s.events[runID] {
		if e.Seq > afterSeq {
			clone := *e
			out = append(out, &clone)
		}
	}
	return out, nil
}

// eventsFor returns a snapshot of the stored events for a run, in sequence order.
func (s *recordingRunStore) eventsFor(runID string) []*RunEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]*RunEvent(nil), s.events[runID]...)
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

// TestTerminalFields checks the single owner of the terminal field set: every
// field the rule names is computed, ContainerID is never touched, and
// DurationMs is derived from StartedAt.
func TestTerminalFields(t *testing.T) {
	started := time.Now().Add(-2 * time.Second).UTC()
	r := &Run{ID: "r1", Status: StatusRunning, ContainerID: "c-old", StartedAt: &started}
	terminalFields(r, StatusOK, "done", "", 12, 34, 0.5)

	if r.Status != StatusOK {
		t.Fatalf("status = %q, want %q", r.Status, StatusOK)
	}
	if r.Output != "done" || r.Error != "" {
		t.Fatalf("output/error = %q/%q, want %q/%q", r.Output, r.Error, "done", "")
	}
	if r.TokensIn != 12 || r.TokensOut != 34 || r.CostUSD != 0.5 {
		t.Fatalf("tokens/cost = %d/%d/%f, want 12/34/0.5", r.TokensIn, r.TokensOut, r.CostUSD)
	}
	if r.EndedAt == nil {
		t.Fatal("ended_at is unset, want set")
	}
	if r.ContainerID != "c-old" {
		t.Fatalf("container_id = %q, want it left unchanged at %q", r.ContainerID, "c-old")
	}
	if r.DurationMs < 2000 {
		t.Fatalf("duration_ms = %d, want >= 2000 (started 2s ago)", r.DurationMs)
	}
	if r.EndedAt.Before(started) {
		t.Fatalf("ended_at %v is before started_at %v", r.EndedAt, started)
	}
}

// TestTerminalFieldsLeavesContainerIDAlone is a regression guard: the terminal
// field set never assigns ContainerID, so a mid-stream cancellation cannot
// clobber the container ID the executor tracked.
func TestTerminalFieldsLeavesContainerIDAlone(t *testing.T) {
	r := &Run{ID: "r1", Status: StatusPending, ContainerID: "c-123"}
	terminalFields(r, StatusCancelled, "", "run stopped", 0, 0, 0)
	if r.ContainerID != "c-123" {
		t.Fatalf("container_id = %q, want %q (must be preserved)", r.ContainerID, "c-123")
	}
}

// TestRunLifecycleFinalizeWritesTerminalAndEvent walks a pending run through
// the lifecycle owner's finalize and asserts the full terminal field set is
// persisted and the closing event is recorded on the stream.
func TestRunLifecycleFinalizeWritesTerminalAndEvent(t *testing.T) {
	store := newRecordingRunStore()
	hub := newEventHub()
	life := newRunLifecycle(store, hub)

	if err := store.InsertRun(context.Background(), &Run{
		ID: "r1", OperatorID: "op", Status: StatusPending,
	}); err != nil {
		t.Fatal(err)
	}
	r, err := store.GetRun(context.Background(), "r1")
	if err != nil {
		t.Fatal(err)
	}
	if err := life.finalize(context.Background(), r, StatusCancelled, "partial output", "run stopped", 10, 20, 0.03); err != nil {
		t.Fatal(err)
	}

	got, err := store.GetRun(context.Background(), "r1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusCancelled {
		t.Fatalf("status = %q, want %q", got.Status, StatusCancelled)
	}
	if got.Output != "partial output" || got.Error != "run stopped" {
		t.Fatalf("output/error = %q/%q, want %q/%q", got.Output, got.Error, "partial output", "run stopped")
	}
	if got.TokensIn != 10 || got.TokensOut != 20 || got.CostUSD != 0.03 {
		t.Fatalf("tokens/cost = %d/%d/%f, want 10/20/0.03", got.TokensIn, got.TokensOut, got.CostUSD)
	}
	if got.EndedAt == nil {
		t.Fatal("ended_at is unset, want set")
	}

	events := store.eventsFor("r1")
	if len(events) != 1 {
		t.Fatalf("event count = %d, want 1", len(events))
	}
	if events[0].Type != EventError {
		t.Fatalf("event type = %q, want %q", events[0].Type, EventError)
	}
	if events[0].Seq != 1 {
		t.Fatalf("event seq = %d, want 1", events[0].Seq)
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(events[0].Data), &payload); err != nil {
		t.Fatalf("event data is not JSON: %v", err)
	}
	if payload["status"] != StatusCancelled || payload["error"] != "run stopped" {
		t.Fatalf("event payload = %v, want status/error for cancelled/run stopped", payload)
	}
}

// TestRunLifecycleFinalizeRefusesTerminalOverwrite checks the overwrite guard:
// a run that already reached a terminal status is never clobbered, so the
// finish record's status wins and no extra closing event is recorded.
func TestRunLifecycleFinalizeRefusesTerminalOverwrite(t *testing.T) {
	store := newRecordingRunStore()
	life := newRunLifecycle(store, newEventHub())

	if err := store.InsertRun(context.Background(), &Run{
		ID: "r1", OperatorID: "op", Status: StatusOK, Output: "already done",
	}); err != nil {
		t.Fatal(err)
	}
	r, err := store.GetRun(context.Background(), "r1")
	if err != nil {
		t.Fatal(err)
	}
	// A late-arriving error must not overwrite the terminal ok status.
	if err := life.finalize(context.Background(), r, StatusError, "", "boom", 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetRun(context.Background(), "r1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusOK || got.Output != "already done" {
		t.Fatalf("status/output = %q/%q, want ok/%q (must not be overwritten)", got.Status, got.Output, "already done")
	}
	if evts := store.eventsFor("r1"); len(evts) != 0 {
		t.Fatalf("event count = %d, want 0 (no closing event on an already-terminal run)", len(evts))
	}
}

// TestRunLifecyclePublishDeliversToStoreAndSSE checks the single event rule:
// publish records the event on the stored stream and fans the same event out to
// an SSE subscriber.
func TestRunLifecyclePublishDeliversToStoreAndSSE(t *testing.T) {
	store := newRecordingRunStore()
	hub := newEventHub()
	if err := store.InsertRun(context.Background(), &Run{
		ID: "r1", OperatorID: "op", Status: StatusPending,
	}); err != nil {
		t.Fatal(err)
	}
	life := newRunLifecycle(store, hub)

	sub := hub.subscribe("r1")
	defer hub.unsubscribe("r1", sub)

	ev := &RunEvent{RunID: "r1", Type: EventText, Data: "hello"}
	life.publish(context.Background(), ev)
	if ev.Seq != 1 {
		t.Fatalf("event seq = %d, want 1 (assigns on append)", ev.Seq)
	}
	stored := store.eventsFor("r1")
	if len(stored) != 1 || stored[0].Type != EventText {
		t.Fatalf("stored events = %d, want 1 %q event", len(stored), EventText)
	}
	select {
	case got := <-sub:
		if got.RunID != "r1" || got.Type != EventText {
			t.Fatalf("SSE event = %+v, want r1/text", got)
		}
	case <-time.After(time.Second):
		t.Fatal("SSE subscriber did not receive the event")
	}
}

// TestRunLifecycleFinalizePropagatesStoreError checks the persistence contract:
// a store failure on UpdateRun surfaces to the caller, so the stop path can
// report it instead of swallowing a failed write.
func TestRunLifecycleFinalizePropagatesStoreError(t *testing.T) {
	store := newRecordingRunStore()
	store.failEdit = errors.New("disk on fire")
	life := newRunLifecycle(store, newEventHub())

	if err := store.InsertRun(context.Background(), &Run{
		ID: "r1", OperatorID: "op", Status: StatusPending,
	}); err != nil {
		t.Fatal(err)
	}
	r, err := store.GetRun(context.Background(), "r1")
	if err != nil {
		t.Fatal(err)
	}
	err = life.finalize(context.Background(), r, StatusError, "", "boom", 0, 0, 0)
	if err == nil {
		t.Fatal("finalize returned nil, want the store error")
	}
	if !errors.Is(err, store.failEdit) {
		t.Fatalf("finalize error = %v, want it to wrap the store error", err)
	}
	// A failed write must not record a closing event on the stream.
	if evts := store.eventsFor("r1"); len(evts) != 0 {
		t.Fatalf("event count = %d, want 0 (no event on a failed persist)", len(evts))
	}
}

// TestRunLifecycleFinalizeOKRecordsNoClosingEvent checks the ok path: a run
// that reached ok has already recorded its complete event upstream, so finalize
// adds nothing to the stream.
func TestRunLifecycleFinalizeOKRecordsNoClosingEvent(t *testing.T) {
	store := newRecordingRunStore()
	life := newRunLifecycle(store, newEventHub())

	if err := store.InsertRun(context.Background(), &Run{
		ID: "r1", OperatorID: "op", Status: StatusRunning,
	}); err != nil {
		t.Fatal(err)
	}
	// The upstream complete event, recorded before finalize.
	if err := store.AppendEvent(context.Background(), &RunEvent{
		RunID: "r1", Type: EventComplete, Data: "result",
	}); err != nil {
		t.Fatal(err)
	}
	r, err := store.GetRun(context.Background(), "r1")
	if err != nil {
		t.Fatal(err)
	}
	if err := life.finalize(context.Background(), r, StatusOK, "done", "", 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	events := store.eventsFor("r1")
	if len(events) != 1 || events[0].Type != EventComplete {
		t.Fatalf("events = %+v, want only the upstream complete event", events)
	}
	got, err := store.GetRun(context.Background(), "r1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusOK {
		t.Fatalf("status = %q, want %q", got.Status, StatusOK)
	}
}
