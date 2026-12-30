package main

import (
	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/piadapter"
	"github.com/schoollabsio/perchline/piwire"
)

// piProcessLauncher is the production PiLauncher: the spawn is delegated to
// piadapter, which owns the process, its pipes, and the rpc protocol.
//
// It lives in the wiring layer, not in the domain package. The domain declares the
// PiSession/PiLauncher seam in terms of the shared piwire vocabulary, and the
// adapter — the one package that knows how to spawn pi — is wired in here. That
// keeps the pi protocol a transport detail of the adapter instead of the shared
// vocabulary of the whole system, so the adapter can be swapped without editing
// orchestration code.
type piProcessLauncher struct{}

func (piProcessLauncher) Start(cfg piwire.LaunchConfig) (perchline.PiSession, error) {
	return piadapter.StartProcess(cfg)
}

// *piadapter.Client is the production PiSession: the adapter is the single
// source of the sidecar's process and protocol behavior.
var _ perchline.PiSession = (*piadapter.Client)(nil)
