package store

import (
	"context"
	"sort"
	"time"

	"github.com/schoollabsio/perchline/perchline"
)

func cloneLine(l *perchline.Line) *perchline.Line {
	if l == nil {
		return nil
	}
	cp := *l
	if l.ParentLineID != nil {
		parent := *l.ParentLineID
		cp.ParentLineID = &parent
	}
	if l.DeletedAt != nil {
		deleted := *l.DeletedAt
		cp.DeletedAt = &deleted
	}
	return &cp
}

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	cp := *value
	return &cp
}

func (m *Memory) CreateLine(ctx context.Context, l *perchline.Line) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.lines[l.ID]; ok {
		return perchline.ErrLineConflict
	}
	cp := cloneLine(l)
	now := time.Now().UTC()
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = now
	}
	cp.UpdatedAt = now
	m.lines[l.ID] = cp
	return nil
}

func (m *Memory) GetLine(ctx context.Context, id string) (*perchline.Line, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	l, ok := m.lines[id]
	if !ok {
		return nil, perchline.ErrLineNotFound
	}
	return cloneLine(l), nil
}

func (m *Memory) UpdateLine(ctx context.Context, l *perchline.Line) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.lines[l.ID]; !ok {
		return perchline.ErrLineNotFound
	}
	cp := cloneLine(l)
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = time.Now().UTC()
	}
	cp.UpdatedAt = time.Now().UTC()
	m.lines[l.ID] = cp
	return nil
}

func (m *Memory) ListLines(ctx context.Context) ([]*perchline.Line, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*perchline.Line, 0, len(m.lines))
	for _, l := range m.lines {
		if l.Deleted() {
			continue
		}
		out = append(out, cloneLine(l))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// DeleteLine soft-deletes a Line and repairs direct references in one locked
// operation, matching the SQLite transaction's behavior.
func (m *Memory) DeleteLine(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.lines[id]
	if !ok || l.Deleted() {
		return perchline.ErrLineNotFound
	}
	now := time.Now().UTC()
	parent := cloneString(l.ParentLineID)
	deleted := cloneLine(l)
	deleted.DeletedAt = &now
	deleted.UpdatedAt = now
	m.lines[id] = deleted

	for operatorID, operator := range m.operators {
		if operator.LineID != id {
			continue
		}
		cp := *operator
		cp.LineID = ""
		cp.UpdatedAt = now
		m.operators[operatorID] = &cp
	}
	for childID, child := range m.lines {
		if childID == id || child.ParentLineID == nil || *child.ParentLineID != id {
			continue
		}
		cp := cloneLine(child)
		cp.ParentLineID = cloneString(parent)
		cp.UpdatedAt = now
		m.lines[childID] = cp
	}
	return nil
}

// clearLineLeadLocked removes a soft-deleted operator from any Line Lead
// references. The caller must hold m.mu.
func (m *Memory) clearLineLeadLocked(operatorID string, now time.Time) {
	for lineID, line := range m.lines {
		if line.LeadOperatorID != operatorID {
			continue
		}
		cp := cloneLine(line)
		cp.LeadOperatorID = ""
		cp.UpdatedAt = now
		m.lines[lineID] = cp
	}
}
