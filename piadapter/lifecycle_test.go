package piadapter

import (
	"testing"
)

func TestLaunchEnvMinimalBase(t *testing.T) {
	t.Setenv("PERCHLINE_TEST_SECRET", "host-secret")
	t.Setenv("PATH", "/usr/bin")
	t.Setenv("HOME", "/home/op")
	t.Setenv("TMPDIR", "/tmp/x")

	got := launchEnv([]string{"OPENAI_API_KEY=sk-test"})

	have := envMap(got)
	// The minimal base is carried over.
	if have["PATH"] != "/usr/bin" || have["HOME"] != "/home/op" || have["TMPDIR"] != "/tmp/x" {
		t.Fatalf("base env not carried over: %v", got)
	}
	// Explicit entries are passed through.
	if have["OPENAI_API_KEY"] != "sk-test" {
		t.Fatalf("explicit entry missing: %v", got)
	}
	// Nothing else from the host environment leaks in (default-deny).
	if _, leaked := have["PERCHLINE_TEST_SECRET"]; leaked {
		t.Fatalf("host environment leaked into sidecar env: %v", got)
	}
}

func TestLaunchEnvExplicitWinsOverBase(t *testing.T) {
	t.Setenv("PATH", "/usr/bin")

	got := launchEnv([]string{"PATH=/opt/pi/bin", "HOME=/tmp/agent-home"})

	have := envMap(got)
	if have["PATH"] != "/opt/pi/bin" {
		t.Fatalf("explicit PATH did not win: %v", got)
	}
	if have["HOME"] != "/tmp/agent-home" {
		t.Fatalf("explicit HOME did not win: %v", got)
	}
	// Keys must not be duplicated by the override.
	seen := map[string]int{}
	for _, kv := range got {
		seen[kvKey(kv)]++
	}
	for k, n := range seen {
		if n > 1 {
			t.Fatalf("duplicate key %q in env (%d times): %v", k, n, got)
		}
	}
}

func TestLaunchEnvSkipsMalformedEntries(t *testing.T) {
	t.Setenv("PATH", "/usr/bin")

	got := launchEnv([]string{"=novalue", "malformed", "NO_EQ_SIGN", "KEEP=1"})

	have := envMap(got)
	if _, ok := have["NO_EQ_SIGN"]; ok {
		t.Fatalf("malformed entry without '=' was not skipped: %v", got)
	}
	if have["KEEP"] != "1" {
		t.Fatalf("valid entry missing: %v", got)
	}
	if have["PATH"] != "/usr/bin" {
		t.Fatalf("base PATH missing: %v", got)
	}
}

func TestLaunchEnvLastDuplicateWins(t *testing.T) {
	got := launchEnv([]string{"DUP=first", "DUP=second"})

	have := envMap(got)
	if have["DUP"] != "second" {
		t.Fatalf("last duplicate should win, got %q", have["DUP"])
	}
}

func envMap(env []string) map[string]string {
	m := map[string]string{}
	for _, kv := range env {
		m[kvKey(kv)] = kvValue(kv)
	}
	return m
}

func kvKey(kv string) string {
	for i := 0; i < len(kv); i++ {
		if kv[i] == '=' {
			return kv[:i]
		}
	}
	return kv
}

func kvValue(kv string) string {
	for i := 0; i < len(kv); i++ {
		if kv[i] == '=' {
			return kv[i+1:]
		}
	}
	return ""
}
