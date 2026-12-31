package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/schoollabsio/perchline/perchline"
)

const lineCols = "id,name,description,output,lead_operator_id,parent_line_id,created_at,updated_at,deleted_at"

func nullableString(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

func nullableStringPtr(value *string) sql.NullString {
	if value == nil || *value == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: *value, Valid: true}
}

func scanLine(r rowScanner) (*perchline.Line, error) {
	var (
		id, name, description, output, leadOperatorID string
		parentLineID, created, updated, deletedAt     sql.NullString
	)
	if err := r.Scan(&id, &name, &description, &output, &leadOperatorID, &parentLineID, &created, &updated, &deletedAt); err != nil {
		return nil, err
	}
	l := &perchline.Line{
		ID: id, Name: name, Description: description, Output: output,
		LeadOperatorID: leadOperatorID,
	}
	if parentLineID.Valid && parentLineID.String != "" {
		parent := parentLineID.String
		l.ParentLineID = &parent
	}
	if t, err := time.Parse(time.RFC3339Nano, created.String); err == nil {
		l.CreatedAt = t
	}
	if t, err := time.Parse(time.RFC3339Nano, updated.String); err == nil {
		l.UpdatedAt = t
	}
	l.DeletedAt = nullTime(deletedAt)
	return l, nil
}

// CreateLine stores a new organizational Line. The server owns reference and
// hierarchy validation; the store owns identity and timestamp persistence.
func (s *SQLite) CreateLine(ctx context.Context, l *perchline.Line) error {
	created := l.CreatedAt
	if created.IsZero() {
		created = time.Now().UTC()
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx,
		"INSERT INTO lines (id,name,description,output,lead_operator_id,parent_line_id,created_at,updated_at,deleted_at) VALUES(?,?,?,?,?,?,?,?,?)",
		l.ID, l.Name, l.Description, l.Output, l.LeadOperatorID,
		nullableStringPtr(l.ParentLineID), created.Format(time.RFC3339Nano), now, ptrTime(l.DeletedAt))
	if err != nil {
		if isUniqueViolation(err) {
			return perchline.ErrLineConflict
		}
		return err
	}
	return nil
}

// GetLine returns a Line including a soft-deleted record.
func (s *SQLite) GetLine(ctx context.Context, id string) (*perchline.Line, error) {
	l, err := scanLine(s.db.QueryRowContext(ctx, "SELECT "+lineCols+" FROM lines WHERE id=?", id))
	if err == sql.ErrNoRows {
		return nil, perchline.ErrLineNotFound
	}
	if err != nil {
		return nil, err
	}
	return l, nil
}

// UpdateLine replaces an existing Line. It never creates a missing row.
func (s *SQLite) UpdateLine(ctx context.Context, l *perchline.Line) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	created := l.CreatedAt
	if created.IsZero() {
		created = time.Now().UTC()
	}
	res, err := s.db.ExecContext(ctx,
		"UPDATE lines SET name=?,description=?,output=?,lead_operator_id=?,parent_line_id=?,created_at=?,updated_at=?,deleted_at=? WHERE id=?",
		l.Name, l.Description, l.Output, l.LeadOperatorID, nullableStringPtr(l.ParentLineID),
		created.Format(time.RFC3339Nano), now, ptrTime(l.DeletedAt), l.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return perchline.ErrLineNotFound
	}
	return nil
}

// ListLines returns active Lines ordered by ID.
func (s *SQLite) ListLines(ctx context.Context) ([]*perchline.Line, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+lineCols+" FROM lines WHERE deleted_at IS NULL ORDER BY id ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*perchline.Line
	for rows.Next() {
		l, err := scanLine(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// DeleteLine soft-deletes a Line and keeps the organizational graph connected:
// direct operators become unassigned and direct children move to the deleted
// Line's parent. The line row and its timestamps remain in the store.
func (s *SQLite) DeleteLine(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var parent sql.NullString
	var deleted sql.NullString
	err = tx.QueryRowContext(ctx, "SELECT parent_line_id,deleted_at FROM lines WHERE id=?", id).Scan(&parent, &deleted)
	if err == sql.ErrNoRows {
		return perchline.ErrLineNotFound
	}
	if err != nil {
		return err
	}
	if deleted.Valid {
		return perchline.ErrLineNotFound
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := tx.ExecContext(ctx, "UPDATE lines SET deleted_at=?,updated_at=? WHERE id=? AND deleted_at IS NULL", now, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return perchline.ErrLineNotFound
	}
	if _, err := tx.ExecContext(ctx, "UPDATE agents SET line_id=NULL,updated_at=? WHERE line_id=?", now, id); err != nil {
		return err
	}
	var parentArg any
	if parent.Valid && parent.String != "" {
		parentArg = parent.String
	}
	if _, err := tx.ExecContext(ctx, "UPDATE lines SET parent_line_id=?,updated_at=? WHERE parent_line_id=?", parentArg, now, id); err != nil {
		return err
	}
	return tx.Commit()
}
