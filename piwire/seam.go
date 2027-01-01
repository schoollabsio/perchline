package piwire

import "context"

// Session is the seam between orchestration and the pi sidecar: it sends the
// prompt command, streams pi's events, and reports when the process is gone.
// Declaring it here keeps process and protocol details out of the code that
// drives a run.
type Session interface {
	// SendPrompt sends the prompt command and waits for pi's response envelope.
	// The ctx bounds the wait; it does not bound pi's execution.
	SendPrompt(ctx context.Context, p Prompt) (Response, error)
	// Events returns pi's raw event stream. The channel closes when pi exits.
	Events() <-chan Event
	// Kill asks the sidecar process to stop immediately (a run that is being
	// cancelled must not wait for its event loop to unblock).
	Kill() error
	// Wait blocks until the sidecar exits and returns its exit error.
	Wait() error
	// Close shuts the sidecar down.
	Close() error
}

// Launcher starts pi for one invocation and returns the session that drives it.
// It mirrors the container launch seam: the in-process execution path depends on
// this interface, so the launch mechanism is injectable and can be swapped (or
// faked in tests) without editing the orchestration code.
type Launcher interface {
	Start(cfg LaunchConfig) (Session, error)
}

// defaultLauncher is what a caller falls back to when it injects no launcher of
// its own. The wiring layer installs the implementation, which is what keeps this
// package a leaf: the adapter never has to import the domain, and the domain never
// has to import the adapter.
var defaultLauncher Launcher

// SetDefaultLauncher installs the launcher used when a caller injects none.
// Callers that build an executor directly (the sandbox runner, the tests) use it;
// callers that configure a Server set Options.PiLauncher instead.
func SetDefaultLauncher(l Launcher) { defaultLauncher = l }

// DefaultLauncher returns the installed default, or nil when nothing in the
// binary provides a launcher.
func DefaultLauncher() Launcher { return defaultLauncher }
