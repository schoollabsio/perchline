package perchline_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/schoollabsio/perchline/perchline"
)

// digestOperator and digestRun are a fakepi-backed operator/run pair (the
// email-digest scenario emits text/tool_call/tool_result/text/complete).
//
// The operator declares FAKEPI_SCENARIO in permissions.env: the sidecar only
// ever sees variables the operator declares (default-deny), never the host
// environment, so the scenario path must be declared to reach fakepi.
func digestOperator() *perchline.Operator {
	return &perchline.Operator{
		ID: "email-digest", Name: "Email Digest", Prompt: "Summarize the inbox",
		Model: "anthropic/claude-sonnet-4-6", MaxRuntime: "30s", MaxRounds: 5, Enabled: true,
		Permissions: perchline.Perms{Env: []string{"FAKEPI_SCENARIO"}},
	}
}

func digestRun(id string) *perchline.Run {
	started := time.Now().UTC()
	return &perchline.Run{ID: id, OperatorID: "email-digest", Trigger: "test", Input: "hello", StartedAt: &started}
}

func TestRunSpecJSONUsesOperator(t *testing.T) {
	spec, err := json.Marshal(perchline.RunSpec{Operator: digestOperator(), Run: digestRun("run-spec")})
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(spec, &payload); err != nil {
		t.Fatal(err)
	}
	if _, ok := payload["operator"]; !ok {
		t.Fatalf("RunSpec JSON missing operator key: %s", spec)
	}
	if _, ok := payload["agent"]; ok {
		t.Fatalf("RunSpec JSON contains retired agent key: %s", spec)
	}
	if _, ok := payload["run"]; !ok {
		t.Fatalf("RunSpec JSON missing run key: %s", spec)
	}
}

func TestRunOperatorStreamsEvents(t *testing.T) {
	if _, err := os.Stat(scenarioPath(t)); err != nil {
		t.Skip("scenario missing: " + err.Error())
	}
	t.Setenv("FAKEPI_SCENARIO", scenarioPath(t))

	var types []string
	final := perchline.RunOperator(context.Background(), t.TempDir(), fakepiBin, "deno", digestOperator(), digestRun("run-1"),
		map[string]perchline.CustomProvider{},
		func(ev *perchline.RunEvent) { types = append(types, ev.Type) },
		func(*perchline.Run) {},
	)
	if final == nil {
		t.Fatal("RunOperator returned no final run")
	}
	if final.Status != perchline.StatusOK {
		t.Fatalf("status = %q, want %q (err=%s)", final.Status, perchline.StatusOK, final.Error)
	}
	if !strings.Contains(final.Output, "# Email Digest") {
		t.Fatalf("output missing digest header:\n%s", final.Output)
	}
	if final.TokensIn != 240 || final.TokensOut != 95 {
		t.Fatalf("tokens = (%d,%d), want (240,95)", final.TokensIn, final.TokensOut)
	}
	want := []string{"text", "tool_call", "tool_result", "text", "complete"}
	if strings.Join(types, ",") != strings.Join(want, ",") {
		t.Fatalf("event types = %v, want %v", types, want)
	}
}

func TestRunStreamEnvelope(t *testing.T) {
	if _, err := os.Stat(scenarioPath(t)); err != nil {
		t.Skip("scenario missing: " + err.Error())
	}
	t.Setenv("FAKEPI_SCENARIO", scenarioPath(t))

	spec, err := json.Marshal(perchline.RunSpec{Operator: digestOperator(), Run: digestRun("run-2")})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := perchline.RunStream(context.Background(), bytes.NewReader(spec), &out, t.TempDir(), fakepiBin, "deno"); err != nil {
		t.Fatalf("RunStream: %v", err)
	}

	dec := json.NewDecoder(bufio.NewReader(strings.NewReader(out.String())))
	var kinds, eventTypes []string
	var finish *perchline.Run
	for {
		var rec perchline.StreamRecord
		if err := dec.Decode(&rec); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		kinds = append(kinds, rec.Kind)
		switch rec.Kind {
		case "event":
			eventTypes = append(eventTypes, rec.Event.Type)
		case "finish":
			finish = rec.Run
		}
	}
	if len(kinds) == 0 || kinds[len(kinds)-1] != "finish" {
		t.Fatalf("last kind = %q, want finish (kinds=%v)", lastKind(kinds), kinds)
	}
	if finish == nil || finish.Status != perchline.StatusOK {
		t.Fatalf("finish record = %+v, want status ok", finish)
	}
	want := []string{"text", "tool_call", "tool_result", "text", "complete"}
	if strings.Join(eventTypes, ",") != strings.Join(want, ",") {
		t.Fatalf("stream event types = %v, want %v", eventTypes, want)
	}
}

func TestProviderEnvVar(t *testing.T) {
	tests := []struct {
		provider string
		want     string
		ok       bool
	}{
		{"anthropic", "ANTHROPIC_API_KEY", true},
		{"OpenAI", "OPENAI_API_KEY", true},
		{"gemini", "GEMINI_API_KEY", true},
		{"google", "GEMINI_API_KEY", true}, // alias of "gemini"
		{"openrouter", "OPENROUTER_API_KEY", true},
		{"unknown", "", false},
	}
	for _, tc := range tests {
		got, ok := perchline.ProviderEnvVar(tc.provider)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("ProviderEnvVar(%q) = (%q,%v), want (%q,%v)", tc.provider, got, ok, tc.want, tc.ok)
		}
	}
}

func lastKind(kinds []string) string {
	if len(kinds) == 0 {
		return ""
	}
	return kinds[len(kinds)-1]
}
