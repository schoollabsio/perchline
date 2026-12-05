package atc

import "github.com/schoollabsio/atc/tools"

// denoRunTS is ATC's single pi extension, embedded via the tools package.
// It is copied into each agent's .pi/extensions/ dir at execution time.
var denoRunTS = tools.DenoRunTS()
