package perchline

import (
	"context"

	"github.com/schoollabsio/perchline/piadapter"
)

// PiSession is the seam between Perchline's orchestration policy and the pi
// sidecar: it sends the task, streams pi's events, and reports when the process
// is gone. Declaring it here means no process detail (a command handle, a pipe)
// escapes into the run-orchestration code, and the pi protocol stays inside the
// low-level adapter module.
type PiSession interface {
	// SendPrompt sends the prompt command and waits for pi's response envelope.
	// The ctx bounds the wait; it does not bound pi's execution.
	SendPrompt(ctx context.Context, p piadapter.Prompt) (piadapter.Response, error)
	// Events returns pi's raw event stream. The channel closes when pi exits.
	Events() <-chan piadapter.Event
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
	Start(cfg piadapter.LaunchConfig) (PiSession, error)
}

// piProcessLauncher is the production PiLauncher: the spawn is delegated to
// piadapter, which owns the process, its pipes, and the rpc protocol.
type piProcessLauncher struct{}

func (piProcessLauncher) Start(cfg piadapter.LaunchConfig) (PiSession, error) {
	client, err := piadapter.StartProcess(cfg)
	if err != nil {
		return nil, err
	}
	return client, nil
}

// newPiLauncher returns the production pi sidecar launcher (a piadapter-backed
// PiLauncher).
func newPiLauncher() PiLauncher { return piProcessLauncher{} }

// *piadapter.Client is the production PiSession: the adapter is the single
// source of the sidecar's process and protocol behavior.
var _ PiSession = (*piadapter.Client)(nil)
