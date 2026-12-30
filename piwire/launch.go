package piwire

// LaunchConfig describes how to spawn pi for one invocation.
type LaunchConfig struct {
	Binary       string   // path to pi binary (or "pi" on PATH)
	Args         []string // full argument list
	Env          []string // extra environment (merged over os.Environ by the adapter)
	Dir          string   // working directory (the agent workspace)
	Extension    string   // path to the deno_run.ts extension to load
	SessionDir   string   // pi session/state dir (the agent's .pi dir)
	Provider     string   // optional provider override
	Model        string   // optional model override
	SystemPrompt string   // optional system prompt (agent instructions)
}
