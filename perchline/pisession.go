package perchline

import (
	"context"
	"errors"

	"github.com/schoollabsio/perchline/piwire"
)

// PiSession is the seam between Perchline's orchestration policy and the pi
// sidecar: it sends the task, streams pi's events, and reports when the process
// is gone. Declaring it here means no process detail (a command handle, a pipe)
// escapes into the run-orchestration code, and the pi protocol vocabulary is a
// shared package (piwire) that both sides depend on rather than one adapter's
// own types.
type PiSession interface {
	// SendPrompt sends the prompt command and waits for pi's response envelope.
	// The ctx bounds the wait; it does not bound pi's execution.
	SendPrompt(ctx context.Context, p piwire.Prompt) (piwire.Response, error)
	// Events returns pi's raw event stream. The channel closes when pi exits.
	Events() <-chan piwire.Event
	// Kill asks the sidecar process to stop immediately (a run that is being
	// cancelled must not wait for its event loop to unblock).
	Kill() error
	// Wait blocks until the sidecar exits and returns its exit error.
	Wait() error
	// Close shuts the sidecar down.
	Close() error
}

// PiLauncher starts pi for one invocation and returns the session that drives it.
// It mirrors ContainerLauncher on the container path: the in-process execution
// path depends on this interface, so the launch mechanism is injectable and can
// be swapped (or faked in tests) without editing the orchestration code.
type PiLauncher interface {
	Start(cfg piwire.LaunchConfig) (PiSession, error)
}

// errNoPiLauncher reports a domain that was built without a launcher: the caller
// injected none and the wiring layer installed none.
var errNoPiLauncher = errors.New("pi launcher is not configured: pass one via Options.PiLauncher, or install a default via SetPiLauncher")

// defaultPiLauncher is the launcher the domain falls back to when the caller
// injects none. The adapter-backed launcher lives in the wiring layer
// (cmd/*), which installs it at boot, so the domain never imports the adapter.
var defaultPiLauncher PiLauncher

// SetPiLauncher installs the launcher the domain uses when Options.PiLauncher
// names none. The wiring layer (cmd/*) calls it at boot, which keeps the adapter
// dependency out of the domain and leaves the adapter swappable without editing
// orchestration code.
func SetPiLauncher(l PiLauncher) { defaultPiLauncher = l }
