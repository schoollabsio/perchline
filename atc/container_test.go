package atc_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/schoollabsio/atc/atc"
	"github.com/schoollabsio/atc/store"
)

// fakeLauncher is a ContainerLauncher that emits a canned JSONL stream built
// from the run spec. It lets the container dispatch path be exercised without
// Docker. The finish record uses spec.Run.ID so UpdateRun lands on the real
// run.
type fakeLauncher struct {
	emit func(spec atc.RunSpec) string
}

func (f *fakeLauncher) Launch(_ context.Context, spec atc.RunSpec, _ atc.ContainerConfig) (io.Reader, func() error, error) {
	return strings.NewReader(f.emit(spec)), func() error { return nil }, nil
}

func newContainerAPIServer(t *testing.T, st atc.Store, la atc.ContainerLauncher) *httptest.Server {
	t.Helper()
	srv, err := atc.New(atc.Options{
		DataDir:   t.TempDir(),
		MaxConc:   2,
		Store:     st,
		Execution: "container",
		Image:     "test-image",
		Launcher:  la,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return httptest.NewServer(srv.Handler())
}

func containerAgent() map[string]any {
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
	launcher := &fakeLauncher{emit: func(spec atc.RunSpec) string {
		return fmt.Sprintf(
			`{"kind":"event","event":{"run_id":%q,"type":"text","data":"x"}}
{"kind":"event","event":{"run_id":%q,"type":"complete","data":"y"}}
{"kind":"finish","run":{"id":%q,"agent_id":%q,"trigger":"http","input":"hello","status":"ok","output":"done","tokens_in":10,"tokens_out":20}}`,
			spec.Run.ID, spec.Run.ID, spec.Run.ID, spec.Run.AgentID)
	}}
	ts := newContainerAPIServer(t, store.NewMemory(), launcher)

	if status, _ := doJSON(t, ts, http.MethodPost, "/v1/agents", containerAgent()); status != http.StatusCreated {
		t.Fatalf("create agent status = %d, want 201", status)
	}

	status, body := doJSON(t, ts, http.MethodPost, "/v1/agents/smoke/invoke", map[string]any{"input": "hello"})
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
	var run atc.Run
	for {
		status, body = doJSON(t, ts, http.MethodGet, "/v1/runs/"+inv.RunID, nil)
		if err := json.Unmarshal(body, &run); err != nil {
			t.Fatal(err)
		}
		switch run.Status {
		case atc.StatusOK, atc.StatusError, atc.StatusTimeout, atc.StatusMaxRounds:
			goto done
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s did not reach a terminal status", inv.RunID)
		}
		time.Sleep(10 * time.Millisecond)
	}
done:
	if run.Status != atc.StatusOK {
		t.Fatalf("status = %q, want ok", run.Status)
	}

	status, body = doJSON(t, ts, http.MethodGet, "/v1/runs/"+inv.RunID+"/events", nil)
	if status != http.StatusOK {
		t.Fatalf("events status = %d, want 200", status)
	}
	var events []*atc.RunEvent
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
	launcher := &fakeLauncher{emit: func(spec atc.RunSpec) string {
		return fmt.Sprintf(`{"kind":"event","event":{"run_id":%q,"type":"text","data":"x"}}`, spec.Run.ID)
	}}
	ts := newContainerAPIServer(t, store.NewMemory(), launcher)

	if status, _ := doJSON(t, ts, http.MethodPost, "/v1/agents", containerAgent()); status != http.StatusCreated {
		t.Fatalf("create agent status = %d, want 201", status)
	}
	_, body := doJSON(t, ts, http.MethodPost, "/v1/agents/smoke/invoke", map[string]any{"input": "hello"})
	var inv struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(body, &inv); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	var run atc.Run
	for {
		_, body = doJSON(t, ts, http.MethodGet, "/v1/runs/"+inv.RunID, nil)
		if err := json.Unmarshal(body, &run); err != nil {
			t.Fatal(err)
		}
		switch run.Status {
		case atc.StatusOK, atc.StatusError, atc.StatusTimeout, atc.StatusMaxRounds:
			goto done
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s did not reach a terminal status", inv.RunID)
		}
		time.Sleep(10 * time.Millisecond)
	}
done:
	if run.Status != atc.StatusError {
		t.Fatalf("status = %q, want error", run.Status)
	}
}
