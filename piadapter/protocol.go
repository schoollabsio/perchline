// Package piadapter wraps the pi sidecar process and its JSONL RPC
// protocol. It owns the process lifecycle, command/response
// correlation, and the raw event stream. It deliberately knows nothing
// about ATC's domain: the executor in package atc does the domain work.
//
// ATC talks to pi in a simple "task" model: ATC spawns pi in --mode rpc,
// sends a single "task" command (the agent's prompt + optional input),
// then reads a stream of events off pi's stdout until pi emits a terminal
// event ("complete" or "error") or the process exits.
package piadapter

import "encoding/json"

// Event type constants. These are the "type" fields pi emits on its
// stdout stream. ATC's run_events table stores these verbatim.
const (
	EventAgentStart = "agent_start" // invocation began
	EventText       = "text"        // a piece of assistant text
	EventToolCall   = "tool_call"   // pi is about to run a tool
	EventToolResult = "tool_result" // a tool finished
	EventComplete   = "complete"    // terminal: final output captured
	EventError      = "error"       // terminal: failure
	EventAgentEnd   = "agent_end"   // pi settled the invocation
)

// Task is the command ATC sends to pi to start one agent invocation.
type Task struct {
	Type      string `json:"type"` // always "task"
	ID        string `json:"id"`
	Content   string `json:"content"` // the agent's prompt (the user message)
	Input     string `json:"input,omitempty"`
	MaxRounds int    `json:"maxRounds,omitempty"` // 0 = pi default
}

// Response is a pi response envelope to a command that expects one.
type Response struct {
	ID      string
	Command string
	Success bool
	Data    json.RawMessage
	Err     string
}
