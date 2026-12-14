package perchline

import "github.com/schoollabsio/perchline/tools"

// denoRunTS and delegateTS are Perchline's pi extensions, embedded via the tools
// package. They are copied into each agent's .pi/extensions/ dir at
// execution time — deno_run.ts for agents with no delegate targets,
// delegate.ts for agents that may hand tasks to another agent.
// It is copied into each agent's .pi/extensions/ dir at execution time.
var denoRunTS = tools.DenoRunTS()
var delegateTS = tools.DelegateTS()
