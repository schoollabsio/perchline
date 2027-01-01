package piwire_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/schoollabsio/perchline/piwire"
)

// stubSession is a minimal piwire.Session, used to check the seam is expressed
// in terms of the shared types alone: no adapter, no domain.
type stubSession struct {
	sent  piwire.Prompt
	kills int
}

func (s *stubSession) SendPrompt(_ context.Context, p piwire.Prompt) (piwire.Response, error) {
	s.sent = p
	return piwire.Response{ID: p.ID, Command: p.Type, Success: true}, nil
}

func (s *stubSession) Events() <-chan piwire.Event { return nil }
func (s *stubSession) Kill() error                 { s.kills++; return nil }
func (s *stubSession) Wait() error                 { return nil }
func (s *stubSession) Close() error                { return nil }

type stubLauncher struct {
	got  piwire.LaunchConfig
	sess *stubSession
}

func (l *stubLauncher) Start(cfg piwire.LaunchConfig) (piwire.Session, error) {
	l.got = cfg
	return l.sess, nil
}

var (
	_ piwire.Session  = (*stubSession)(nil)
	_ piwire.Launcher = (*stubLauncher)(nil)
)

// TestEventConstants pins the wire vocabulary: these strings are what pi writes
// on its stdout, so a rename here would silently change how events are matched.
func TestEventConstants(t *testing.T) {
	want := map[string]string{
		"agent_start":           piwire.EventAgentStart,
		"turn_start":            piwire.EventTurnStart,
		"message_start":         piwire.EventMessageStart,
		"message_update":        piwire.EventMessageUpdate,
		"message_end":           piwire.EventMessageEnd,
		"tool_execution_start":  piwire.EventToolExecStart,
		"tool_execution_update": piwire.EventToolExecUpdate,
		"tool_execution_end":    piwire.EventToolExecEnd,
		"agent_end":             piwire.EventAgentEnd,
		"agent_settled":         piwire.EventAgentSettled,
		"auto_retry_end":        piwire.EventAutoRetryEnd,
	}
	for s, got := range want {
		if got != s {
			t.Errorf("event constant = %q, want %q", got, s)
		}
	}
}

// TestPromptJSONFraming pins the JSON on pi's stdin: the field names are the
// wire format, and the ID is omitted when empty (pi assigns it).
func TestPromptJSONFraming(t *testing.T) {
	b, err := json.Marshal(piwire.Prompt{Type: "prompt", Message: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"type":"prompt","message":"hi"}`; got != want {
		t.Fatalf("marshal = %s, want %s", got, want)
	}
	b, err = json.Marshal(piwire.Prompt{ID: "p1", Type: "prompt", Message: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"id":"p1","type":"prompt","message":"hi"}`; got != want {
		t.Fatalf("marshal = %s, want %s", got, want)
	}
}

// TestDefaultLauncherRoundTrip checks the extension point the adapter installs
// into: a launcher installed here is what a caller falls back to, and an
// uninstalled one reports nil instead of failing.
func TestDefaultLauncherRoundTrip(t *testing.T) {
	saved := piwire.DefaultLauncher()
	t.Cleanup(func() { piwire.SetDefaultLauncher(saved) })

	piwire.SetDefaultLauncher(nil)
	if got := piwire.DefaultLauncher(); got != nil {
		t.Fatalf("DefaultLauncher = %v, want nil when nothing is installed", got)
	}

	l := &stubLauncher{sess: &stubSession{}}
	piwire.SetDefaultLauncher(l)
	got := piwire.DefaultLauncher()
	if got != piwire.Launcher(l) {
		t.Fatalf("DefaultLauncher = %v, want the installed launcher", got)
	}

	sess, err := got.Start(piwire.LaunchConfig{Binary: "pi", Dir: "/w"})
	if err != nil {
		t.Fatal(err)
	}
	if l.got.Binary != "pi" || l.got.Dir != "/w" {
		t.Fatalf("launch config = %+v, want the binary and dir it was handed", l.got)
	}
	if _, ok := sess.(*stubSession); !ok {
		t.Fatalf("Start returned %T, want the session the launcher handed out", sess)
	}
}
