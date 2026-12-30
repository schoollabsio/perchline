// Package piwire holds the pi rpc protocol vocabulary: the records both sides of
// the sidecar speak (the prompt command, the response envelope, and the raw event
// stream) plus the launch config that describes how to spawn pi.
//
// It is the shared contract between the adapter, which owns the process and the
// framing, and the domain, which owns the orchestration. Both depend on it, so
// neither has to import the other to talk about pi, and an alternate backend can
// reuse the same vocabulary. Its only import is encoding/json: this package holds
// types and constants, and no behavior.
//
// Perchline talks to pi in pi's native rpc mode (spawned with `--mode rpc`):
// Perchline sends a single "prompt" command (the user message), then reads a
// stream of agent events off pi's stdout until pi emits a terminal event
// ("agent_settled") or the process exits. Events are passed through raw; the
// domain decodes the fields it cares about. See the pi repo (docs/rpc.md) for
// the wire spec.
package piwire

import "encoding/json"

// pi event `type` fields. These are passed through verbatim to the domain, which
// maps them onto its own RunEvent taxonomy. Terminal signal is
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

// Event is one record from pi's stdout stream. Raw carries the full
// record so the domain can decode the fields it cares about.
type Event struct {
	Type string
	Raw  json.RawMessage
}
