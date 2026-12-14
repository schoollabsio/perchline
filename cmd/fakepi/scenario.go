// Package main is fakepi: a scripted, wire-compatible stand-in for
// `pi --mode rpc`, used by Perchline development and integration tests to
// exercise the full executor without making LLM calls.
//
// It reads JSONL commands on stdin and writes JSONL responses/events on
// stdout, framed per piadapter/protocol.go: records are split on '\n'.
// When it receives a "prompt" command it answers with a response envelope,
// then replays the events from a scenario file (one per invocation),
// then exits. Without -scenario it replays a tiny built-in scenario so
// `fakepi` works out of the box.
package main

import (
	"encoding/json"
	"fmt"
	"os"
)

// Scenario is a scripted sequence of events fakepi emits after a task.
type Scenario struct {
	Name   string      `json:"name"`
	Events []EventStep `json:"events"`
}

// EventStep is one record to emit, with an optional delay before it.
type EventStep struct {
	Emit    map[string]any `json:"emit"`
	DelayMs int            `json:"delayMs"`
}

// LoadScenario reads and parses a scenario file.
func LoadScenario(path string) (*Scenario, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read scenario: %w", err)
	}
	var scen Scenario
	if err := json.Unmarshal(b, &scen); err != nil {
		return nil, fmt.Errorf("parse scenario %s: %w", path, err)
	}
	if scen.Name == "" {
		scen.Name = path
	}
	return &scen, nil
}

// defaultScenario is used when no -scenario is given: a trivial
// text->settled flow that echoes the task input, in pi's rpc event format.
func defaultScenario(input string) *Scenario {
	out := "[fakepi] canned output for input: " + input
	return &Scenario{
		Name: "default",
		Events: []EventStep{
			{Emit: map[string]any{"type": "agent_start"}},
			{
				Emit: map[string]any{
					"type":                  "message_update",
					"assistantMessageEvent": map[string]any{"type": "text_delta", "delta": "[fakepi] processing"},
					"usage":                 map[string]any{"input": 10, "output": 10, "cost": map[string]any{"total": 0.00004}},
				},
			},
			{
				Emit: map[string]any{
					"type": "message_end",
					"message": map[string]any{
						"role":    "assistant",
						"content": []any{map[string]any{"type": "text", "text": out}},
						"usage":   map[string]int{"input": 10, "output": 10},
					},
				},
			},
			{Emit: map[string]any{"type": "agent_settled"}},
		},
	}
}

// loadOrDefault returns the scenario at path, or the default if path is
// empty. input is threaded into the default scenario's output.
func loadOrDefault(path, input string) (*Scenario, error) {
	if path == "" {
		return defaultScenario(input), nil
	}
	return LoadScenario(path)
}
