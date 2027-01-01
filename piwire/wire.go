// Package piwire is the pi rpc wire vocabulary: the records that travel over
// pi's stdin/stdout pipes, the event-type constants, and the Session/Launcher
// seam built on them.
//
// It is a leaf: it imports only the standard library, and neither the
// low-level adapter nor the domain — so both sides depend on this vocabulary
// instead of on each other, and either side can change without the other having
// to follow.
//
// Perchline talks to pi in pi's native rpc mode (spawned with `--mode rpc`):
// Perchline sends a single "prompt" command (the user message), then reads a
// stream of agent events off pi's stdout until pi emits a terminal event
// ("agent_settled") or the process exits. Events are passed through raw; the
// consumer decodes the fields it cares about. See the pi repo (docs/rpc.md) for
// the wire spec.
package piwire

import "encoding/json"

// Event is one record from pi's stdout stream. Raw carries the full record so
// the consumer can decode the fields it cares about.
type Event struct {
	Type string
	Raw  json.RawMessage
}

// Prompt is the command Perchline sends to pi to start one agent invocation.
// It maps to pi's rpc "prompt" command; Message is the user message. pi's
// system prompt is supplied separately at launch (LaunchConfig.SystemPrompt).
type Prompt struct {
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"` // always "prompt"
	Message string `json:"message"`
}

// Response is a pi response envelope to a command that expects one.
type Response struct {
	ID      string
	Command string
	Success bool
	Data    json.RawMessage
	Err     string
}

// LaunchConfig describes how to spawn pi for one invocation.
type LaunchConfig struct {
	Binary       string   // path to pi binary (or "pi" on PATH)
	Args         []string // full argument list
	Env          []string // extra environment (merged over os.Environ by caller)
	Dir          string   // working directory (the agent workspace)
	Extension    string   // path to the deno_run.ts extension to load
	SessionDir   string   // pi session/state dir (the agent's .pi dir)
	Provider     string   // optional provider override
	Model        string   // optional model override
	SystemPrompt string   // optional system prompt (agent instructions)
}

// pi event `type` fields. These are passed through verbatim to the consumer,
// which maps them onto its own event taxonomy. Terminal signal is
// "agent_settled" (the agent will not continue through retry/compaction).
const (
	EventAgentStart     = "agent_start"
	EventTurnStart      = "turn_start"
	EventMessageStart   = "message_start"
	EventMessageUpdate  = "message_update"
	EventMessageEnd     = "message_end"
	EventToolExecStart  = "tool_execution_start"
	EventToolExecUpdate = "tool_execution_update"
	EventToolExecEnd    = "tool_execution_end"
	EventAgentEnd       = "agent_end"
	EventAgentSettled   = "agent_settled"
	EventAutoRetryEnd   = "auto_retry_end"
)
