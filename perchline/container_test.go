package perchline_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// fakeLauncher is a ContainerLauncher that emits a canned JSONL stream built
// from the run spec. It lets the container dispatch path be exercised without
// Docker. The finish record uses spec.Run.ID so UpdateRun lands on the real
// run. The fake always reports a fake container ID so the reaper path is
// exercised without Docker.
type fakeLauncher struct {
	emit  func(spec perchline.RunSpec) string
	mu    sync.Mutex
	kills []string
}

func (f *fakeLauncher) Launch(_ context.Context, spec perchline.RunSpec, _ perchline.ContainerConfig) (*perchline.LaunchResult, error) {
	return &perchline.LaunchResult{
		Stdout:      strings.NewReader(f.emit(spec)),
		ContainerID: "fake-" + spec.Run.ID,
		Close:       func() error { return nil },
	}, nil
}

func (f *fakeLauncher) Kill(_ context.Context, containerID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kills = append(f.kills, containerID)
	return nil
}

func (f *fakeLauncher) killed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.kills...)
}

func newContainerAPIServer(t *testing.T, st perchline.Store, la perchline.ContainerLauncher, reaperInterval ...time.Duration) *httptest.Server {
	t.Helper()
	opts := perchline.Options{
		APIToken:  testAPIToken,
		DataDir:   t.TempDir(),
		MaxConc:   2,
		Store:     st,
		Execution: "container",
		Image:     "test-image",
		Launcher:  la,
	}
	if len(reaperInterval) > 0 {
		opts.ReaperInterval = reaperInterval[0]
	}
	srv, err := perchline.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return httptest.NewServer(srv.Handler())
}

func containerOperator() map[string]any {
	return map[string]any{
		"id":          "smoke",
		"name":        "Smoke",
		"prompt":      "Summarize",
		"model":       "anthropic/claude-sonnet-4-6",
		"max_rounds":  5,
		"enabled":     true,
		"permissions": map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
}

func TestContainerDispatchViaAPI(t *testing.T) {
	launcher := &fakeLauncher{emit: func(spec perchline.RunSpec) string {
		return fmt.Sprintf(
			`{"kind":"event","event":{"run_id":%q,"type":"text","data":"x"}}
{"kind":"event","event":{"run_id":%q,"type":"complete","data":"y"}}
{"kind":"finish","run":{"id":%q,"operator_id":%q,"trigger":"http","input":"hello","status":"ok","output":"done","tokens_in":10,"tokens_out":20}}`,
			spec.Run.ID, spec.Run.ID, spec.Run.ID, spec.Run.OperatorID)
	}}
	ts := newContainerAPIServer(t, store.NewMemory(), launcher)

	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/operators", containerOperator()); status != http.StatusCreated {
		t.Fatalf("create operator status = %d, want 201", status)
	}

	status, body := doJSON(t, ts, http.MethodPost, "/v2/operators/smoke/invoke", map[string]any{"input": "hello"})
	if status != http.StatusAccepted {
		t.Fatalf("invoke status = %d, want 202 (%s)", status, body)
	}
	var inv struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(body, &inv); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	var run perchline.Run
	for {
		status, body = doJSON(t, ts, http.MethodGet, "/v2/runs/"+inv.RunID, nil)
		if err := json.Unmarshal(body, &run); err != nil {
			t.Fatal(err)
		}
		switch run.Status {
		case perchline.StatusOK, perchline.StatusError, perchline.StatusTimeout, perchline.StatusMaxRounds:
			goto done
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s did not reach a terminal status", inv.RunID)
		}
		time.Sleep(10 * time.Millisecond)
	}
done:
	if run.Status != perchline.StatusOK {
		t.Fatalf("status = %q, want ok", run.Status)
	}

	status, body = doJSON(t, ts, http.MethodGet, "/v2/runs/"+inv.RunID+"/events", nil)
	if status != http.StatusOK {
		t.Fatalf("events status = %d, want 200", status)
	}
	var events []*perchline.RunEvent
	if err := json.Unmarshal(body, &events); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2", len(events))
	}
	if events[0].Seq != 1 || events[1].Seq != 2 {
		t.Fatalf("event seqs = %d,%d, want 1,2", events[0].Seq, events[1].Seq)
	}
}

// A container stream that ends without a finish record leaves the run marked
// error — not timeout — when the deadline has not fired (covers the
// ensureTerminal error path).
func TestContainerNoFinishMarksError(t *testing.T) {
	launcher := &fakeLauncher{emit: func(spec perchline.RunSpec) string {
		return fmt.Sprintf(`{"kind":"event","event":{"run_id":%q,"type":"text","data":"x"}}`, spec.Run.ID)
	}}
	ts := newContainerAPIServer(t, store.NewMemory(), launcher)

	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/operators", containerOperator()); status != http.StatusCreated {
		t.Fatalf("create operator status = %d, want 201", status)
	}
	_, body := doJSON(t, ts, http.MethodPost, "/v2/operators/smoke/invoke", map[string]any{"input": "hello"})
	var inv struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(body, &inv); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	var run perchline.Run
	for {
		_, body = doJSON(t, ts, http.MethodGet, "/v2/runs/"+inv.RunID, nil)
		if err := json.Unmarshal(body, &run); err != nil {
			t.Fatal(err)
		}
		switch run.Status {
		case perchline.StatusOK, perchline.StatusError, perchline.StatusTimeout, perchline.StatusMaxRounds:
			goto done
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s did not reach a terminal status", inv.RunID)
		}
		time.Sleep(10 * time.Millisecond)
	}
done:
	if run.Status != perchline.StatusError {
		t.Fatalf("status = %q, want error", run.Status)
	}
}

// TestContainerReaperKillsTerminalRun: a container run that reaches a terminal
// status leaves its container ID behind; the reaper should kill that container
// and clear the stored ID.
func TestContainerReaperKillsTerminalRun(t *testing.T) {
	launcher := &fakeLauncher{emit: func(spec perchline.RunSpec) string {
		return fmt.Sprintf(`{"kind":"finish","run":{"id":%q,"operator_id":%q,"trigger":"http","status":"ok","output":"done"}}`, spec.Run.ID, spec.Run.OperatorID)
	}}
	st := store.NewMemory()
	ts := newContainerAPIServer(t, st, launcher, 25*time.Millisecond)

	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/operators", containerOperator()); status != http.StatusCreated {
		t.Fatalf("create operator status = %d, want 201", status)
	}
	_, body := doJSON(t, ts, http.MethodPost, "/v2/operators/smoke/invoke", map[string]any{"input": "hello"})
	var inv struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(body, &inv); err != nil {
		t.Fatal(err)
	}

	// Wait for the run to finish (terminal) and have its container ID recorded.
	var run perchline.Run
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, body = doJSON(t, ts, http.MethodGet, "/v2/runs/"+inv.RunID, nil)
		if err := json.Unmarshal(body, &run); err != nil {
			t.Fatal(err)
		}
		if run.Status == perchline.StatusOK && run.ContainerID != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s never reached ok with a container id: %+v", inv.RunID, run)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// The reaper should kill the container and clear the stored ID.
	deadline = time.Now().Add(5 * time.Second)
	for {
		_, body = doJSON(t, ts, http.MethodGet, "/v2/runs/"+inv.RunID, nil)
		run = perchline.Run{}
		if err := json.Unmarshal(body, &run); err != nil {
			t.Fatal(err)
		}
		if run.ContainerID == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("reaper did not clear container id: %+v", run)
		}
		time.Sleep(10 * time.Millisecond)
	}
	kills := launcher.killed()
	if len(kills) == 0 {
		t.Fatal("reaper did not kill the container")
	}
	if kills[0] != "fake-"+inv.RunID {
		t.Fatalf("killed = %v, want fake-%s", kills, inv.RunID)
	}
}
