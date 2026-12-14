// Package piadapter wraps the pi sidecar process and its JSONL RPC
// protocol. It owns the process lifecycle, command/response
// correlation, and the raw event stream. It deliberately knows nothing
// about Perchline's domain: the executor in package perchline does the domain work.
//
// Perchline talks to pi in pi's native rpc mode (spawned with `--mode rpc`):
// Perchline sends a single "prompt" command (the user message), then reads a
// stream of agent events off pi's stdout until pi emits a terminal event
// ("agent_settled") or the process exits. Events are passed through raw;
// the executor decodes the fields it cares about. See the pi repo
// (docs/rpc.md) for the wire spec.
package piadapter

import "encoding/json"

// pi event `type` fields. These are passed through verbatim to Perchline, which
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
