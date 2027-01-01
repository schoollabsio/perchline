package perchline_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// newAPIServer builds a server with an in-memory store and an httptest
// server wrapping its HTTP API. Workers are started so POST /runs is
// executable.
func newAPIServer(t *testing.T, st perchline.Store, piBinary string) *httptest.Server {
	t.Helper()
	srv, err := perchline.New(perchline.Options{DataDir: t.TempDir(), MaxConc: 2, PiBinary: piBinary, Store: st})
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
	return doJSONWithHeaders(t, ts, method, path, nil, body)
}

// doJSONWithHeaders performs a request with the given headers and returns the
// status code and raw body.
func doJSONWithHeaders(t *testing.T, ts *httptest.Server, method, path string, hdrs map[string]string, body any) (int, []byte) {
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
	for k, v := range hdrs {
		req.Header.Set(k, v)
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
	status, body := doJSON(t, ts, http.MethodGet, "/v2/health", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", status, body)
	}
	if !strings.Contains(string(body), `"status":"ok"`) ||
		!strings.Contains(string(body), `"api_version":"v2"`) ||
		!strings.Contains(string(body), `"operators":0`) {
		t.Fatalf("body = %s", body)
	}
	if strings.Contains(string(body), `"agents":`) || strings.Contains(string(body), `"agent_id":`) {
		t.Fatalf("health emitted a legacy agent field: %s", body)
	}
}

func TestAPIV1RoutesAreNotAliased(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	for _, path := range []string{"/v1/health", "/v1/agents"} {
		status, _ := doJSON(t, ts, http.MethodGet, path, nil)
		if status != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404", path, status)
		}
	}
}

func TestAPIOperatorCRUD(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	operator := map[string]any{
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
	status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", operator)
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201 (%s)", status, body)
	}
	var created perchline.Operator
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.ID != "digest" || created.Source != perchline.SourceAPI {
		t.Fatalf("created operator = %+v", created)
	}

	// Get.
	status, body = doJSON(t, ts, http.MethodGet, "/v2/operators/digest", nil)
	if status != http.StatusOK {
		t.Fatalf("get status = %d, want 200 (%s)", status, body)
	}

	// List.
	status, body = doJSON(t, ts, http.MethodGet, "/v2/operators", nil)
	if status != http.StatusOK {
		t.Fatalf("list status = %d, want 200 (%s)", status, body)
	}
	var list []*perchline.Operator
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("list len = %d, want 1", len(list))
	}

	// Update (same id -> 200).
	operator["name"] = "Digest v2"
	status, body = doJSON(t, ts, http.MethodPost, "/v2/operators", operator)
	if status != http.StatusOK {
		t.Fatalf("update status = %d, want 200 (%s)", status, body)
	}

	// Disable via PUT, then re-enable.
	status, _ = doJSON(t, ts, http.MethodPut, "/v2/operators/digest", map[string]any{"enabled": false})
	if status != http.StatusOK {
		t.Fatalf("disable status = %d, want 200", status)
	}
	status, body = doJSON(t, ts, http.MethodGet, "/v2/operators/digest", nil)
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.Enabled {
		t.Fatalf("operator still enabled after disable")
	}
	if created.Name != "Digest v2" || created.Prompt != "Summarize" || created.Model != "anthropic/claude-sonnet-4-6" {
		t.Fatalf("fields not preserved across a partial PUT: name=%q prompt=%q model=%q", created.Name, created.Prompt, created.Model)
	}
	if created.Source != perchline.SourceAPI {
		t.Fatalf("source = %s, want api after a PUT", created.Source)
	}
	status, _ = doJSON(t, ts, http.MethodPut, "/v2/operators/digest", map[string]any{"enabled": true})
	if status != http.StatusOK {
		t.Fatalf("enable status = %d, want 200", status)
	}
}

func TestAPIOperatorNotFound(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	status, body := doJSON(t, ts, http.MethodGet, "/v2/operators/missing", nil)
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", status)
	}
	if !strings.Contains(string(body), `"type":"operator_not_found"`) ||
		!strings.Contains(string(body), `"operator_id":"missing"`) {
		t.Fatalf("error body = %s", body)
	}
	if strings.Contains(string(body), `"agent_id":`) || strings.Contains(string(body), `"agent_not_found"`) {
		t.Fatalf("error body emitted a legacy agent field: %s", body)
	}
}

// TestAPIOperatorSecretRedacted ensures the webhook secret never appears in operator
// responses (create/get/list) — it is server-only state and must not leave the
// server with a UI reading the operator list.
func TestAPIOperatorSecretRedacted(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	const secret = "super-secret-key"
	operator := map[string]any{
		"id":             "digest",
		"name":           "Digest",
		"prompt":         "Summarize",
		"model":          "anthropic/claude-sonnet-4-6",
		"max_runtime":    "30s",
		"max_rounds":     5,
		"enabled":        true,
		"webhook_secret": secret,
		"permissions":    map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
	status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", operator)
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201 (%s)", status, body)
	}
	if strings.Contains(string(body), secret) {
		t.Fatalf("create response leaked the webhook secret: %s", body)
	}
	status, body = doJSON(t, ts, http.MethodGet, "/v2/operators/digest", nil)
	if status != http.StatusOK {
		t.Fatalf("get status = %d (%s)", status, body)
	}
	if strings.Contains(string(body), secret) {
		t.Fatalf("get response leaked the webhook secret: %s", body)
	}
	status, body = doJSON(t, ts, http.MethodGet, "/v2/operators", nil)
	if status != http.StatusOK {
		t.Fatalf("list status = %d (%s)", status, body)
	}
	if strings.Contains(string(body), secret) {
		t.Fatalf("list response leaked the webhook secret: %s", body)
	}
}

func TestAPIRunsEmpty(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")

	status, body := doJSON(t, ts, http.MethodGet, "/v2/operators/nope/runs", nil)
	if status != http.StatusOK {
		t.Fatalf("list runs status = %d, want 200 (%s)", status, body)
	}
	var runs []*perchline.Run
	if err := json.Unmarshal(body, &runs); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 0 {
		t.Fatalf("runs len = %d, want 0", len(runs))
	}

	status, _ = doJSON(t, ts, http.MethodGet, "/v2/runs/nope", nil)
	if status != http.StatusNotFound {
		t.Fatalf("get run status = %d, want 404", status)
	}
	status, _ = doJSON(t, ts, http.MethodGet, "/v2/runs/nope/events", nil)
	if status != http.StatusNotFound {
		t.Fatalf("get events status = %d, want 404", status)
	}
}

func TestAPIListRuns(t *testing.T) {
	st := store.NewMemory()
	ts := newAPIServer(t, st, "")

	// Create the referenced operators first: runs of a missing operator are invisible.
	ctx := context.Background()
	for _, id := range []string{"operator-a", "operator-b"} {
		if err := st.CreateOperator(ctx, &perchline.Operator{ID: id, Name: id, Prompt: "p", Model: "m", Enabled: true, Source: perchline.SourceAPI}); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Now().UTC()
	old := &perchline.Run{ID: "run-old", OperatorID: "operator-a", Trigger: "http", Status: perchline.StatusOK, StartedAt: &now, DurationMs: 100}
	mid := &perchline.Run{ID: "run-mid", OperatorID: "operator-b", Trigger: "schedule", Status: perchline.StatusError, StartedAt: &now, DurationMs: 200}
	newer := &perchline.Run{ID: "run-new", OperatorID: "operator-a", Trigger: "http", Status: perchline.StatusOK, StartedAt: &now, DurationMs: 300}
	for _, r := range []*perchline.Run{old, mid, newer} {
		if err := st.InsertRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}

	// All runs, newest first (memory store: reverse insertion order).
	status, body := doJSON(t, ts, http.MethodGet, "/v2/runs", nil)
	if status != http.StatusOK {
		t.Fatalf("list status = %d (%s)", status, body)
	}
	if !strings.Contains(string(body), `"operator_id":"operator-a"`) || strings.Contains(string(body), `"agent_id":`) {
		t.Fatalf("run JSON = %s, want operator_id without agent_id", body)
	}
	var runs []*perchline.Run
	if err := json.Unmarshal(body, &runs); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 3 {
		t.Fatalf("runs len = %d, want 3", len(runs))
	}
	if runs[0].ID != "run-new" || runs[2].ID != "run-old" {
		t.Fatalf("order = [%s %s %s], want [new mid old]", runs[0].ID, runs[1].ID, runs[2].ID)
	}

	// limit
	status, body = doJSON(t, ts, http.MethodGet, "/v2/runs?limit=2", nil)
	if status != http.StatusOK {
		t.Fatalf("limit status = %d (%s)", status, body)
	}
	var runs2 []*perchline.Run
	if err := json.Unmarshal(body, &runs2); err != nil {
		t.Fatal(err)
	}
	if len(runs2) != 2 || runs2[0].ID != "run-new" {
		t.Fatalf("limit runs = %+v, want [new mid]", runs2)
	}

	// operator filter
	status, body = doJSON(t, ts, http.MethodGet, "/v2/runs?operator=operator-a", nil)
	if status != http.StatusOK {
		t.Fatalf("operator filter status = %d (%s)", status, body)
	}
	var runs3 []*perchline.Run
	if err := json.Unmarshal(body, &runs3); err != nil {
		t.Fatal(err)
	}
	if len(runs3) != 2 || runs3[0].OperatorID != "operator-a" || runs3[1].OperatorID != "operator-a" {
		t.Fatalf("operator filter runs = %+v", runs3)
	}

	// status filter
	status, body = doJSON(t, ts, http.MethodGet, "/v2/runs?status=error", nil)
	if status != http.StatusOK {
		t.Fatalf("status filter status = %d (%s)", status, body)
	}
	var runs4 []*perchline.Run
	if err := json.Unmarshal(body, &runs4); err != nil {
		t.Fatal(err)
	}
	if len(runs4) != 1 || runs4[0].ID != "run-mid" {
		t.Fatalf("status filter runs = %+v, want [run-mid]", runs4)
	}
}

// TestAPIListRunsBefore verifies the `before` cutoff filter on GET /v2/runs: only
// runs started strictly before the cutoff are returned (used for lazy paging).
func TestAPIListRunsBefore(t *testing.T) {
	st := store.NewMemory()
	ts := newAPIServer(t, st, "")
	ctx := context.Background()

	if err := st.CreateOperator(ctx, &perchline.Operator{ID: "operator-a", Name: "A", Prompt: "p", Model: "m", Enabled: true, Source: perchline.SourceAPI}); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	old := now.Add(-time.Hour)
	mid := now.Add(-time.Hour / 2)
	newer := now.Add(-time.Minute)
	for _, r := range []*perchline.Run{
		{ID: "run-old", OperatorID: "operator-a", Trigger: "http", Status: perchline.StatusOK, StartedAt: &old},
		{ID: "run-mid", OperatorID: "operator-a", Trigger: "http", Status: perchline.StatusOK, StartedAt: &mid},
		{ID: "run-new", OperatorID: "operator-a", Trigger: "http", Status: perchline.StatusOK, StartedAt: &newer},
	} {
		if err := st.InsertRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}

	// Only runs started strictly before the cutoff are returned.
	cutoff := now.Add(-45 * time.Minute)
	status, body := doJSON(t, ts, http.MethodGet, "/v2/runs?before="+url.QueryEscape(cutoff.Format(time.RFC3339)), nil)
	if status != http.StatusOK {
		t.Fatalf("before status = %d (%s)", status, body)
	}
	var runs []*perchline.Run
	if err := json.Unmarshal(body, &runs); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].ID != "run-old" {
		t.Fatalf("before runs = %+v, want [run-old]", runs)
	}

	// A cutoff at the very start excludes everything.
	status, body = doJSON(t, ts, http.MethodGet, "/v2/runs?before="+url.QueryEscape(now.Add(-2*time.Hour).Format(time.RFC3339)), nil)
	if status != http.StatusOK {
		t.Fatalf("before status = %d (%s)", status, body)
	}
	runs = nil
	if err := json.Unmarshal(body, &runs); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 0 {
		t.Fatalf("before runs = %+v, want none", runs)
	}
}

func TestAPIRunBadBody(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")
	// Malformed JSON body on invoke -> 400.
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/v2/operators/x/invoke", strings.NewReader("{not json"))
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

	// Create an operator via the API.
	operator := map[string]any{
		"id":          "email-digest",
		"name":        "Email Digest",
		"prompt":      "Summarize the inbox",
		"model":       "anthropic/claude-sonnet-4-6",
		"max_runtime": "30s",
		"max_rounds":  5,
		"enabled":     true,
		"permissions": map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
	status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", operator)
	if status != http.StatusCreated {
		t.Fatalf("create operator status = %d, want 201 (%s)", status, body)
	}

	var run perchline.Run

	// Invoke via the API: POST /v2/operators/:id/invoke -> 202 {"run_id":...}.
	status, body = doJSON(t, ts, http.MethodPost, "/v2/operators/email-digest/invoke", map[string]any{"input": "hello"})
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
		status, body = doJSON(t, ts, http.MethodGet, "/v2/runs/"+run.ID, nil)
		if status != http.StatusOK {
			t.Fatalf("get run status = %d (%s)", status, body)
		}
		if err := json.Unmarshal(body, &run); err != nil {
			t.Fatal(err)
		}
		switch run.Status {
		case perchline.StatusOK, perchline.StatusError, perchline.StatusTimeout, perchline.StatusMaxRounds:
			goto done
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s timed out in status %q", run.ID, run.Status)
		}
		time.Sleep(10 * time.Millisecond)
	}
done:
	if run.Status != perchline.StatusOK {
		t.Fatalf("status = %q, want %q (err=%s)", run.Status, perchline.StatusOK, run.Error)
	}
	if !strings.Contains(run.Output, "# Email Digest") {
		t.Fatalf("output missing digest header:\n%s", run.Output)
	}

	// Events are exposed over the API.
	status, body = doJSON(t, ts, http.MethodGet, "/v2/runs/"+run.ID+"/events", nil)
	if status != http.StatusOK {
		t.Fatalf("events status = %d, want 200", status)
	}
	var events []*perchline.RunEvent
	if err := json.Unmarshal(body, &events); err != nil {
		t.Fatal(err)
	}
	if len(events) == 0 {
		t.Fatalf("expected events for run %s", run.ID)
	}
}

// TestOperatorViews tracks per-operator live status via GET /v2/operators: the running
// count and last_run reference as a run progresses from none -> running -> ok.
func TestOperatorViews(t *testing.T) {
	if _, err := os.Stat(scenarioPath(t)); err != nil {
		t.Skip("scenario missing: " + err.Error())
	}
	t.Setenv("FAKEPI_SCENARIO", scenarioPath(t))
	ts := newAPIServer(t, store.NewMemory(), fakepiBin)

	operator := map[string]any{
		"id":          "view-test",
		"name":        "View Test",
		"prompt":      "Summarize",
		"model":       "anthropic/claude-sonnet-4-6",
		"max_runtime": "30s",
		"max_rounds":  5,
		"enabled":     true,
		"permissions": map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/operators", operator); status != http.StatusCreated {
		t.Fatalf("create operator status = %d", status)
	}

	// Before any run: running=0, last_run absent.
	var views []map[string]any
	if status, body := doJSON(t, ts, http.MethodGet, "/v2/operators", nil); status != http.StatusOK {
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
	status, body := doJSON(t, ts, http.MethodPost, "/v2/operators/view-test/invoke", map[string]any{"input": "hello"})
	if status != http.StatusAccepted {
		t.Fatalf("invoke status = %d", status)
	}
	if err := json.Unmarshal(body, &inv); err != nil {
		t.Fatal(err)
	}
	var r perchline.Run
	deadline := time.Now().Add(15 * time.Second)
	for {
		_, body = doJSON(t, ts, http.MethodGet, "/v2/runs/"+inv.RunID, nil)
		if err := json.Unmarshal(body, &r); err != nil {
			t.Fatal(err)
		}
		switch r.Status {
		case perchline.StatusOK, perchline.StatusError, perchline.StatusTimeout, perchline.StatusMaxRounds:
			goto done
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s did not complete", inv.RunID)
		}
		time.Sleep(10 * time.Millisecond)
	}
done:
	if r.Status != perchline.StatusOK {
		t.Fatalf("run status = %q, want ok", r.Status)
	}

	// After completion: last_run references the finished run; running back to 0.
	_, body = doJSON(t, ts, http.MethodGet, "/v2/operators", nil)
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
	if lastRun["status"] != perchline.StatusOK {
		t.Fatalf("last_run.status = %v, want ok", lastRun["status"])
	}
	if v, _ := views[0]["running"].(float64); v != 0 {
		t.Fatalf("running = %v, want 0 after completion", views[0]["running"])
	}
}

// TestAPIProviderValidation covers the registry CRUD contract and the
// registry-backed operator validation.
func TestAPIProviderValidation(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")

	// Create the registry entry the builder operator will reference.
	providerIn := map[string]any{
		"name":        "radiance",
		"base_url":    "http://titan/radiance/v1",
		"api":         "openai-completions",
		"auth_header": true,
		"api_key_env": "RADIANCE_API_KEY",
		"models":      []map[string]any{{"id": "inkling-2-mini", "name": "Inkling 2 Mini", "context_window": 131072}},
	}
	status, body := doJSON(t, ts, http.MethodPost, "/v2/providers", providerIn)
	if status != http.StatusCreated {
		t.Fatalf("create provider status = %d (%s)", status, body)
	}

	// Duplicate create -> 409.
	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/providers", providerIn); status != http.StatusConflict {
		t.Fatalf("create duplicate status = %d, want 409", status)
	}

	// A bad entry (no base_url) is rejected.
	bad := map[string]any{}
	for k, v := range providerIn {
		bad[k] = v
	}
	bad["name"] = "broken"
	bad["base_url"] = ""
	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/providers", bad); status != http.StatusBadRequest {
		t.Fatalf("create bad provider status = %d, want 400", status)
	}

	// An empty name is rejected.
	emptyName := map[string]any{}
	for k, v := range providerIn {
		emptyName[k] = v
	}
	emptyName["name"] = ""
	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/providers", emptyName); status != http.StatusBadRequest {
		t.Fatalf("create empty-name status = %d, want 400", status)
	}

	// A built-in name is rejected (built-ins never live in the registry).
	builtin := map[string]any{}
	for k, v := range providerIn {
		builtin[k] = v
	}
	builtin["name"] = "anthropic"
	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/providers", builtin); status != http.StatusBadRequest {
		t.Fatalf("create built-in-name status = %d, want 400", status)
	}

	// Create the builder operator referencing the registry.
	builder := map[string]any{
		"id":          "builder",
		"name":        "Builder",
		"prompt":      "do it",
		"model":       "inkling-2-mini",
		"provider":    "radiance",
		"max_runtime": "30s",
		"max_rounds":  5,
		"enabled":     true,
	}
	status, body = doJSON(t, ts, http.MethodPost, "/v2/operators", builder)
	if status != http.StatusCreated {
		t.Fatalf("create builder status = %d (%s)", status, body)
	}
	if strings.Contains(string(body), "sk-") {
		t.Fatalf("response leaked a secret: %s", body)
	}

	// An operator pointing at an unknown registry entry is rejected.
	unknown := map[string]any{}
	for k, v := range builder {
		unknown[k] = v
	}
	unknown["id"] = "unknown-operator"
	unknown["provider"] = "nonexistent"
	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/operators", unknown); status != http.StatusBadRequest {
		t.Fatalf("create unknown-provider status = %d, want 400", status)
	}

	// Built-in provider, no registry entry -> 201 (built-ins are not validated).
	builtinOperator := map[string]any{}
	for k, v := range builder {
		builtinOperator[k] = v
	}
	builtinOperator["id"] = "builtin-operator"
	builtinOperator["provider"] = "openrouter"
	builtinOperator["model"] = "thinkingmachines/inkling-2-small:low"
	if status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", builtinOperator); status != http.StatusCreated {
		t.Fatalf("create built-in status = %d (%s)", status, body)
	}

	// The list view reports in_use_by.
	if status, body := doJSON(t, ts, http.MethodGet, "/v2/providers", nil); status != http.StatusOK {
		t.Fatalf("list providers status = %d (%s)", status, body)
	} else {
		var list struct {
			Providers []struct {
				Name    string
				InUseBy []string `json:"in_use_by"`
			}
		}
		if err := json.Unmarshal(body, &list); err != nil {
			t.Fatal(err)
		}
		if len(list.Providers) != 1 || list.Providers[0].Name != "radiance" {
			t.Fatalf("providers = %+v", list.Providers)
		}
		if strings.Join(list.Providers[0].InUseBy, ",") != "builder" {
			t.Fatalf("in_use_by = %v, want [builder]", list.Providers[0].InUseBy)
		}
	}

	// Deletion is blocked while an operator references the provider.
	if status, body := doJSON(t, ts, http.MethodDelete, "/v2/providers/radiance", nil); status != http.StatusConflict {
		t.Fatalf("delete in-use provider status = %d, want 409 (%s)", status, body)
	}

	// Update the builder's model away from the catalog -> 400.
	if status, _ := doJSON(t, ts, http.MethodPut, "/v2/operators/builder", map[string]any{"model": "not-in-catalog"}); status != http.StatusBadRequest {
		t.Fatalf("update model-not-in-catalog status = %d, want 400", status)
	}

	// Remove the builder's reference; then the provider can be deleted.
	if status, _ := doJSON(t, ts, http.MethodDelete, "/v2/operators/builtin-operator", nil); status != http.StatusNoContent {
		t.Fatalf("delete built-in operator status = %d", status)
	}
	// builder is the only reference; re-point it to a non-referenced built-in.
	if status, _ := doJSON(t, ts, http.MethodPut, "/v2/operators/builder", map[string]any{"provider": "anthropic", "model": "openai/gpt-5"}); status != http.StatusOK {
		t.Fatalf("re-point builder status = %d", status)
	}
	// Re-point back via hot-patch can't be undone cleanly (operators hold one provider
	// at a time) — use a fresh operator instead and delete it to unblock.
	if status, _ := doJSON(t, ts, http.MethodDelete, "/v2/operators/builder", nil); status != http.StatusNoContent {
		t.Fatalf("delete builder status = %d", status)
	}
	if status, body := doJSON(t, ts, http.MethodDelete, "/v2/providers/radiance", nil); status != http.StatusNoContent {
		t.Fatalf("delete unused provider status = %d (%s)", status, body)
	}
}

// TestAPIProviderInUseErrorEnvelope is the regression test for the
// provider_in_use 409 body: the envelope follows the error contract — a
// stable type, a message listing the referencing operator ids, and no
// operator_id field, because the error is tied to a provider, not an operator.
func TestAPIProviderInUseErrorEnvelope(t *testing.T) {
	ts := newAPIServer(t, store.NewMemory(), "")

	providerIn := map[string]any{
		"name":        "radiance",
		"base_url":    "http://titan/radiance/v1",
		"api":         "openai-completions",
		"auth_header": true,
		"api_key_env": "RADIANCE_API_KEY",
		"models":      []map[string]any{{"id": "inkling-2-mini"}},
	}
	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/providers", providerIn); status != http.StatusCreated {
		t.Fatalf("create provider status = %d, want 201", status)
	}
	operatorIn := map[string]any{
		"id":          "builder",
		"name":        "Builder",
		"prompt":      "do it",
		"model":       "inkling-2-mini",
		"provider":    "radiance",
		"max_runtime": "30s",
		"max_rounds":  5,
		"enabled":     true,
	}
	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/operators", operatorIn); status != http.StatusCreated {
		t.Fatalf("create operator status = %d, want 201", status)
	}

	status, body := doJSON(t, ts, http.MethodDelete, "/v2/providers/radiance", nil)
	if status != http.StatusConflict {
		t.Fatalf("delete in-use provider status = %d, want 409 (%s)", status, body)
	}
	var env struct {
		Error struct {
			Type       string  `json:"type"`
			Message    string  `json:"message"`
			OperatorID *string `json:"operator_id"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("parse error envelope: %v", err)
	}
	if env.Error.Type != "provider_in_use" {
		t.Fatalf("error type = %q, want provider_in_use", env.Error.Type)
	}
	if env.Error.OperatorID != nil {
		t.Fatalf("provider error envelope carries operator_id = %q; the field must be omitted", *env.Error.OperatorID)
	}
	if !strings.Contains(env.Error.Message, "builder") {
		t.Fatalf("error message does not list the referencing operator ids: %q", env.Error.Message)
	}
}

// TestAPIProviderYAMLSync verifies that provider mutations rewrite the
// canonical agents.yaml snapshot (top-level providers section).
func TestAPIProviderYAMLSync(t *testing.T) {
	dir := t.TempDir()
	st := store.NewMemory()
	srv, err := perchline.New(perchline.Options{DataDir: dir, MaxConc: 1, PiBinary: "", Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	snapshot := filepath.Join(dir, "agents.yaml")
	providerIn := map[string]any{
		"name":        "radiance",
		"base_url":    "http://titan/radiance/v1",
		"api":         "openai-completions",
		"auth_header": true,
		"api_key_env": "RADIANCE_API_KEY",
		"models":      []map[string]any{{"id": "inkling-2-mini"}},
	}

	// Create — the registry entry lands in the snapshot.
	if status, body := doJSON(t, ts, http.MethodPost, "/v2/providers", providerIn); status != http.StatusCreated {
		t.Fatalf("create provider status = %d (%s)", status, body)
	}
	data, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatalf("snapshot after create: %v", err)
	}
	if !strings.Contains(string(data), "radiance") {
		t.Fatalf("snapshot after create missing the entry:\n%s", data)
	}

	// Update — the snapshot reflects the new base_url.
	if status, body := doJSON(t, ts, http.MethodPut, "/v2/providers/radiance", map[string]any{"base_url": "http://titan/radiance/v2"}); status != http.StatusOK {
		t.Fatalf("update provider status = %d (%s)", status, body)
	}
	data, err = os.ReadFile(snapshot)
	if err != nil {
		t.Fatalf("snapshot after update: %v", err)
	}
	if !strings.Contains(string(data), "http://titan/radiance/v2") {
		t.Fatalf("snapshot after update missing the new base_url:\n%s", data)
	}

	// Delete — the snapshot drops the entry.
	if status, body := doJSON(t, ts, http.MethodDelete, "/v2/providers/radiance", nil); status != http.StatusNoContent {
		t.Fatalf("delete provider status = %d (%s)", status, body)
	}
	data, err = os.ReadFile(snapshot)
	if err != nil {
		t.Fatalf("snapshot after delete: %v", err)
	}
	if strings.Contains(string(data), "radiance") {
		t.Fatalf("snapshot after delete still contains the entry:\n%s", data)
	}
}

// TestAPIOperatorSoftDelete exercises the soft-delete contract: DELETE marks the
// operator (record and runs survive) but makes the operator and its runs invisible —
// list, get, runs, events, invoke, create, and the scheduler all hide it.
func TestAPIOperatorSoftDelete(t *testing.T) {
	st := store.NewMemory()
	ts := newAPIServer(t, st, "")
	ctx := context.Background()

	operator := map[string]any{
		"id":          "del",
		"name":        "Del",
		"prompt":      "Summarize",
		"model":       "anthropic/claude-sonnet-4-6",
		"max_runtime": "30s",
		"max_rounds":  5,
		"enabled":     true,
		"permissions": map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
	if status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", operator); status != http.StatusCreated {
		t.Fatalf("create status = %d (%s)", status, body)
	}

	// Seed a run for the operator via the store.
	now := time.Now().UTC()
	if err := st.InsertRun(ctx, &perchline.Run{ID: "run-del", OperatorID: "del", Trigger: "http", Status: perchline.StatusOK, StartedAt: &now}); err != nil {
		t.Fatal(err)
	}

	// DELETE is a soft delete: 204, the record survives, the operator goes invisible.
	if status, body := doJSON(t, ts, http.MethodDelete, "/v2/operators/del", nil); status != http.StatusNoContent {
		t.Fatalf("delete status = %d (%s)", status, body)
	}

	// The operator is hidden from the listing.
	if status, body := doJSON(t, ts, http.MethodGet, "/v2/operators", nil); status != http.StatusOK {
		t.Fatalf("list status = %d (%s)", status, body)
	} else {
		var views []map[string]any
		if err := json.Unmarshal(body, &views); err != nil {
			t.Fatal(err)
		}
		if len(views) != 0 {
			t.Fatalf("list operators = %+v, want none", views)
		}
	}

	// Direct GETs are 404.
	for _, path := range []string{"/v2/operators/del", "/v2/operators/del/runs"} {
		if status, _ := doJSON(t, ts, http.MethodGet, path, nil); status != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404", path, status)
		}
	}

	// Runs of the deleted operator are excluded from /v2/runs...
	if status, body := doJSON(t, ts, http.MethodGet, "/v2/runs", nil); status != http.StatusOK {
		t.Fatalf("runs status = %d (%s)", status, body)
	} else {
		var runs []*perchline.Run
		if err := json.Unmarshal(body, &runs); err != nil {
			t.Fatal(err)
		}
		if len(runs) != 0 {
			t.Fatalf("runs = %+v, want none", runs)
		}
	}
	// ...and the run itself is invisible (404, not 200).
	for _, path := range []string{"/v2/runs/run-del", "/v2/runs/run-del/events"} {
		if status, _ := doJSON(t, ts, http.MethodGet, path, nil); status != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404", path, status)
		}
	}

	// Invoke is 404 (no enqueue).
	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/operators/del/invoke", map[string]any{"input": "hi"}); status != http.StatusNotFound {
		t.Fatalf("invoke status = %d, want 404", status)
	}

	// Create with the same id does not resurrect the operator: 404.
	if status, _ := doJSON(t, ts, http.MethodPost, "/v2/operators", operator); status != http.StatusNotFound {
		t.Fatalf("create same id status = %d, want 404", status)
	}

	// A second delete is 404.
	if status, _ := doJSON(t, ts, http.MethodDelete, "/v2/operators/del", nil); status != http.StatusNotFound {
		t.Fatalf("second delete status = %d, want 404", status)
	}

	// The record still exists in the store, marked deleted.
	rec, err := st.GetOperator(ctx, "del")
	if err != nil {
		t.Fatal(err)
	}
	if !rec.Deleted() {
		t.Fatalf("operator should still be marked deleted after all the above")
	}
}

// TestInitFromConfigIsInitOnly verifies the YAML file is the init source,
// never re-applied after boot: seeding happens once on an empty store and is
// skipped once the store holds operators.
func TestInitFromConfigIsInitOnly(t *testing.T) {
	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "perchline.yaml")
	yaml := `agents:
  - id: hidden-operator
    name: Hidden
    prompt: p
    model: anthropic/claude-sonnet-4-6
    max_runtime: 30s
`
	if err := os.WriteFile(yamlPath, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}

	st := store.NewMemory()
	srv, err := perchline.New(perchline.Options{DataDir: filepath.Join(dir, "data"), MaxConc: 1, PiBinary: "", Store: st, ConfigPath: yamlPath})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })

	// Empty store: the file is applied.
	res, err := srv.InitFromConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Seeded != 1 {
		t.Fatalf("seeded = %d, want 1", res.Seeded)
	}

	// Store now holds operators: a second boot skips the file entirely.
	res, err = srv.InitFromConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Skipped {
		t.Fatalf("expected the file to be skipped on a non-empty store")
	}

	// Reload writes the snapshot from the store — never the other way around —
	// and must not resurrect a soft-deleted operator.
	if err := st.DeleteOperator(ctx, "hidden-operator"); err != nil {
		t.Fatal(err)
	}
	lr, err := srv.Reload(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if lr.Loaded != 0 {
		t.Fatalf("loaded = %d, want 0 (soft-deleted operator excluded)", lr.Loaded)
	}
	list, err := st.ListOperators(ctx, perchline.ListOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("list = %+v, want none", list)
	}
	// The operator stays deleted in the store (the snapshot never resurrects it).
	rec, err := st.GetOperator(ctx, "hidden-operator")
	if err != nil {
		t.Fatal(err)
	}
	if !rec.Deleted() {
		t.Fatalf("operator should remain marked deleted after reload")
	}
}

// TestFireForTestSoftDeletedOperatorSkipsRun verifies the scheduler records no run
// for a soft-deleted operator (missed-run policy: no backfill).
func TestFireForTestSoftDeletedOperatorSkipsRun(t *testing.T) {
	st := store.NewMemory()
	srv, err := perchline.New(perchline.Options{DataDir: t.TempDir(), MaxConc: 1, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	t.Cleanup(func() { _ = srv.Stop() })

	if err := st.CreateOperator(ctx, &perchline.Operator{ID: "gone", Name: "Gone", Prompt: "p", Model: "m", Enabled: true, Source: perchline.SourceAPI}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteOperator(ctx, "gone"); err != nil {
		t.Fatal(err)
	}

	srv.FireForTest("gone", "")

	// The record is hidden from the runs listing (no run is ever enqueued for a
	// soft-deleted operator).
	runs, err := st.ListRuns(ctx, perchline.RunQuery{OperatorID: "gone"})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 0 {
		t.Fatalf("runs = %+v, want none", runs)
	}
}

// TestAPIStopRun covers the stop endpoint: 404 for an unknown run, 409 for a
// terminal run, and a 200 that marks a pending run cancelled.
func TestAPIStopRun(t *testing.T) {
	st := store.NewMemory()
	ts := newAPIServer(t, st, "")
	ctx := context.Background()
	now := time.Now().UTC()

	// Seed an operator so the runs aren't treated as hidden (unknown operator).
	if err := st.CreateOperator(ctx, &perchline.Operator{ID: "a", Name: "A", Prompt: "p", Model: "m", Enabled: true, Source: perchline.SourceAPI}); err != nil {
		t.Fatal(err)
	}

	// Unknown run -> 404.
	if status, body := doJSON(t, ts, http.MethodPost, "/v2/runs/nope/stop", nil); status != http.StatusNotFound {
		t.Fatalf("unknown run status = %d, want 404", status)
	} else {
		var env struct {
			Error struct {
				Type string `json:"type"`
			} `json:"error"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			t.Fatal(err)
		}
		if env.Error.Type != "run_not_found" {
			t.Fatalf("error.type = %q, want run_not_found", env.Error.Type)
		}
	}

	// Terminal run -> 409.
	if err := st.InsertRun(ctx, &perchline.Run{ID: "run-done", OperatorID: "a", Trigger: "http", Status: perchline.StatusOK, StartedAt: &now, DurationMs: 5}); err != nil {
		t.Fatal(err)
	}
	if status, body := doJSON(t, ts, http.MethodPost, "/v2/runs/run-done/stop", nil); status != http.StatusConflict {
		t.Fatalf("terminal run status = %d, want 409 (%s)", status, body)
	} else {
		var env struct {
			Error struct {
				Type string `json:"type"`
			} `json:"error"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			t.Fatal(err)
		}
		if env.Error.Type != "run_terminal" {
			t.Fatalf("error.type = %q, want run_terminal", env.Error.Type)
		}
	}

	// Pending run (queued, not yet picked up) -> 200, marked cancelled.
	if err := st.InsertRun(ctx, &perchline.Run{ID: "run-pending", OperatorID: "a", Trigger: "http", Status: perchline.StatusPending, StartedAt: &now}); err != nil {
		t.Fatal(err)
	}
	status, body := doJSON(t, ts, http.MethodPost, "/v2/runs/run-pending/stop", nil)
	if status != http.StatusOK {
		t.Fatalf("pending run status = %d, want 200 (%s)", status, body)
	}
	var updated perchline.Run
	if err := json.Unmarshal(body, &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Status != perchline.StatusCancelled {
		t.Fatalf("status = %q, want %q", updated.Status, perchline.StatusCancelled)
	}
	// The store agrees.
	rec, err := st.GetRun(ctx, "run-pending")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != perchline.StatusCancelled {
		t.Fatalf("store status = %q, want %q", rec.Status, perchline.StatusCancelled)
	}
}

// TestIsTerminalStatus pins the single enumeration of the terminal run-status
// set that every component polls against: ok, error, timeout, max_rounds and
// cancelled are final; pending, running and anything unrecognized are live.
// cancelled matters most here — the CLI's run command and the HTTP API used to
// disagree on it.
func TestIsTerminalStatus(t *testing.T) {
	terminal := []string{
		perchline.StatusOK,
		perchline.StatusError,
		perchline.StatusTimeout,
		perchline.StatusMaxRounds,
		perchline.StatusCancelled,
	}
	for _, s := range terminal {
		if !perchline.IsTerminalStatus(s) {
			t.Errorf("IsTerminalStatus(%q) = false, want true", s)
		}
	}

	live := []string{perchline.StatusPending, perchline.StatusRunning, "", "nonsense"}
	for _, s := range live {
		if perchline.IsTerminalStatus(s) {
			t.Errorf("IsTerminalStatus(%q) = true, want false", s)
		}
	}
}

func TestAPIDelegateRun(t *testing.T) {
	if _, err := os.Stat(scenarioPath(t)); err != nil {
		t.Skip("scenario missing: " + err.Error())
	}
	t.Setenv("FAKEPI_SCENARIO", scenarioPath(t))
	ts := newAPIServer(t, store.NewMemory(), fakepiBin)

	base := map[string]any{
		"name":        "Target",
		"prompt":      "Summarize",
		"model":       "anthropic/claude-sonnet-4-6",
		"max_runtime": "30s",
		"max_rounds":  5,
		"enabled":     true,
		"permissions": map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
	base["id"] = "delegate-target"
	if status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", base); status != http.StatusCreated {
		t.Fatalf("create target status = %d (%s)", status, body)
	}

	caller := map[string]any{
		"id":               "delegator",
		"name":             "Delegator",
		"prompt":           "Call the target",
		"model":            "anthropic/claude-sonnet-4-6",
		"max_runtime":      "30s",
		"max_rounds":       5,
		"enabled":          true,
		"delegate_targets": []string{"delegate-target"},
		"permissions":      map[string]any{"net": []string{}, "read": []string{}, "write": []string{}, "env": []string{}},
	}
	if status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", caller); status != http.StatusCreated {
		t.Fatalf("create caller status = %d (%s)", status, body)
	}

	// The delegate route identifies the caller by header; the server enforces the
	// whitelist against the stored delegate_targets, so the request must carry it.
	status, body := doJSONWithHeaders(t, ts, http.MethodPost, "/v2/operators/delegate-target/delegate",
		map[string]string{"X-Perchline-Operator": "delegator"}, map[string]any{"input": "hand me this work"})
	if status != http.StatusAccepted {
		t.Fatalf("delegate status = %d, want 202 (%s)", status, body)
	}
	var inv struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(body, &inv); err != nil {
		t.Fatal(err)
	}
	if inv.RunID == "" {
		t.Fatalf("delegate body = %s", body)
	}

	var run perchline.Run
	deadline := time.Now().Add(15 * time.Second)
	for {
		status, body = doJSON(t, ts, http.MethodGet, "/v2/runs/"+inv.RunID, nil)
		if status != http.StatusOK {
			t.Fatalf("get run status = %d (%s)", status, body)
		}
		if err := json.Unmarshal(body, &run); err != nil {
			t.Fatal(err)
		}
		switch run.Status {
		case perchline.StatusOK, perchline.StatusError, perchline.StatusTimeout, perchline.StatusMaxRounds, perchline.StatusCancelled:
			goto done
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s timed out in status %q", inv.RunID, run.Status)
		}
		time.Sleep(10 * time.Millisecond)
	}
done:
	if run.Trigger != "delegate" {
		t.Fatalf("trigger = %q, want delegate", run.Trigger)
	}
	if run.Status != perchline.StatusOK {
		t.Fatalf("status = %q, want ok (err=%s)", run.Status, run.Error)
	}
}

func TestAPIDelegateWhitelistEnforcement(t *testing.T) {
	st := store.NewMemory()
	ts := newAPIServer(t, st, "")
	ctx := context.Background()

	caller := &perchline.Operator{ID: "caller", Name: "C", Prompt: "p", Model: "anthropic/claude-sonnet-4-6", Enabled: true, Source: perchline.SourceAPI}
	caller.DelegateTargets = []string{"allowed-target"}
	if err := st.CreateOperator(ctx, caller); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"allowed-target", "forbidden-target"} {
		if err := st.CreateOperator(ctx, &perchline.Operator{ID: id, Name: id, Prompt: "p", Model: "anthropic/claude-sonnet-4-6", Enabled: true, Source: perchline.SourceAPI}); err != nil {
			t.Fatal(err)
		}
	}

	// Target not in the caller's delegate_targets -> 403, no run enqueued.
	status, body := doJSONWithHeaders(t, ts, http.MethodPost, "/v2/operators/forbidden-target/delegate",
		map[string]string{"X-Perchline-Operator": "caller"}, map[string]any{"input": "do this"})
	if status != http.StatusForbidden {
		t.Fatalf("non-whitelisted target status = %d, want 403 (%s)", status, body)
	}
	if !strings.Contains(string(body), "delegate_targets") {
		t.Fatalf("error body = %s, want a delegate_targets mention", body)
	}

	// Missing caller identity header -> 403.
	status, body = doJSON(t, ts, http.MethodPost, "/v2/operators/allowed-target/delegate", map[string]any{"input": "do this"})
	if status != http.StatusForbidden {
		t.Fatalf("missing caller header status = %d, want 403 (%s)", status, body)
	}

	// Unknown caller id -> 403.
	status, body = doJSONWithHeaders(t, ts, http.MethodPost, "/v2/operators/allowed-target/delegate",
		map[string]string{"X-Perchline-Operator": "ghost"}, map[string]any{"input": "do this"})
	if status != http.StatusForbidden {
		t.Fatalf("unknown caller status = %d, want 403 (%s)", status, body)
	}

	// Self-delegation -> 403 even though the id exists.
	status, body = doJSONWithHeaders(t, ts, http.MethodPost, "/v2/operators/caller/delegate",
		map[string]string{"X-Perchline-Operator": "caller"}, map[string]any{"input": "do this"})
	if status != http.StatusForbidden {
		t.Fatalf("self-delegation status = %d, want 403 (%s)", status, body)
	}

	// Caller with no delegate_targets at all cannot delegate anywhere -> 403.
	if err := st.CreateOperator(ctx, &perchline.Operator{ID: "plain", Name: "P", Prompt: "p", Model: "anthropic/claude-sonnet-4-6", Enabled: true, Source: perchline.SourceAPI}); err != nil {
		t.Fatal(err)
	}
	status, body = doJSONWithHeaders(t, ts, http.MethodPost, "/v2/operators/allowed-target/delegate",
		map[string]string{"X-Perchline-Operator": "plain"}, map[string]any{"input": "do this"})
	if status != http.StatusForbidden {
		t.Fatalf("no-whitelist caller status = %d, want 403 (%s)", status, body)
	}

	// Whitelisted caller + whitelisted target -> accepted (202 with a run id).
	status, body = doJSONWithHeaders(t, ts, http.MethodPost, "/v2/operators/allowed-target/delegate",
		map[string]string{"X-Perchline-Operator": "caller"}, map[string]any{"input": "do this"})
	if status != http.StatusAccepted {
		t.Fatalf("whitelisted delegate status = %d, want 202 (%s)", status, body)
	}
	var inv struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(body, &inv); err != nil {
		t.Fatal(err)
	}
	if inv.RunID == "" {
		t.Fatalf("delegate body = %s, want a run id", body)
	}

	// Soft-deleted caller -> 403, even when the target is whitelisted.
	if err := st.DeleteOperator(ctx, "caller"); err != nil {
		t.Fatal(err)
	}
	status, _ = doJSONWithHeaders(t, ts, http.MethodPost, "/v2/operators/allowed-target/delegate",
		map[string]string{"X-Perchline-Operator": "caller"}, map[string]any{"input": "do this"})
	if status != http.StatusForbidden {
		t.Fatalf("deleted caller status = %d, want 403", status)
	}
}

func TestAPIDelegateTargetValidation(t *testing.T) {
	st := store.NewMemory()
	ts := newAPIServer(t, st, "")
	ctx := context.Background()

	// Seed a target operator for the valid-create case.
	if err := st.CreateOperator(ctx, &perchline.Operator{ID: "real-target", Name: "RT", Prompt: "p", Model: "anthropic/claude-sonnet-4-6", Enabled: true, Source: perchline.SourceAPI}); err != nil {
		t.Fatal(err)
	}

	// Self-target on create -> 400.
	if status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", map[string]any{
		"id": "me", "name": "Me", "prompt": "p", "model": "anthropic/claude-sonnet-4-6", "max_runtime": "30s", "enabled": true,
		"delegate_targets": []string{"me"},
	}); status != http.StatusBadRequest {
		t.Fatalf("self-target create status = %d, want 400 (%s)", status, body)
	}

	// Unknown target on create -> 400.
	if status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", map[string]any{
		"id": "x", "name": "X", "prompt": "p", "model": "anthropic/claude-sonnet-4-6", "max_runtime": "30s", "enabled": true,
		"delegate_targets": []string{"nope"},
	}); status != http.StatusBadRequest {
		t.Fatalf("unknown-target create status = %d, want 400 (%s)", status, body)
	}

	// Valid target on create -> 201.
	if status, body := doJSON(t, ts, http.MethodPost, "/v2/operators", map[string]any{
		"id": "ok-caller", "name": "OK", "prompt": "p", "model": "anthropic/claude-sonnet-4-6", "max_runtime": "30s", "enabled": true,
		"delegate_targets": []string{"real-target"},
	}); status != http.StatusCreated {
		t.Fatalf("valid create status = %d, want 201 (%s)", status, body)
	}

	// Self-target on hot-patch PUT -> 400.
	if status, body := doJSON(t, ts, http.MethodPut, "/v2/operators/ok-caller", map[string]any{
		"delegate_targets": []string{"ok-caller"},
	}); status != http.StatusBadRequest {
		t.Fatalf("self-target PUT status = %d, want 400 (%s)", status, body)
	}
}
