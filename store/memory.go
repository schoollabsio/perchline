// Package store persists Perchline operators, runs, and events. It ships two
// implementations: an in-memory store (for `perchline run` and tests) and a
// SQLite store (for the long-lived server). Both implement perchline.Store.
package store

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/schoollabsio/perchline/perchline"
)

// Memory is an in-memory perchline.Store implementation. Secrets are held
// plaintext in the map — the memory store is a test/CLI double, not a
// durable backing store.
type Memory struct {
	mu        sync.RWMutex
	operators map[string]*perchline.Operator
	providers map[string]perchline.CustomProvider
	runs      map[string]*perchline.Run
	events    map[string][]*perchline.RunEvent
	nextSeq   map[string]int
	runOrder  []string
	secrets   map[string]memorySecret
}

// memorySecret is one name's env/manual values in the in-memory store.
type memorySecret struct {
	env     string
	manual  string
	updated time.Time
}

// NewMemory returns an empty in-memory store.
func NewMemory() *Memory {
	return &Memory{
		operators: make(map[string]*perchline.Operator),
		providers: make(map[string]perchline.CustomProvider),
		runs:      make(map[string]*perchline.Run),
		events:    make(map[string][]*perchline.RunEvent),
		nextSeq:   make(map[string]int),
		secrets:   make(map[string]memorySecret),
	}
}

// copyOperator returns a fully detached snapshot of an operator record: no
// field of the result is shared with the source, so later mutations of
// either record are invisible to the other. A plain struct copy is not
// enough: the Perms and DelegateTargets fields carry slices, Imports is a
// map, and Schedule, the ModelOpts pointer fields, and DeletedAt each carry
// pointers whose pointees would otherwise be shared between the two records.
//
// The copy is field-for-field, not a JSON round trip: nil, empty, and
// non-nil stay distinguishable (an empty Permissions.Env does not come back
// as a one-element slice, and a nil Schedule does not become non-nil).
func copyOperator(a *perchline.Operator) *perchline.Operator {
	if a == nil {
		return nil
	}
	// copyStrings keeps nil and empty distinguishable: a nil slice stays nil
	// and a non-nil empty slice stays a non-nil empty slice.
	copyStrings := func(s []string) []string {
		if s == nil {
			return nil
		}
		out := make([]string, len(s))
		copy(out, s)
		return out
	}
	out := *a
	out.Permissions = perchline.Perms{
		Net:   copyStrings(a.Permissions.Net),
		Read:  copyStrings(a.Permissions.Read),
		Write: copyStrings(a.Permissions.Write),
		Env:   copyStrings(a.Permissions.Env),
	}
	if a.Imports != nil {
		out.Imports = make(map[string]string, len(a.Imports))
		for k, v := range a.Imports {
			out.Imports[k] = v
		}
	}
	out.DelegateTargets = copyStrings(a.DelegateTargets)
	// Schedule holds only string fields, so copying the struct through a fresh
	// pointer is a full copy of the record it describes.
	if a.Schedule != nil {
		s := *a.Schedule
		out.Schedule = &s
	}
	// ModelOpts is a value struct whose two tuning fields are pointers; each
	// pointee gets a fresh value so writes through one never reach the other.
	if a.ModelOpts.Temperature != nil {
		t := *a.ModelOpts.Temperature
		out.ModelOpts.Temperature = &t
	}
	if a.ModelOpts.MaxTokens != nil {
		n := *a.ModelOpts.MaxTokens
		out.ModelOpts.MaxTokens = &n
	}
	if a.DeletedAt != nil {
		d := *a.DeletedAt
		out.DeletedAt = &d
	}
	return &out
}

func (m *Memory) CreateOperator(ctx context.Context, a *perchline.Operator) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.operators[a.ID]; ok {
		return perchline.ErrOperatorConflict
	}
	m.operators[a.ID] = copyOperator(a)
	return nil
}

func (m *Memory) GetOperator(ctx context.Context, id string) (*perchline.Operator, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	a, ok := m.operators[id]
	if !ok {
		return nil, perchline.ErrOperatorNotFound
	}
	return copyOperator(a), nil
}

func (m *Memory) UpdateOperator(ctx context.Context, a *perchline.Operator) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.operators[a.ID]; !ok {
		return perchline.ErrOperatorNotFound
	}
	clone := copyOperator(a)
	clone.UpdatedAt = time.Now().UTC()
	m.operators[a.ID] = clone
	return nil
}

func (m *Memory) DeleteOperator(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.operators[id]
	if !ok {
		return perchline.ErrOperatorNotFound
	}
	if a.DeletedAt != nil {
		return perchline.ErrOperatorNotFound
	}
	// Soft delete: keep the record (and its runs) but mark it deleted.
	now := time.Now().UTC()
	a.DeletedAt = &now
	a.UpdatedAt = now
	return nil
}

func (m *Memory) ListOperators(ctx context.Context, opts perchline.ListOpts) ([]*perchline.Operator, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*perchline.Operator, 0, len(m.operators))
	for _, a := range m.operators {
		if a.DeletedAt != nil {
			continue
		}
		if opts.Enabled != nil && a.Enabled != *opts.Enabled {
			continue
		}
		if opts.Scheduled != nil {
			has := a.Schedule != nil
			if *opts.Scheduled != has {
				continue
			}
		}
		out = append(out, copyOperator(a))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *Memory) ListProviders(ctx context.Context) (map[string]perchline.CustomProvider, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]perchline.CustomProvider, len(m.providers))
	for name, p := range m.providers {
		p.Models = append([]perchline.CustomModel(nil), p.Models...)
		out[name] = p
	}
	return out, nil
}

func (m *Memory) GetProvider(ctx context.Context, name string) (*perchline.CustomProvider, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.providers[name]
	if !ok {
		return nil, perchline.ErrProviderNotFound
	}
	p.Models = append([]perchline.CustomModel(nil), p.Models...)
	return &p, nil
}

func (m *Memory) CreateProvider(ctx context.Context, name string, p perchline.CustomProvider) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.providers[name]; ok {
		return perchline.ErrProviderConflict
	}
	p.Models = append([]perchline.CustomModel(nil), p.Models...)
	m.providers[name] = p
	return nil
}

func (m *Memory) UpdateProvider(ctx context.Context, name string, p perchline.CustomProvider) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.providers[name]; !ok {
		return perchline.ErrProviderNotFound
	}
	p.Models = append([]perchline.CustomModel(nil), p.Models...)
	m.providers[name] = p
	return nil
}

func (m *Memory) DeleteProvider(ctx context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.providers[name]; !ok {
		return perchline.ErrProviderNotFound
	}
	delete(m.providers, name)
	return nil
}

// InsertRun stores a run under a fresh, never-used run id. A duplicate id is
// the typed ErrRunConflict sentinel and an id for a missing operator is the
// typed ErrOperatorNotFound sentinel — never a silent overwrite, and never an
// orphan run whose operator does not exist. The existing run and its recorded
// order are left untouched by a rejected insert.
func (m *Memory) InsertRun(ctx context.Context, r *perchline.Run) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.runs[r.ID]; ok {
		return perchline.ErrRunConflict
	}
	// A run never outlives its operator: a missing operator id is the typed
	// sentinel here, exactly as the SQLite store rejects the same write with a
	// foreign-key violation. Neither store materializes an orphan run.
	if _, ok := m.operators[r.OperatorID]; !ok {
		return perchline.ErrOperatorNotFound
	}
	clone := *r
	m.runs[r.ID] = &clone
	m.runOrder = append(m.runOrder, r.ID)
	m.nextSeq[r.ID] = 0
	return nil
}

func (m *Memory) GetRun(ctx context.Context, id string) (*perchline.Run, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.runs[id]
	if !ok {
		return nil, perchline.ErrRunNotFound
	}
	clone := *r
	return &clone, nil
}

// UpdateRun is an update, never an upsert: a missing run id returns the typed
// ErrRunNotFound sentinel, and so does an id for a missing operator.
func (m *Memory) UpdateRun(ctx context.Context, r *perchline.Run) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	stored, ok := m.runs[r.ID]
	if !ok {
		// An update never upserts: a missing run id is the typed sentinel,
		// matching the SQLite store's contract.
		return perchline.ErrRunNotFound
	}
	// Re-pointing a run at an operator that does not exist is rejected here
	// too, so the two stores disagree on no input.
	if _, ok := m.operators[r.OperatorID]; !ok {
		return perchline.ErrOperatorNotFound
	}
	clone := *r
	// An empty incoming container_id preserves the stored one — the finish
	// record written by the streaming goroutine carries no container ID
	// (the sandbox never knows it), but must not wipe the one the launcher
	// recorded. SetContainerID clears/sets explicitly for the reaper.
	if clone.ContainerID == "" {
		clone.ContainerID = stored.ContainerID
	}
	m.runs[r.ID] = &clone
	return nil
}

func (m *Memory) SetContainerID(ctx context.Context, runID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[runID]
	if !ok {
		return perchline.ErrRunNotFound
	}
	r.ContainerID = id
	return nil
}

func (m *Memory) ListRuns(ctx context.Context, q perchline.RunQuery) ([]*perchline.Run, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []*perchline.Run
	for _, id := range m.runOrder {
		r := m.runs[id]
		// Runs of a soft-deleted or missing operator are invisible.
		operator, ok := m.operators[r.OperatorID]
		if !ok || operator.DeletedAt != nil {
			continue
		}
		if q.OperatorID != "" && r.OperatorID != q.OperatorID {
			continue
		}
		if q.Status != "" && r.Status != q.Status {
			continue
		}
		if q.HasContainerID && r.ContainerID == "" {
			continue
		}
		if q.Since != "" && !afterOrEqual(r.StartedAt, q.Since) {
			continue
		}
		if q.Before != "" && !beforeDate(r.StartedAt, q.Before) {
			continue
		}
		clone := *r
		out = append(out, &clone)
	}
	// runOrder is insertion order; reverse to most-recent-first.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

// AppendEvent appends an event to an existing run's stream. A missing run id
// returns the typed ErrRunNotFound sentinel and records nothing: an event
// never materializes a stream for a run that does not exist, matching the
// SQLite store's contract.
func (m *Memory) AppendEvent(ctx context.Context, e *perchline.RunEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.runs[e.RunID]; !ok {
		return perchline.ErrRunNotFound
	}
	m.nextSeq[e.RunID]++
	e.Seq = m.nextSeq[e.RunID]
	if e.CreatedAt == nil {
		now := time.Now().UTC()
		e.CreatedAt = &now
	}
	clone := *e
	m.events[e.RunID] = append(m.events[e.RunID], &clone)
	return nil
}

func (m *Memory) ListEvents(ctx context.Context, runID string, afterSeq int) ([]*perchline.RunEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []*perchline.RunEvent
	for _, e := range m.events[runID] {
		if e.Seq > afterSeq {
			clone := *e
			out = append(out, &clone)
		}
	}
	return out, nil
}

func afterOrEqual(t *time.Time, s string) bool {
	if t == nil {
		return false
	}
	// Accept RFC3339 or date-only (YYYY-MM-DD).
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if p, err := time.Parse(layout, s); err == nil {
			return !t.Before(p)
		}
	}
	return true
}

func beforeDate(t *time.Time, s string) bool {
	if t == nil {
		return false
	}
	// Accept RFC3339 or date-only (YYYY-MM-DD).
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if p, err := time.Parse(layout, s); err == nil {
			return t.Before(p)
		}
	}
	return true
}

var _ perchline.Store = (*Memory)(nil)
