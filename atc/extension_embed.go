package atc

import "github.com/schoollabsio/atc/tools"

// denoRunTS and delegateTS are ATC's pi extensions, embedded via the tools
// package. They are copied into each agent's .pi/extensions/ dir at
// execution time — deno_run.ts for agents with no delegate targets,
// delegate.ts for agents that may hand tasks to another agent.
// It is copied into each agent's .pi/extensions/ dir at execution time.
var denoRunTS = tools.DenoRunTS()
var delegateTS = tools.DelegateTS()
