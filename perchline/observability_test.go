package perchline_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// readSSETypes reads an SSE body and returns the ordered event names.
func readSSETypes(body io.Reader) []string {
	br := bufio.NewReader(body)
	var types []string
	for {
		line, err := br.ReadString('\n')
		if t := strings.TrimRight(line, "\r\n"); strings.HasPrefix(t, "event: ") {
			types = append(types, strings.TrimPrefix(t, "event: "))
		}
		if err != nil {
			break
		}
	}
	return types
}

func TestStructuredLogging(t *testing.T) {
	dataDir := t.TempDir()
	logDir := filepath.Join(dataDir, "logs")
	st := store.NewMemory()
	srv, err := perchline.New(perchline.Options{APIToken: testAPIToken, DataDir: dataDir, Store: st, LogDir: logDir})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })

	// Start() emits "started N workers"; Stop() closes the log file. Verify the
	// JSONL file exists and contains a well-formed info record.
	entries, err := filepath.Glob(filepath.Join(logDir, "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatalf("no log files written under %s", logDir)
	}
	b, err := os.ReadFile(entries[0])
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		Time  string `json:"time"`
		Level string `json:"level"`
		Msg   string `json:"msg"`
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatalf("log line not valid JSONL: %v\n%s", err, b)
	}
	if rec.Level != "info" {
		t.Errorf("level = %q, want info", rec.Level)
	}
	if !strings.Contains(rec.Msg, "started") {
		t.Errorf("msg = %q, want it to mention starting workers", rec.Msg)
	}
}

func TestStreamRunTerminalCatchesUp(t *testing.T) {
	st := store.NewMemory()
	srv, err := perchline.New(perchline.Options{APIToken: testAPIToken, DataDir: t.TempDir(), Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ctx := context.Background()

	// Seed an operator + a terminal run with events.
	a := &perchline.Operator{ID: "a1", Name: "A1", Prompt: "p", Model: "anthropic/claude-3-5-sonnet", Enabled: true}
	if err := st.CreateOperator(ctx, a); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	r := &perchline.Run{ID: "r1", OperatorID: "a1", Trigger: "manual", Input: "hi", Status: perchline.StatusOK, StartedAt: &now, EndedAt: &now}
	if err := st.InsertRun(ctx, r); err != nil {
		t.Fatal(err)
	}
	events := []*perchline.RunEvent{
		{RunID: "r1", Type: perchline.EventText, Data: `{"text":"hello"}`},
		{RunID: "r1", Type: perchline.EventToolCall, Data: `{"name":"search"}`},
		{RunID: "r1", Type: perchline.EventComplete, Data: `{"output":"done"}`},
	}
	for _, e := range events {
		if err := st.AppendEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/v2/runs/r1/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	withToken(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	got := readSSETypes(strings.NewReader(string(body)))
	want := []string{perchline.EventText, perchline.EventToolCall, perchline.EventComplete}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("event types = %v, want %v\nraw:\n%s", got, want, body)
	}
}

func TestStreamRunTerminal404(t *testing.T) {
	st := store.NewMemory()
	srv, err := perchline.New(perchline.Options{APIToken: testAPIToken, DataDir: t.TempDir(), Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/v2/runs/missing/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	withToken(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestStreamRunLiveReceivesEvent(t *testing.T) {
	st := store.NewMemory()
	srv, err := perchline.New(perchline.Options{APIToken: testAPIToken, DataDir: t.TempDir(), Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ctx := context.Background()

	a := &perchline.Operator{ID: "a1", Name: "A1", Prompt: "p", Model: "anthropic/claude-3-5-sonnet", Enabled: true}
	if err := st.CreateOperator(ctx, a); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	r := &perchline.Run{ID: "r1", OperatorID: "a1", Trigger: "manual", Input: "hi", Status: perchline.StatusPending, StartedAt: &now}
	if err := st.InsertRun(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendEvent(ctx, &perchline.RunEvent{RunID: "r1", Type: perchline.EventText, Data: `{"text":"live"}`}); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	// The run is non-terminal, so the stream stays open. Bound the request with
	// a timeout: when it fires, the handler's ctx.Done() returns, closing the
	// body. The catch-up event must arrive before then.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/v2/runs/r1/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	withToken(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	got := readSSETypes(resp.Body)
	if len(got) == 0 || got[0] != perchline.EventText {
		t.Fatalf("live event types = %v, want [text]", got)
	}
}

// TestSessionJSONLExport verifies the /v2/runs/{id}/session.jsonl endpoint:
// the first line is the run summary, followed by one line per recorded event
// with its data embedded as parsed JSON.
func TestSessionJSONLExport(t *testing.T) {
	st := store.NewMemory()
	srv, err := perchline.New(perchline.Options{APIToken: testAPIToken, DataDir: t.TempDir(), Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ctx := context.Background()

	a := &perchline.Operator{ID: "a1", Name: "A1", Prompt: "p", Model: "anthropic/claude-3-5-sonnet", Enabled: true}
	if err := st.CreateOperator(ctx, a); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	r := &perchline.Run{ID: "r1", OperatorID: "a1", Trigger: "manual", Input: "hi", Status: perchline.StatusOK, StartedAt: &now, EndedAt: &now}
	if err := st.InsertRun(ctx, r); err != nil {
		t.Fatal(err)
	}
	for _, e := range []*perchline.RunEvent{
		{RunID: "r1", Type: perchline.EventText, Data: `{"assistantMessageEvent":{"type":"text_delta","delta":"hello"}}`},
		{RunID: "r1", Type: perchline.EventToolCall, Data: `{"toolCall":{"id":"call_1","name":"run_code","arguments":{"code":"readInbox()"}}}`},
		{RunID: "r1", Type: perchline.EventComplete, Data: `{"output":"done"}`},
	} {
		if err := st.AppendEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/v2/runs/r1/session.jsonl", nil)
	if err != nil {
		t.Fatal(err)
	}
	withToken(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/x-ndjson") {
		t.Fatalf("content-type = %q, want application/x-ndjson", ct)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, "r1.session.jsonl") {
		t.Fatalf("content-disposition = %q, want attachment with r1.session.jsonl", cd)
	}

	body, _ := io.ReadAll(resp.Body)
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	if len(lines) != 4 {
		t.Fatalf("lines = %d, want 4\n%s", len(lines), body)
	}

	var runRec struct {
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &runRec); err != nil {
		t.Fatal(err)
	}
	if runRec.Type != "run" {
		t.Fatalf("first record type = %q, want run", runRec.Type)
	}
	var runData struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(runRec.Data, &runData); err != nil {
		t.Fatal(err)
	}
	if runData.ID != "r1" || runData.Status != perchline.StatusOK {
		t.Fatalf("run record data = %+v, want id r1 status ok", runData)
	}

	for i, wantType := range []string{perchline.EventText, perchline.EventToolCall, perchline.EventComplete} {
		var rec struct {
			Seq  int             `json:"seq"`
			Type string          `json:"type"`
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal([]byte(lines[i+1]), &rec); err != nil {
			t.Fatal(err)
		}
		if rec.Type != wantType {
			t.Fatalf("line %d type = %q, want %q", i+1, rec.Type, wantType)
		}
		if rec.Seq != i+1 {
			t.Fatalf("line %d seq = %d, want %d", i+1, rec.Seq, i+1)
		}
		if !json.Valid(rec.Data) {
			t.Fatalf("line %d data not valid JSON: %s", i+1, rec.Data)
		}
	}
}

// TestSessionJSONLExport404 verifies the endpoint 404s for unknown runs.
func TestSessionJSONLExport404(t *testing.T) {
	st := store.NewMemory()
	srv, err := perchline.New(perchline.Options{APIToken: testAPIToken, DataDir: t.TempDir(), Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/v2/runs/missing/session.jsonl", nil)
	if err != nil {
		t.Fatal(err)
	}
	withToken(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}
