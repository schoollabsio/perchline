package perchline

import (
	"strings"
	"testing"
)

// TestDockerRunArgs checks command construction: resource flags, sandbox env
// knobs, the least-privilege provider key, and the absence of any host-env
// leakage or privilege escalation.
func TestDockerRunArgs(t *testing.T) {
	spec := RunSpec{Operator: &Operator{ID: "a1"}, Run: &Run{ID: "r1"}}
	cfg := ContainerConfig{
		Image:      "perchline-base:latest",
		Memory:     "512m",
		CPU:        "1.0",
		Network:    "perchline-net",
		DataDir:    "/perchline",
		PiBinary:   "pi",
		DenoBinary: "deno",
		ExtraEnv:   []string{"ANTHROPIC_API_KEY=sk-test"},
	}
	args := dockerRunArgs(spec, cfg)
	s := strings.Join(args, " ")
	for _, want := range []string{
		"run", "--rm", "-i",
		"--cap-drop=ALL", "--read-only", "--security-opt=no-new-privileges:true",
		"--tmpfs /perchline:mode=1777,exec", "--tmpfs /tmp:mode=1777,exec",
		"--memory=512m", "--cpus=1.0", "--network=perchline-net",
		"-e PERCHLINE_SANDBOX_DATA_DIR=/perchline", "-e PERCHLINE_SANDBOX_PI=pi", "-e PERCHLINE_SANDBOX_DENO=deno",
		"-e ANTHROPIC_API_KEY=sk-test",
		"perchline-base:latest",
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
	if got, ok := providerEnv(&Operator{Provider: "openai"}); !ok || got != "OPENAI_API_KEY" {
		t.Fatalf("providerEnv(explicit) = (%q,%v), want (OPENAI_API_KEY,true)", got, ok)
	}
	// Inferred from the model when provider is empty.
	if got, ok := providerEnv(&Operator{Model: "anthropic/claude-sonnet-4-6"}); !ok || got != "ANTHROPIC_API_KEY" {
		t.Fatalf("providerEnv(infer) = (%q,%v), want (ANTHROPIC_API_KEY,true)", got, ok)
	}
	// Unknown provider resolves to not-ok.
	if _, ok := providerEnv(&Operator{Model: "weird/x"}); ok {
		t.Fatal("providerEnv(unknown) = true, want false")
	}
}
