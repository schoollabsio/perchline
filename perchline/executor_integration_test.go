package perchline_test

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// fakepiBin is the compiled fakepi stand-in for `pi --mode rpc`, built once
// in TestMain. It replays a canned scenario instead of calling an LLM.
var fakepiBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "perchline-fakepi-*")
	if err != nil {
		panic(err)
	}
	fakepiBin = filepath.Join(dir, "fakepi")
	cmd := exec.Command("go", "build", "-o", fakepiBin, "github.com/schoollabsio/perchline/cmd/fakepi")
	cmd.Dir = moduleRoot()
	if out, err := cmd.CombinedOutput(); err != nil {
		os.RemoveAll(dir)
		panic("build fakepi: " + err.Error() + "\n" + string(out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// moduleRoot walks up from this test file to the directory holding go.mod,
// so `go build` and testdata lookups work regardless of the cwd.
func moduleRoot() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("runtime.Caller")
	}
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			panic("go.mod not found")
		}
		dir = parent
	}
}

// newFakepiStore returns an in-memory store carrying the scenario path the
// fakepi sidecar reads. The sidecar only ever sees variables the operator
// declares in permissions.env (default-deny), so the value is seeded into the
// store here rather than inherited from the host environment.
func newFakepiStore(t *testing.T) perchline.Store {
	t.Helper()
	if _, err := os.Stat(scenarioPath(t)); err != nil {
		t.Skip("scenario missing: " + err.Error())
	}
	st := store.NewMemory()
	if err := st.SetSecret(context.Background(), "FAKEPI_SCENARIO", scenarioPath(t)); err != nil {
		t.Fatal(err)
	}
	return st
}

// scenarioPath returns the absolute path to the email-digest scenario.
func scenarioPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(moduleRoot(), "testdata", "scenarios", "email-digest.json")
}

// waitRun polls the store until the run reaches a terminal status or the
// deadline elapses.
func waitRun(t *testing.T, st perchline.Store, runID string) *perchline.Run {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		r, err := st.GetRun(context.Background(), runID)
		if err != nil {
			t.Fatalf("get run: %v", err)
		}
		switch r.Status {
		case perchline.StatusOK, perchline.StatusError, perchline.StatusTimeout, perchline.StatusMaxRounds:
			return r
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s timed out in status %q", runID, r.Status)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestExecuteFakepiEndToEnd(t *testing.T) {
	dataDir := t.TempDir()
	st := newFakepiStore(t)
	operator := &perchline.Operator{
		ID:          "email-digest",
		Name:        "Email Digest",
		Prompt:      "Summarize the inbox",
		Model:       "anthropic/claude-sonnet-4-6",
		MaxRuntime:  "30s",
		MaxRounds:   5,
		Enabled:     true,
		Source:      perchline.SourceYAML,
		Permissions: perchline.Perms{Env: []string{"FAKEPI_SCENARIO"}},
	}
	if err := st.CreateOperator(context.Background(), operator); err != nil {
		t.Fatal(err)
	}

	srv, err := perchline.New(perchline.Options{
		DataDir:  dataDir,
		MaxConc:  2,
		PiBinary: fakepiBin,
		Store:    st,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()

	run, err := srv.Invoke(context.Background(), "email-digest", "hello", "test")
	if err != nil {
		t.Fatal(err)
	}

	r := waitRun(t, st, run.ID)
	if r.Status != perchline.StatusOK {
		t.Fatalf("status = %q, want %q (err=%s)", r.Status, perchline.StatusOK, r.Error)
	}
	if !strings.Contains(r.Output, "# Email Digest") {
		t.Fatalf("output missing digest header:\n%s", r.Output)
	}
	if r.TokensIn != 240 || r.TokensOut != 95 {
		t.Fatalf("tokens = (%d,%d), want (240,95)", r.TokensIn, r.TokensOut)
	}
	// pi reports real usage cost; Perchline surfaces it (no $0 lookup table).
	if math.Abs(r.CostUSD-0.002145) > 1e-9 {
		t.Fatalf("cost_usd = %v, want ~0.002145", r.CostUSD)
	}
	if r.DurationMs < 0 {
		t.Fatalf("duration_ms = %d, want >= 0", r.DurationMs)
	}

	// Events were recorded for observability.
	events, err := st.ListEvents(context.Background(), run.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	var haveComplete, haveText bool
	for _, e := range events {
		switch e.Type {
		case "complete":
			haveComplete = true
		case "text":
			haveText = true
		}
	}
	if !haveComplete {
		t.Fatalf("no complete event recorded; got %d events", len(events))
	}
	if !haveText {
		t.Fatalf("no text event recorded; got %d events", len(events))
	}

	// prepareOperator wrote the pi config + extension into the operator dir.
	cfgPath := filepath.Join(dataDir, "agents", "email-digest", ".pi", "config.json")
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("pi config not written: %v", err)
	}
	extPath := filepath.Join(dataDir, "agents", "email-digest", ".pi", "extensions", "deno_run.ts")
	if _, err := os.Stat(extPath); err != nil {
		t.Fatalf("deno_run.ts extension not written: %v", err)
	}
}
