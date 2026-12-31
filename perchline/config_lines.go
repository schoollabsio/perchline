package perchline

import (
	"fmt"
	"strings"
)

// ValidateConfigGraph checks the YAML graph before InitFromConfig writes
// anything, and is exported so `perchline validate` runs the same preflight as
// a Lines-only config. API mutations validate against the live store; boot-time
// YAML can contain forward references, so it needs a separate whole-document
// check.
//
// The id rules are the same ones the mutation paths enforce, applied here before
// a single store write: an id must be routable (non-empty, no "/", not a URL
// dot segment), because a slash or a dot-segment id would store a record that
// its own item route (/v2/lines/{id}, /v2/operators/{id}) can never address.
// An id declared more than once — Line or operator — is rejected outright, so a
// config can never silently apply one entry over another. Rejecting bad ids in
// the preflight keeps a rejected config from leaving a row behind.
func ValidateConfigGraph(cfg *Config) error {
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
		// The rule is applied to the id that will be stored: Resolve copies the
		// def's id straight onto the record, so the preflight and the write see the
		// same value.
		if err := operatorIDProblem(def.ID); err != nil {
			return err
		}
		if operatorIDs[def.ID] {
			return &ValidationError{Msg: fmt.Sprintf("operator %q is declared more than once", def.ID)}
		}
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
