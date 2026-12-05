// Package main is fakepi: a scripted, wire-compatible stand-in for
// `pi --mode rpc`, used by ATC development and integration tests to
// exercise the full executor without making LLM calls.
//
// It reads JSONL commands on stdin and writes JSONL responses/events on
// stdout, framed per piadapter/protocol.go: records are split on '\n'.
// When it receives a "task" command it answers with a response envelope,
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
// text->complete flow that echoes the task input.
func defaultScenario(input string) *Scenario {
	complete := map[string]any{
		"type":   "complete",
		"output": "[fakepi] canned output for input: " + input,
		"usage":  map[string]int{"input": 10, "output": 10},
	}
	return &Scenario{
		Name: "default",
		Events: []EventStep{
			{Emit: map[string]any{"type": "agent_start"}},
			{Emit: map[string]any{"type": "text", "text": "[fakepi] processing"}},
			{Emit: complete},
			{Emit: map[string]any{"type": "agent_end"}},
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
