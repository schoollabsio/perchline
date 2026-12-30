package perchline_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/piadapter"
	"github.com/schoollabsio/perchline/piwire"
	"github.com/schoollabsio/perchline/store"
)

// fakePiSession is a PiSession backed by a canned record stream, so the pi
// dispatch path can be exercised without spawning a process. It is the
// counterpart of fakeLauncher (the ContainerLauncher fake).
type fakePiSession struct {
	mu        sync.Mutex
	prompted  []piwire.Prompt
	killCall  int
	closeCall int
	waitCall  int
	events    chan piwire.Event
}

func (f *fakePiSession) SendPrompt(_ context.Context, p piwire.Prompt) (piwire.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prompted = append(f.prompted, p)
	return piwire.Response{ID: p.ID, Command: p.Type, Success: true}, nil
}

func (f *fakePiSession) Events() <-chan piwire.Event { return f.events }

func (f *fakePiSession) Kill() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.killCall++
	return nil
}

func (f *fakePiSession) Wait() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.waitCall++
	return nil
}

func (f *fakePiSession) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closeCall++
	return nil
}

// promptMessage returns the message of the n-th prompt sent to the session.
func (f *fakePiSession) promptMessage(n int) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if n >= len(f.prompted) {
		return ""
	}
	return f.prompted[n].Message
}

// fakePiLauncher hands out a pre-canned session, or fails on demand, so the pi
// dispatch path can be tested without a sidecar process.
type fakePiLauncher struct {
	mu       sync.Mutex
	session  *fakePiSession
	specs    []piwire.LaunchConfig
	starts   int
	failWith error
}

func (f *fakePiLauncher) Start(cfg piwire.LaunchConfig) (perchline.PiSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts++
	if f.failWith != nil {
		return nil, f.failWith
	}
	f.specs = append(f.specs, cfg)
	if f.session == nil {
		return nil, errors.New("fakePiLauncher: no session configured")
	}
	return f.session, nil
}

// launchConfigs returns the launch configs the launcher was handed, in order.
func (f *fakePiLauncher) launchConfigs() []piwire.LaunchConfig {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]piwire.LaunchConfig(nil), f.specs...)
}

// adapterPiLauncher spawns pi through piadapter, the way the production wiring
// does (see cmd/perchline/pilaunch.go), so the integration tests drive the fake
// pi through the same seam production code uses.
type adapterPiLauncher struct{}

func (adapterPiLauncher) Start(cfg piwire.LaunchConfig) (perchline.PiSession, error) {
	return piadapter.StartProcess(cfg)
}

var (
	_ perchline.PiSession  = (*fakePiSession)(nil)
	_ perchline.PiLauncher = (*fakePiLauncher)(nil)
	_ perchline.PiLauncher = adapterPiLauncher{}
	_ perchline.PiSession  = (*piadapter.Client)(nil)
)

// piEvent builds a raw pi wire record of the given type.
func piEvent(typ string, data map[string]any) piwire.Event {
	raw, err := json.Marshal(data)
	if err != nil {
		panic(err)
	}
	return piwire.Event{Type: typ, Raw: raw}
}

// waitForPolls polls until cond holds. The sidecar teardown calls (Close, Wait,
// Kill) happen after the terminal run is written back to the store, so they are
// not yet observable the moment a run reaches a terminal status.
func waitForPolls(t *testing.T, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// newInjectedServer starts a server whose pi sidecar comes from the given
// launcher, so the test drives the pi path without spawning a process.
func newInjectedServer(t *testing.T, st perchline.Store, la perchline.PiLauncher) *perchline.Server {
	t.Helper()
	srv, err := perchline.New(perchline.Options{
		DataDir:    t.TempDir(),
		MaxConc:    2,
		PiBinary:   "pi",
		Store:      st,
		PiLauncher: la,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return srv
}

// newSeamOperator registers the operator the seam tests invoke.
func newSeamOperator(t *testing.T, st perchline.Store) {
	t.Helper()
	a := &perchline.Operator{
		ID:      "pi-seam",
		Name:    "Pi Seam",
		Prompt:  "Summarize the inbox",
		Model:   "anthropic/claude-sonnet-4-6",
		Enabled: true,
	}
	if err := st.CreateOperator(context.Background(), a); err != nil {
		t.Fatal(err)
	}
}

// TestPiLauncherInjectionDrivesRun checks the seam: the executor reaches the
// sidecar through the injected PiLauncher, and maps the session's records onto
// run events, with no process involved.
func TestPiLauncherInjectionDrivesRun(t *testing.T) {
	st := store.NewMemory()
	newSeamOperator(t, st)

	sess := &fakePiSession{events: make(chan piwire.Event, 8)}
	sess.events <- piEvent(piwire.EventMessageUpdate, map[string]any{
		"usage": map[string]any{"input": 11, "output": 7, "cost": map[string]any{"total": 0.0005}},
		"assistantMessageEvent": map[string]any{
			"type":    "text_delta",
			"delta":   "from the sidecar",
			"content": "from the sidecar",
		},
	})
	sess.events <- piEvent(piwire.EventMessageEnd, map[string]any{
		"message": map[string]any{
			"content": []any{map[string]any{"type": "text", "text": "final answer"}},
		},
	})
	sess.events <- piEvent(piwire.EventAgentSettled, map[string]any{})
	close(sess.events)

	la := &fakePiLauncher{session: sess}
	srv := newInjectedServer(t, st, la)

	run, err := srv.Invoke(context.Background(), "pi-seam", "hello", "test")
	if err != nil {
		t.Fatal(err)
	}
	r := waitRun(t, st, run.ID)
	if r.Status != perchline.StatusOK {
		t.Fatalf("status = %q, want %q (err=%s)", r.Status, perchline.StatusOK, r.Error)
	}

	// The records came from the injected session, mapped onto the run's outcome.
	if r.Output != "final answer" {
		t.Fatalf("output = %q, want %q", r.Output, "final answer")
	}
	if r.TokensIn != 11 || r.TokensOut != 7 {
		t.Fatalf("tokens = (%d,%d), want (11,7)", r.TokensIn, r.TokensOut)
	}
	if r.CostUSD != 0.0005 {
		t.Fatalf("cost_usd = %v, want 0.0005", r.CostUSD)
	}

	// The prompt reached the session, and the launch config the executor built
	// survives the seam unchanged.
	configs := la.launchConfigs()
	if la.starts != 1 || len(configs) != 1 {
		t.Fatalf("launcher starts = %d, want 1", la.starts)
	}
	if got := configs[0]; got.Binary != "pi" || got.Model != "anthropic/claude-sonnet-4-6" {
		t.Fatalf("launch config = %+v, want the pi binary and the operator's model", got)
	}
	if got := sess.promptMessage(0); got != "hello" {
		t.Fatalf("prompt message = %q, want %q", got, "hello")
	}

	// Teardown is complete and runs exactly once per call site.
	waitForPolls(t, func() bool { return sess.closeCall == 1 }, "the session to close")
	waitForPolls(t, func() bool { return sess.waitCall > 0 }, "the session to be reaped")
	waitForPolls(t, func() bool { return sess.killCall > 0 }, "the session to be killed")

	events, err := st.ListEvents(context.Background(), run.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	var haveText, haveComplete bool
	for _, e := range events {
		switch e.Type {
		case "text":
			haveText = true
		case "complete":
			haveComplete = true
		}
	}
	if !haveText || !haveComplete {
		t.Fatalf("recorded events are missing text/complete: %+v", events)
	}
}

// TestPiLauncherFailureSettlesError checks that a launcher that cannot start the
// sidecar settles the run as an error, and never touches a session.
func TestPiLauncherFailureSettlesError(t *testing.T) {
	st := store.NewMemory()
	newSeamOperator(t, st)

	la := &fakePiLauncher{failWith: errors.New("binary not found")}
	srv := newInjectedServer(t, st, la)

	run, err := srv.Invoke(context.Background(), "pi-seam", "hello", "test")
	if err != nil {
		t.Fatal(err)
	}
	r := waitRun(t, st, run.ID)
	if r.Status != perchline.StatusError {
		t.Fatalf("status = %q, want %q", r.Status, perchline.StatusError)
	}
	if want := "spawn pi: binary not found"; r.Error != want {
		t.Fatalf("error = %q, want %q", r.Error, want)
	}
	if la.starts != 1 {
		t.Fatalf("launcher starts = %d, want 1", la.starts)
	}
}
