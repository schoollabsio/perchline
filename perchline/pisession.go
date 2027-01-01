package perchline

import (
	"github.com/schoollabsio/perchline/piwire"
)

// PiSession is the seam between Perchline's orchestration policy and the pi
// sidecar: it sends the task, streams pi's events, and reports when the process
// is gone. Declaring it here means no process detail (a command handle, a pipe)
// escapes into the run-orchestration code, and the domain depends on the shared
// wire vocabulary rather than on any one adapter, so the adapter can be swapped
// without touching orchestration code.
type PiSession = piwire.Session

// PiLauncher starts pi for one invocation and returns the session that drives it.
// It mirrors ContainerLauncher on the container path: the in-process execution
// path depends on this interface, so the launch mechanism is injectable and can
// be swapped (or faked in tests) without editing the orchestration code.
type PiLauncher = piwire.Launcher

// resolvePiLauncher returns the launcher the in-process execution path uses: the
// injected one when there is one, and the installed default otherwise. The domain
// never names the adapter, so the default is looked up through the shared
// vocabulary rather than imported.
func resolvePiLauncher(l PiLauncher) PiLauncher {
	if l != nil {
		return l
	}
	if d := piwire.DefaultLauncher(); d != nil {
		return d
	}
	return nil
}
