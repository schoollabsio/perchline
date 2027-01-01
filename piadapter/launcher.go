package piadapter

import "github.com/schoollabsio/perchline/piwire"

// processLauncher is the production piwire.Launcher: the spawn is delegated to
// this package, which owns the process, its pipes, and the rpc protocol.
type processLauncher struct{}

func (processLauncher) Start(cfg piwire.LaunchConfig) (piwire.Session, error) {
	return StartProcess(cfg)
}

// Launcher returns the production launcher for the pi sidecar: a launcher over
// StartProcess.
//
// The wiring layer installs it (Options.PiLauncher, or piwire.SetDefaultLauncher
// for the callers that build an executor directly). That keeps the adapter out of
// the domain's imports: the domain names only the piwire vocabulary, so the
// dependency points from the wiring down into the adapter, never the other way.
func Launcher() piwire.Launcher { return processLauncher{} }

// *Client is the production piwire.Session: the adapter is the single source of
// the sidecar's process and protocol behavior.
var _ piwire.Session = (*Client)(nil)
