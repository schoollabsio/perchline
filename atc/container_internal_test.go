package atc

import (
	"strings"
	"testing"
)

// TestDockerRunArgs checks command construction: resource flags, sandbox env
// knobs, the least-privilege provider key, and the absence of any host-env
// leakage or privilege escalation.
func TestDockerRunArgs(t *testing.T) {
	spec := RunSpec{Agent: &Agent{ID: "a1"}, Run: &Run{ID: "r1"}}
	cfg := ContainerConfig{
		Image:      "atc-base:latest",
		Memory:     "512m",
		CPU:        "1.0",
		Network:    "atc-net",
		DataDir:    "/atc",
		PiBinary:   "pi",
		DenoBinary: "deno",
		ExtraEnv:   []string{"ANTHROPIC_API_KEY=sk-test"},
	}
	args := dockerRunArgs(spec, cfg)
	s := strings.Join(args, " ")
	for _, want := range []string{
		"run", "--rm", "-i",
		"--cap-drop=ALL", "--read-only", "--security-opt=no-new-privileges:true",
		"--tmpfs /atc:mode=1777", "--tmpfs /tmp:mode=1777",
		"--memory=512m", "--cpus=1.0", "--network=atc-net",
		"-e ATC_SANDBOX_DATA_DIR=/atc", "-e ATC_SANDBOX_PI=pi", "-e ATC_SANDBOX_DENO=deno",
		"-e ANTHROPIC_API_KEY=sk-test",
		"atc-base:latest",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("args missing %q: %v", want, args)
		}
	}
	// No host-env leakage or privilege escalation.
	for _, bad := range []string{"--env", "-e PATH=", "--privileged", "--cap-add"} {
		if strings.Contains(s, bad) {
			t.Fatalf("args contain forbidden %q: %v", bad, args)
		}
	}
}

// TestConsumeStreamFinal checks JSONL record parsing and event/finish dispatch.
func TestConsumeStreamFinal(t *testing.T) {
	stream := `{"kind":"event","event":{"type":"text","data":"a"}}
{"kind":"event","event":{"type":"complete","data":"b"}}
{"kind":"finish","run":{"id":"r1","status":"ok","output":"done"}}
`
	var events []string
	var finished *Run
	res := consumeStreamFinal(strings.NewReader(stream),
		func(ev *RunEvent) { events = append(events, ev.Type) },
		func(r *Run) { finished = r },
	)
	if res.err != nil {
		t.Fatal(res.err)
	}
	if finished == nil || finished.Status != StatusOK {
		t.Fatalf("finished = %+v, want status ok", finished)
	}
	if strings.Join(events, ",") != "text,complete" {
		t.Fatalf("events = %v, want [text complete]", events)
	}
}

// TestProviderEnvForModel checks provider extraction from a model string.
func TestProviderEnvForModel(t *testing.T) {
	tests := []struct {
		model string
		want  string
		ok    bool
	}{
		{"anthropic/claude-sonnet-4-6", "ANTHROPIC_API_KEY", true},
		{"OPENAI/GPT-4o", "OPENAI_API_KEY", true},
		{"google/gemini-pro", "GEMINI_API_KEY", true},
		{"weird-model", "", false},
		{"", "", false},
	}
	for _, tc := range tests {
		got, ok := providerEnvForModel(tc.model)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("providerEnvForModel(%q) = (%q,%v), want (%q,%v)", tc.model, got, ok, tc.want, tc.ok)
		}
	}
}

// TestProviderEnv verifies explicit provider wins, otherwise the provider is
// inferred from the model string.
func TestProviderEnv(t *testing.T) {
	// Explicit provider wins over the model.
	if got, ok := providerEnv(&Agent{Provider: "openai"}); !ok || got != "OPENAI_API_KEY" {
		t.Fatalf("providerEnv(explicit) = (%q,%v), want (OPENAI_API_KEY,true)", got, ok)
	}
	// Inferred from the model when provider is empty.
	if got, ok := providerEnv(&Agent{Model: "anthropic/claude-sonnet-4-6"}); !ok || got != "ANTHROPIC_API_KEY" {
		t.Fatalf("providerEnv(infer) = (%q,%v), want (ANTHROPIC_API_KEY,true)", got, ok)
	}
	// Unknown provider resolves to not-ok.
	if _, ok := providerEnv(&Agent{Model: "weird/x"}); ok {
		t.Fatal("providerEnv(unknown) = true, want false")
	}
}
