package perchline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// lineIn is the create request body. Embedded struct fields are flattened by
// encoding/json, matching operatorIn.
type lineIn struct {
	Line `json:",inline"`
}

// lineUpdate is a hot-patch request. Pointer fields preserve absent keys;
// mergeLineUpdate uses the raw body to distinguish an explicit null from an
// absent nullable field.
type lineUpdate struct {
	Name           *string `json:"name"`
	Description    *string `json:"description"`
	Output         *string `json:"output"`
	LeadOperatorID *string `json:"lead_operator_id"`
	ParentLineID   *string `json:"parent_line_id"`
}

// lineIDProblem reports the routing problem with an id, if any: the id must
// be non-empty and may not contain a path separator, because every id is
// routed back on /v2/lines/{id}. A slash makes the id unroutable, so the
// create, update, and delete paths all reject it with the same rule the UI
// enforces. A nil error means the id is valid.
func lineIDProblem(id string) error {
	switch {
	case id == "":
		return &ValidationError{Msg: "line id is required"}
	case strings.Contains(id, "/"):
		return &ValidationError{Msg: `line id must not contain "/"`}
	}
	return nil
}

func normalizeLine(l *Line) {
	l.ID = strings.TrimSpace(l.ID)
	l.LeadOperatorID = strings.TrimSpace(l.LeadOperatorID)
	if l.ParentLineID != nil {
		parent := strings.TrimSpace(*l.ParentLineID)
		if parent == "" {
			l.ParentLineID = nil
		} else {
			l.ParentLineID = &parent
		}
	}
}

func mergeLineUpdate(existing *Line, in lineUpdate, rawBody []byte) *Line {
	merged := *existing
	if in.Name != nil {
		merged.Name = *in.Name
	}
	if in.Description != nil {
		merged.Description = *in.Description
	}

	var probe map[string]json.RawMessage
	_ = json.Unmarshal(rawBody, &probe)
	if raw, ok := probe["output"]; ok {
		if strings.TrimSpace(string(raw)) == "null" {
			merged.Output = ""
		} else if in.Output != nil {
			merged.Output = *in.Output
		}
	}
	if raw, ok := probe["lead_operator_id"]; ok {
		if strings.TrimSpace(string(raw)) == "null" {
			merged.LeadOperatorID = ""
		} else if in.LeadOperatorID != nil {
			merged.LeadOperatorID = *in.LeadOperatorID
		}
	}
	if raw, ok := probe["parent_line_id"]; ok {
		if strings.TrimSpace(string(raw)) == "null" {
			merged.ParentLineID = nil
		} else if in.ParentLineID != nil {
			parent := *in.ParentLineID
			merged.ParentLineID = &parent
		}
	}
	return &merged
}

// validateLine checks all organizational references and the complete parent
// chain. Empty Lines are valid: Output, LeadOperatorID, members, and children
// are all optional.
func (s *Server) validateLine(ctx context.Context, l *Line) error {
	normalizeLine(l)
	if err := lineIDProblem(l.ID); err != nil {
		return err
	}

	if l.LeadOperatorID != "" {
		operator, err := s.store.GetOperator(ctx, l.LeadOperatorID)
		if err != nil {
			if errors.Is(err, ErrOperatorNotFound) {
				return &ValidationError{Msg: fmt.Sprintf("lead operator %q not found", l.LeadOperatorID)}
			}
			return err
		}
		if operator.Deleted() {
			return &ValidationError{Msg: fmt.Sprintf("lead operator %q has been deleted", l.LeadOperatorID)}
		}
	}

	if l.ParentLineID == nil {
		return nil
	}
	parentID := *l.ParentLineID
	if parentID == l.ID {
		return &ValidationError{Msg: fmt.Sprintf("line %q cannot be its own parent", l.ID)}
	}

	// Walk ancestors, not just the immediate parent, so re-parenting cannot
	// introduce a transitive cycle.
	seen := map[string]bool{l.ID: true}
	current := parentID
	for current != "" {
		if seen[current] {
			return &ValidationError{Msg: fmt.Sprintf("line parent cycle involving %q", current)}
		}
		seen[current] = true
		parent, err := s.store.GetLine(ctx, current)
		if err != nil {
			if errors.Is(err, ErrLineNotFound) {
				return &ValidationError{Msg: fmt.Sprintf("parent line %q not found", current)}
			}
			return err
		}
		if parent.Deleted() {
			return &ValidationError{Msg: fmt.Sprintf("parent line %q has been deleted", current)}
		}
		if parent.ParentLineID == nil || *parent.ParentLineID == "" {
			break
		}
		current = *parent.ParentLineID
	}
	return nil
}

// validateOperatorLine checks the single optional Line membership on an
// operator. Empty membership is valid and means unassigned.
func (s *Server) validateOperatorLine(ctx context.Context, lineID string) error {
	if lineID == "" {
		return nil
	}
	line, err := s.store.GetLine(ctx, lineID)
	if err != nil {
		if errors.Is(err, ErrLineNotFound) {
			return &ValidationError{Msg: fmt.Sprintf("line %q not found", lineID)}
		}
		return err
	}
	if line.Deleted() {
		return &ValidationError{Msg: fmt.Sprintf("line %q has been deleted", lineID)}
	}
	return nil
}

func (s *Server) createLine(ctx context.Context, l *Line) error {
	if err := s.validateLine(ctx, l); err != nil {
		return err
	}
	now := time.Now().UTC()
	l.CreatedAt = now
	l.UpdatedAt = now
	// A created row is never born soft-deleted, even if the request body
	// carried a deleted_at marker: clear it before the store sees the record.
	l.DeletedAt = nil
	return s.store.CreateLine(ctx, l)
}

func (s *Server) updateLine(ctx context.Context, id string, in lineUpdate, rawBody []byte) (*Line, error) {
	if err := lineIDProblem(id); err != nil {
		return nil, err
	}
	existing, err := s.store.GetLine(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing.Deleted() {
		return nil, ErrLineNotFound
	}
	merged := mergeLineUpdate(existing, in, rawBody)
	merged.ID = id
	if err := s.validateLine(ctx, merged); err != nil {
		return nil, err
	}
	merged.CreatedAt = existing.CreatedAt
	merged.UpdatedAt = time.Now().UTC()
	if err := s.store.UpdateLine(ctx, merged); err != nil {
		return nil, err
	}
	return merged, nil
}

func (s *Server) deleteLine(ctx context.Context, id string) error {
	if err := lineIDProblem(id); err != nil {
		return err
	}
	return s.store.DeleteLine(ctx, id)
}

// lineView derives membership and child IDs from the current active registries.
// The IDs are sorted to keep SQLite and memory responses identical.
type lineView struct {
	Line
	OperatorIDs  []string `json:"operator_ids"`
	ChildLineIDs []string `json:"child_line_ids"`
}

func (s *Server) lineViews(ctx context.Context, lines []*Line) ([]*lineView, error) {
	operators, err := s.store.ListOperators(ctx, ListOpts{})
	if err != nil {
		return nil, err
	}
	allLines, err := s.store.ListLines(ctx)
	if err != nil {
		return nil, err
	}
	views := make([]*lineView, 0, len(lines))
	for _, line := range lines {
		view := &lineView{Line: *line, OperatorIDs: []string{}, ChildLineIDs: []string{}}
		for _, operator := range operators {
			if operator != nil && operator.LineID == line.ID {
				view.OperatorIDs = append(view.OperatorIDs, operator.ID)
			}
		}
		for _, child := range allLines {
			if child != nil && child.ParentLineID != nil && *child.ParentLineID == line.ID {
				view.ChildLineIDs = append(view.ChildLineIDs, child.ID)
			}
		}
		sort.Strings(view.OperatorIDs)
		sort.Strings(view.ChildLineIDs)
		views = append(views, view)
	}
	return views, nil
}
