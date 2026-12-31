package perchline

import (
	"fmt"
	"strings"
)

// validateConfigLineGraph checks the YAML graph before InitFromConfig writes
// anything. API mutations validate against the live store; boot-time YAML can
// contain forward references, so it needs a separate whole-document check.
//
// The id rules are the same ones the mutation paths enforce, applied here before
// a single store write: an id must be routable (non-empty, no "/"), because a
// slash would store a Line that GET /v2/lines lists but /v2/lines/{id} can never
// address. Rejecting bad ids in the preflight keeps a rejected config from
// leaving an unroutable row behind.
func validateConfigLineGraph(cfg *Config) error {
	lines := make(map[string]*Line, len(cfg.Lines))
	for i := range cfg.Lines {
		line := cfg.Lines[i]
		normalizeLine(&line)
		if err := lineIDProblem(line.ID); err != nil {
			return err
		}
		if _, exists := lines[line.ID]; exists {
			return &ValidationError{Msg: fmt.Sprintf("line %q is declared more than once", line.ID)}
		}
		lines[line.ID] = &line
	}

	operatorIDs := make(map[string]bool, len(cfg.Operators))
	for _, def := range cfg.Operators {
		operatorIDs[def.ID] = true
	}
	for _, id := range sortedKeys(lines) {
		line := lines[id]
		if line.LeadOperatorID != "" && !operatorIDs[line.LeadOperatorID] {
			return &ValidationError{Msg: fmt.Sprintf("lead operator %q not found in YAML", line.LeadOperatorID)}
		}
		if line.ParentLineID != nil {
			if _, exists := lines[*line.ParentLineID]; !exists {
				return &ValidationError{Msg: fmt.Sprintf("parent line %q not found in YAML", *line.ParentLineID)}
			}
		}
	}
	for _, def := range cfg.Operators {
		lineID := strings.TrimSpace(def.LineID)
		if lineID != "" {
			if _, exists := lines[lineID]; !exists {
				return &ValidationError{Msg: fmt.Sprintf("line %q not found in YAML", lineID)}
			}
		}
	}

	// Depth-first cycle detection handles direct and transitive cycles,
	// including self-parenting, without relying on map iteration order for the
	// graph walk itself.
	state := make(map[string]uint8, len(lines))
	var visit func(string) error
	visit = func(id string) error {
		switch state[id] {
		case 1:
			return &ValidationError{Msg: fmt.Sprintf("line parent cycle involving %q", id)}
		case 2:
			return nil
		}
		state[id] = 1
		parent := lines[id].ParentLineID
		if parent != nil {
			if err := visit(*parent); err != nil {
				return err
			}
		}
		state[id] = 2
		return nil
	}
	for _, id := range sortedKeys(lines) {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}
