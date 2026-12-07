package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"
)

// scenarioArg scans os.Args for an explicit -scenario/--scenario value.
func scenarioArg() string {
	for i := 0; i < len(os.Args)-1; i++ {
		switch os.Args[i] {
		case "-scenario", "--scenario":
			return os.Args[i+1]
		}
	}
	return ""
}

func main() {
	// Resolve the scenario path: explicit -scenario arg wins, else the
	// FAKEPI_SCENARIO env var (set by tests, passed through the merged
	// environment). Anything else in os.Args are flags injected by the pi
	// launcher (--mode rpc, -e <ext>, ...) which fakepi ignores.
	scenarioPath := scenarioArg()
	if scenarioPath == "" {
		scenarioPath = os.Getenv("FAKEPI_SCENARIO")
	}

	// The task's input is only known once we read the first task command,
	// so load the default lazily. If a scenario file is given, load it now.
	var scen *Scenario
	scenErr := func() error {
		if scenarioPath == "" {
			return nil
		}
		s, err := LoadScenario(scenarioPath)
		if err != nil {
			return err
		}
		scen = s
		return nil
	}()
	if scenErr != nil {
		fmt.Fprintf(os.Stderr, "fakepi: %v\n", scenErr)
		os.Exit(1)
	}

	reader := bufio.NewReader(os.Stdin)
	enc := json.NewEncoder(os.Stdout)

	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			if t, ok := isPrompt(line); ok {
				// Lazy-load the default scenario now that we know the input.
				if scen == nil {
					scen, scenErr = loadOrDefault(scenarioPath, t["input"].(string))
					if scenErr != nil {
						fmt.Fprintf(os.Stderr, "fakepi: %v\n", scenErr)
						os.Exit(1)
					}
				}
				if err := respond(enc, t["id"], true, ""); err != nil {
					return
				}
				emitScenario(enc, scen)
				return // one invocation per process, then exit
			}
		}
		if err != nil {
			if err != io.EOF {
				fmt.Fprintf(os.Stderr, "fakepi: read: %v\n", err)
			}
			return
		}
	}
}

// isPrompt reports whether line is a JSON "prompt" command, returning it and
// whether it was a prompt.
func isPrompt(line []byte) (map[string]any, bool) {
	var m map[string]any
	if err := json.Unmarshal(line, &m); err != nil {
		return nil, false
	}
	if m["type"] != "prompt" {
		return nil, false
	}
	return m, true
}

// respond writes pi's response envelope for a task.
func respond(enc *json.Encoder, id any, success bool, errMsg string) error {
	rec := map[string]any{
		"type":    "response",
		"command": "prompt",
		"success": success,
	}
	if id != nil {
		rec["id"] = id
	}
	if errMsg != "" {
		rec["error"] = errMsg
	}
	return enc.Encode(rec)
}

// emitScenario writes each event in order, honouring per-event delay.
func emitScenario(enc *json.Encoder, scen *Scenario) {
	for _, step := range scen.Events {
		if step.DelayMs > 0 {
			time.Sleep(time.Duration(step.DelayMs) * time.Millisecond)
		}
		if err := enc.Encode(step.Emit); err != nil {
			return
		}
	}
}
