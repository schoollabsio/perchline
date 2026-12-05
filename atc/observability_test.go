package atc_test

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

	"github.com/schoollabsio/atc/atc"
	"github.com/schoollabsio/atc/store"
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
	srv, err := atc.New(atc.Options{DataDir: dataDir, Store: st, LogDir: logDir})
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
	srv, err := atc.New(atc.Options{DataDir: t.TempDir(), Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ctx := context.Background()

	// Seed an agent + a terminal run with events.
	a := &atc.Agent{ID: "a1", Name: "A1", Prompt: "p", Model: "anthropic/claude-3-5-sonnet", Enabled: true}
	if err := st.CreateAgent(ctx, a); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	r := &atc.Run{ID: "r1", AgentID: "a1", Trigger: "manual", Input: "hi", Status: atc.StatusOK, StartedAt: &now, EndedAt: &now}
	if err := st.InsertRun(ctx, r); err != nil {
		t.Fatal(err)
	}
	events := []*atc.RunEvent{
		{RunID: "r1", Type: atc.EventText, Data: `{"text":"hello"}`},
		{RunID: "r1", Type: atc.EventToolCall, Data: `{"name":"search"}`},
		{RunID: "r1", Type: atc.EventComplete, Data: `{"output":"done"}`},
	}
	for _, e := range events {
		if err := st.AppendEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/v1/runs/r1/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	got := readSSETypes(strings.NewReader(string(body)))
	want := []string{atc.EventText, atc.EventToolCall, atc.EventComplete}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("event types = %v, want %v\nraw:\n%s", got, want, body)
	}
}

func TestStreamRunTerminal404(t *testing.T) {
	st := store.NewMemory()
	srv, err := atc.New(atc.Options{DataDir: t.TempDir(), Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/v1/runs/missing/stream")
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
	srv, err := atc.New(atc.Options{DataDir: t.TempDir(), Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ctx := context.Background()

	a := &atc.Agent{ID: "a1", Name: "A1", Prompt: "p", Model: "anthropic/claude-3-5-sonnet", Enabled: true}
	if err := st.CreateAgent(ctx, a); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	r := &atc.Run{ID: "r1", AgentID: "a1", Trigger: "manual", Input: "hi", Status: atc.StatusPending, StartedAt: &now}
	if err := st.InsertRun(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendEvent(ctx, &atc.RunEvent{RunID: "r1", Type: atc.EventText, Data: `{"text":"live"}`}); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	// The run is non-terminal, so the stream stays open. Bound the request with
	// a timeout: when it fires, the handler's ctx.Done() returns, closing the
	// body. The catch-up event must arrive before then.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/v1/runs/r1/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	got := readSSETypes(resp.Body)
	if len(got) == 0 || got[0] != atc.EventText {
		t.Fatalf("live event types = %v, want [text]", got)
	}
}
