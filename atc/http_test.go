package atc_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/schoollabsio/atc/atc"
	"github.com/schoollabsio/atc/store"
)

// newAPIServer builds a server with an in-memory store and an httptest
// server wrapping its HTTP API. Workers are started so POST /runs is
// executable.
func newAPIServer(t *testing.T, st atc.Store, piBinary string) *httptest.Server {
	t.Helper()
	srv, err := atc.New(atc.Options{DataDir: t.TempDir(), MaxConc: 2, PiBinary: piBinary, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return httptest.NewServer(srv.Handler())
}

// doJSON performs a request and returns the status code and raw body.
func doJSON(t *testing.T, ts *httptest.Server, method, path string, body any) (int, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, ts.URL+path, r)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

func TestAPIHealth(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	status, body := doJSON(t, ts, http.MethodGet, "/v1/health", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", status, body)
	}
	if !strings.Contains(string(body), `"status":"ok"`) {
		t.Fatalf("body = %s", body)
	}
}

func TestAPIAgentCRUD(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	agent := map[string]any{
		"id":          "digest",
		"name":        "Digest",
		"prompt":      "Summarize",
		"model":       "anthropic/claude-sonnet-4-6",
		"max_runtime": "30s",
		"max_rounds":  5,
		"enabled":     true,
		"permissions": map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}

	// Create.
	status, body := doJSON(t, ts, http.MethodPost, "/v1/agents", agent)
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201 (%s)", status, body)
	}
	var created atc.Agent
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.ID != "digest" || created.Source != atc.SourceAPI {
		t.Fatalf("created agent = %+v", created)
	}

	// Get.
	status, body = doJSON(t, ts, http.MethodGet, "/v1/agents/digest", nil)
	if status != http.StatusOK {
		t.Fatalf("get status = %d, want 200 (%s)", status, body)
	}

	// List.
	status, body = doJSON(t, ts, http.MethodGet, "/v1/agents", nil)
	if status != http.StatusOK {
		t.Fatalf("list status = %d, want 200 (%s)", status, body)
	}
	var list []*atc.Agent
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("list len = %d, want 1", len(list))
	}

	// Update (same id -> 200).
	agent["name"] = "Digest v2"
	status, body = doJSON(t, ts, http.MethodPost, "/v1/agents", agent)
	if status != http.StatusOK {
		t.Fatalf("update status = %d, want 200 (%s)", status, body)
	}

	// Disable via PUT, then re-enable.
	status, _ = doJSON(t, ts, http.MethodPut, "/v1/agents/digest", map[string]any{"enabled": false})
	if status != http.StatusOK {
		t.Fatalf("disable status = %d, want 200", status)
	}
	status, body = doJSON(t, ts, http.MethodGet, "/v1/agents/digest", nil)
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.Enabled {
		t.Fatalf("agent still enabled after disable")
	}
	status, _ = doJSON(t, ts, http.MethodPut, "/v1/agents/digest", map[string]any{"enabled": true})
	if status != http.StatusOK {
		t.Fatalf("enable status = %d, want 200", status)
	}
}

func TestAPIAgentNotFound(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	status, _ := doJSON(t, ts, http.MethodGet, "/v1/agents/missing", nil)
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", status)
	}
}

func TestAPIRunsEmpty(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")

	status, body := doJSON(t, ts, http.MethodGet, "/v1/agents/nope/runs", nil)
	if status != http.StatusOK {
		t.Fatalf("list runs status = %d, want 200 (%s)", status, body)
	}
	var runs []*atc.Run
	if err := json.Unmarshal(body, &runs); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 0 {
		t.Fatalf("runs len = %d, want 0", len(runs))
	}

	status, _ = doJSON(t, ts, http.MethodGet, "/v1/runs/nope", nil)
	if status != http.StatusNotFound {
		t.Fatalf("get run status = %d, want 404", status)
	}
	status, _ = doJSON(t, ts, http.MethodGet, "/v1/runs/nope/events", nil)
	if status != http.StatusNotFound {
		t.Fatalf("get events status = %d, want 404", status)
	}
}

func TestAPIRunBadBody(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	// Malformed JSON body on invoke -> 400.
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/v1/agents/x/invoke", strings.NewReader("{not json"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestAPIInvokeEndToEnd(t *testing.T) {
	if _, err := os.Stat(scenarioPath(t)); err != nil {
		t.Skip("scenario missing: " + err.Error())
	}
	t.Setenv("FAKEPI_SCENARIO", scenarioPath(t))

	ts := newAPIServer(t, store.NewMemory(), fakepiBin)

	// Create an agent via the API.
	agent := map[string]any{
		"id":          "email-digest",
		"name":        "Email Digest",
		"prompt":      "Summarize the inbox",
		"model":       "anthropic/claude-sonnet-4-6",
		"max_runtime": "30s",
		"max_rounds":  5,
		"enabled":     true,
		"permissions": map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
	status, body := doJSON(t, ts, http.MethodPost, "/v1/agents", agent)
	if status != http.StatusCreated {
		t.Fatalf("create agent status = %d, want 201 (%s)", status, body)
	}

	var run atc.Run

	// Invoke via the API: POST /v1/agents/:id/invoke -> 202 {"run_id":...}.
	status, body = doJSON(t, ts, http.MethodPost, "/v1/agents/email-digest/invoke", map[string]any{"input": "hello"})
	if status != http.StatusAccepted {
		t.Fatalf("invoke status = %d, want 202 (%s)", status, body)
	}
	var inv struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(body, &inv); err != nil {
		t.Fatal(err)
	}
	if inv.RunID == "" {
		t.Fatalf("invoke body = %s", body)
	}
	run.ID = inv.RunID

	// Poll the run to completion.
	deadline := time.Now().Add(15 * time.Second)
	for {
		status, body = doJSON(t, ts, http.MethodGet, "/v1/runs/"+run.ID, nil)
		if status != http.StatusOK {
			t.Fatalf("get run status = %d (%s)", status, body)
		}
		if err := json.Unmarshal(body, &run); err != nil {
			t.Fatal(err)
		}
		switch run.Status {
		case atc.StatusOK, atc.StatusError, atc.StatusTimeout, atc.StatusMaxRounds:
			goto done
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s timed out in status %q", run.ID, run.Status)
		}
		time.Sleep(10 * time.Millisecond)
	}
done:
	if run.Status != atc.StatusOK {
		t.Fatalf("status = %q, want %q (err=%s)", run.Status, atc.StatusOK, run.Error)
	}
	if !strings.Contains(run.Output, "# Email Digest") {
		t.Fatalf("output missing digest header:\n%s", run.Output)
	}

	// Events are exposed over the API.
	status, body = doJSON(t, ts, http.MethodGet, "/v1/runs/"+run.ID+"/events", nil)
	if status != http.StatusOK {
		t.Fatalf("events status = %d, want 200", status)
	}
	var events []*atc.RunEvent
	if err := json.Unmarshal(body, &events); err != nil {
		t.Fatal(err)
	}
	if len(events) == 0 {
		t.Fatalf("expected events for run %s", run.ID)
	}
}

// TestAgentViews tracks per-agent live status via GET /v1/agents: the running
// count and last_run reference as a run progresses from none -> running -> ok.
func TestAgentViews(t *testing.T) {
	if _, err := os.Stat(scenarioPath(t)); err != nil {
		t.Skip("scenario missing: " + err.Error())
	}
	t.Setenv("FAKEPI_SCENARIO", scenarioPath(t))
	ts := newAPIServer(t, store.NewMemory(), fakepiBin)

	agent := map[string]any{
		"id":          "view-test",
		"name":        "View Test",
		"prompt":      "Summarize",
		"model":       "anthropic/claude-sonnet-4-6",
		"max_runtime": "30s",
		"max_rounds":  5,
		"enabled":     true,
		"permissions": map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
	if status, _ := doJSON(t, ts, http.MethodPost, "/v1/agents", agent); status != http.StatusCreated {
		t.Fatalf("create agent status = %d", status)
	}

	// Before any run: running=0, last_run absent.
	var views []map[string]any
	if status, body := doJSON(t, ts, http.MethodGet, "/v1/agents", nil); status != http.StatusOK {
		t.Fatalf("list status = %d", status)
	} else if err := json.Unmarshal(body, &views); err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 {
		t.Fatalf("views len = %d, want 1", len(views))
	}
	if v, _ := views[0]["running"].(float64); v != 0 {
		t.Fatalf("running = %v, want 0", views[0]["running"])
	}
	if views[0]["last_run"] != nil {
		t.Fatalf("last_run = %v, want nil", views[0]["last_run"])
	}

	// Invoke and poll to completion.
	var inv struct {
		RunID string `json:"run_id"`
	}
	status, body := doJSON(t, ts, http.MethodPost, "/v1/agents/view-test/invoke", map[string]any{"input": "hello"})
	if status != http.StatusAccepted {
		t.Fatalf("invoke status = %d", status)
	}
	if err := json.Unmarshal(body, &inv); err != nil {
		t.Fatal(err)
	}
	var r atc.Run
	deadline := time.Now().Add(15 * time.Second)
	for {
		_, body = doJSON(t, ts, http.MethodGet, "/v1/runs/"+inv.RunID, nil)
		if err := json.Unmarshal(body, &r); err != nil {
			t.Fatal(err)
		}
		switch r.Status {
		case atc.StatusOK, atc.StatusError, atc.StatusTimeout, atc.StatusMaxRounds:
			goto done
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s did not complete", inv.RunID)
		}
		time.Sleep(10 * time.Millisecond)
	}
done:
	if r.Status != atc.StatusOK {
		t.Fatalf("run status = %q, want ok", r.Status)
	}

	// After completion: last_run references the finished run; running back to 0.
	_, body = doJSON(t, ts, http.MethodGet, "/v1/agents", nil)
	views = nil
	if err := json.Unmarshal(body, &views); err != nil {
		t.Fatal(err)
	}
	lastRun, ok := views[0]["last_run"].(map[string]any)
	if !ok || lastRun == nil {
		t.Fatalf("last_run = %v, want a run ref", views[0]["last_run"])
	}
	if lastRun["id"] != inv.RunID {
		t.Fatalf("last_run.id = %v, want %s", lastRun["id"], inv.RunID)
	}
	if lastRun["status"] != atc.StatusOK {
		t.Fatalf("last_run.status = %v, want ok", lastRun["status"])
	}
	if v, _ := views[0]["running"].(float64); v != 0 {
		t.Fatalf("running = %v, want 0 after completion", views[0]["running"])
	}
}
