package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/schoollabsio/perchline/perchline"
)

// --- SQLite runs ---

// isForeignKeyViolation reports whether err is a SQLite FOREIGN KEY violation
// (modernc.org/sqlite surfaces it as a plain error string, exactly like the
// UNIQUE violation below). The runs and run_events tables each declare a
// single foreign key, so a violation names the one id the write could not
// resolve, and both stores answer that id with the same typed sentinel.
func isForeignKeyViolation(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}

// InsertRun is a plain insert under a fresh, never-used run id: a duplicate id
// is the typed ErrRunConflict sentinel and an id for a missing operator is the
// typed ErrOperatorNotFound sentinel. Neither is ever a raw driver error.
// UpdateRun is the update path and never upserts (a missing run id returns
// the typed sentinel).
func (s *SQLite) InsertRun(ctx context.Context, r *perchline.Run) error {
	_, err := s.db.ExecContext(ctx,
		"INSERT INTO runs (id,agent_id,trigger,input,status,output,error,tokens_in,tokens_out,cost_usd,started_at,ended_at,duration_ms,container_id) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		r.ID, r.OperatorID, r.Trigger, r.Input,
		r.Status, r.Output, r.Error, r.TokensIn, r.TokensOut, r.CostUSD,
		ptrTime(r.StartedAt), ptrTime(r.EndedAt), r.DurationMs, r.ContainerID)
	if err != nil {
		// A duplicate id is the typed conflict sentinel, not a raw driver
		// error: the API layer maps ErrRunConflict to 409 with the error
		// envelope (see writeAPIError).
		if isUniqueViolation(err) {
			return perchline.ErrRunConflict
		}
		// A run never points at an operator that does not exist. Report the
		// typed sentinel rather than the driver's FOREIGN KEY error, so the
		// memory store (which rejects the same write) and this store answer
		// identically.
		if isForeignKeyViolation(err) {
			return perchline.ErrOperatorNotFound
		}
		return err
	}
	return nil
}

func (s *SQLite) GetRun(ctx context.Context, id string) (*perchline.Run, error) {
	row := s.db.QueryRowContext(ctx, "SELECT * FROM runs WHERE id=?", id)
	r, err := scanRun(row)
	if err == sql.ErrNoRows {
		return nil, perchline.ErrRunNotFound
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

func (s *SQLite) SetContainerID(ctx context.Context, runID, id string) error {
	res, err := s.db.ExecContext(ctx, "UPDATE runs SET container_id=? WHERE id=?", id, runID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return perchline.ErrRunNotFound
	}
	return nil
}

// UpdateRun is an update, never an upsert: a missing run id returns
// ErrRunNotFound and creates no row. A plain UPDATE (not INSERT OR REPLACE)
// preserves the single-row-per-id contract both stores share. Re-pointing a
// run at an operator that does not exist is the typed ErrOperatorNotFound
// sentinel, never a raw driver error.
func (s *SQLite) UpdateRun(ctx context.Context, r *perchline.Run) error {
	// An empty incoming container_id preserves the stored one — the finish
	// record written by the streaming goroutine carries no container ID
	// (the sandbox never knows it), but must not wipe the one the launcher
	// recorded. SetContainerID clears/sets explicitly for the reaper.
	res, err := s.db.ExecContext(ctx,
		"UPDATE runs SET agent_id=?,trigger=?,input=?,status=?,output=?,error=?,tokens_in=?,tokens_out=?,cost_usd=?,started_at=?,ended_at=?,duration_ms=?,container_id=COALESCE(NULLIF(?,''), (SELECT container_id FROM runs WHERE id=?)) WHERE id=?",
		r.OperatorID, r.Trigger, r.Input, r.Status, r.Output, r.Error,
		r.TokensIn, r.TokensOut, r.CostUSD, ptrTime(r.StartedAt), ptrTime(r.EndedAt), r.DurationMs,
		r.ContainerID, r.ID, r.ID)
	if err != nil {
		if isForeignKeyViolation(err) {
			return perchline.ErrOperatorNotFound
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return perchline.ErrRunNotFound
	}
	return nil
}

func (s *SQLite) ListRuns(ctx context.Context, q perchline.RunQuery) ([]*perchline.Run, error) {
	query := "SELECT runs.* FROM runs JOIN agents ON agents.id=runs.agent_id"
	var args []any
	var where []string
	where = append(where, "agents.deleted_at IS NULL")
	if q.OperatorID != "" {
		where = append(where, "agent_id=?")
		args = append(args, q.OperatorID)
	}
	if q.HasContainerID {
		where = append(where, "container_id != ''")
	}
	if q.Status != "" {
		where = append(where, "status=?")
		args = append(args, q.Status)
	}
	if q.Since != "" {
		where = append(where, "started_at >= ?")
		args = append(args, q.Since)
	}
	if q.Before != "" {
		where = append(where, "started_at < ?")
		args = append(args, q.Before)
	}
	if len(where) > 0 {
		query += " WHERE " + joinWhere(where)
	}
	query += " ORDER BY started_at DESC, id DESC"
	if q.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, q.Limit)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*perchline.Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func scanRun(r rowScanner) (*perchline.Run, error) {
	var (
		n, operatorID, trigger, status, output, errStr sql.NullString
		input                                          string
		containerID                                    string
		tin, tout                                      int
		cost                                           float64
		dur                                            sql.NullInt64
		started, ended                                 sql.NullString
	)
	err := r.Scan(&n, &operatorID, &trigger, &input, &status, &output, &errStr, &tin, &tout, &cost, &started, &ended, &dur, &containerID)
	if err != nil {
		return nil, err
	}
	return &perchline.Run{
		ID: n.String, OperatorID: operatorID.String, Trigger: trigger.String, Input: input,
		Status: status.String, Output: output.String, Error: errStr.String,
		TokensIn: tin, TokensOut: tout, CostUSD: cost, DurationMs: int64(dur.Int64),
		StartedAt: nullTime(started), EndedAt: nullTime(ended), ContainerID: containerID,
	}, nil
}

// --- SQLite events ---

// AppendEvent appends an event to an existing run's stream. A missing run id
// returns the typed ErrRunNotFound sentinel, never a raw driver error: an
// event never materializes a stream for a run that does not exist, matching
// the memory store's contract.
func (s *SQLite) AppendEvent(ctx context.Context, e *perchline.RunEvent) error {
	// Compute next seq under a transaction to stay correct under concurrency.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// A missing run is the typed sentinel, not a raw FOREIGN KEY error: the
	// check runs inside the same transaction as the insert so the run cannot
	// disappear between the two statements.
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM runs WHERE id=?", e.RunID).Scan(&exists); err == sql.ErrNoRows {
		return perchline.ErrRunNotFound
	} else if err != nil {
		return err
	}
	var maxSeq sql.NullInt64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM run_events WHERE run_id=?", e.RunID).Scan(&maxSeq); err != nil {
		return err
	}
	e.Seq = int(maxSeq.Int64 + 1)
	if e.CreatedAt == nil {
		now := time.Now().UTC()
		e.CreatedAt = &now
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO run_events(run_id, seq, type, data, created_at) VALUES(?,?,?,?,?)",
		e.RunID, e.Seq, e.Type, e.Data, ptrTime(e.CreatedAt))
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLite) ListEvents(ctx context.Context, runID string, afterSeq int) ([]*perchline.RunEvent, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT id, run_id, seq, type, data, created_at FROM run_events WHERE run_id=? AND seq > ? ORDER BY seq ASC",
		runID, afterSeq)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*perchline.RunEvent
	for rows.Next() {
		var idI, seqI int
		var runID2, typ, data string
		var createdAt sql.NullString
		err := rows.Scan(&idI, &runID2, &seqI, &typ, &data, &createdAt)
		if err != nil {
			return nil, err
		}
		out = append(out, &perchline.RunEvent{ID: idI, RunID: runID2, Seq: seqI, Type: typ, Data: data, CreatedAt: nullTime(createdAt)})
	}
	return out, rows.Err()
}

// --- Memory runs ---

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

// --- Memory events ---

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

var _ perchline.Store = (*Memory)(nil)
