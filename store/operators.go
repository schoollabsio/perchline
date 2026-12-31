package store

import (
	"context"
	"database/sql"
	"sort"
	"time"

	"github.com/schoollabsio/perchline/perchline"
)

// --- SQLite operators ---

// operatorCols is the canonical agents column list, in scanOperator's expected order.
// An explicit list (not SELECT *) keeps scanOperator correct whether the provider
// column was created in place (fresh schema) or appended by the migration.
const operatorCols = "id,name,description,prompt,model,provider,model_opts,permissions,imports,schedule,webhook_secret,max_runtime,max_rounds,enabled,source,created_at,updated_at,deleted_at,delegate_targets"

func (s *SQLite) CreateOperator(ctx context.Context, a *perchline.Operator) error {
	created := a.CreatedAt
	if created.IsZero() {
		created = time.Now().UTC()
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(ctx,
		"INSERT INTO agents (id,name,description,prompt,model,provider,model_opts,permissions,imports,schedule,webhook_secret,max_runtime,max_rounds,enabled,source,created_at,updated_at,deleted_at,delegate_targets) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		a.ID, a.Name, a.Description, a.Prompt, a.Model, a.Provider, mustJSON(a.ModelOpts),
		mustJSON(a.Permissions), mustJSON(a.Imports), scheduleJSON(a.Schedule),
		a.WebhookSecret, a.MaxRuntime, a.MaxRounds, boolToInt(a.Enabled),
		a.Source, created.Format(time.RFC3339Nano), now, ptrTime(a.DeletedAt), mustJSON(a.DelegateTargets))
	if err != nil {
		// A duplicate id is the typed conflict sentinel, not a raw driver
		// error: the API layer maps ErrOperatorConflict to 409 with the
		// error envelope (see writeAPIError).
		if isUniqueViolation(err) {
			return perchline.ErrOperatorConflict
		}
		return err
	}
	return nil
}

func (s *SQLite) GetOperator(ctx context.Context, id string) (*perchline.Operator, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+operatorCols+" FROM agents WHERE id=?", id)
	a, err := scanOperator(row)
	if err == sql.ErrNoRows {
		return nil, perchline.ErrOperatorNotFound
	}
	if err != nil {
		return nil, err
	}
	return a, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanOperator(r rowScanner) (*perchline.Operator, error) {
	var (
		n                                   string
		name, desc, prompt                  string
		model, provider, mo, perms, imports string
		schedule                            sql.NullString
		secret                              sql.NullString
		maxRuntime                          string
		maxRounds                           int
		enabled                             int
		source                              string
		created, updated                    string
		deletedAt                           sql.NullString
		delegateTargets                     string
	)
	err := r.Scan(&n, &name, &desc, &prompt, &model, &provider, &mo, &perms, &imports, &schedule, &secret, &maxRuntime, &maxRounds, &enabled, &source, &created, &updated, &deletedAt, &delegateTargets)
	if err != nil {
		return nil, err
	}
	a := &perchline.Operator{
		ID: n, Name: name, Description: desc, Prompt: prompt, Model: model, Provider: provider,
		MaxRuntime: maxRuntime, MaxRounds: maxRounds, Enabled: enabled != 0,
		Source: source, WebhookSecret: secret.String,
	}
	if err := jsonUnmarshalStrict(mo, &a.ModelOpts); err != nil {
		return nil, err
	}
	if err := jsonUnmarshalStrict(perms, &a.Permissions); err != nil {
		return nil, err
	}
	if err := jsonUnmarshalStrict(imports, &a.Imports); err != nil {
		return nil, err
	}
	if schedule.Valid {
		a.Schedule = &perchline.Schedule{}
		_ = jsonUnmarshalStrict(schedule.String, &a.Schedule)
	}
	if t, err := time.Parse(time.RFC3339Nano, created); err == nil {
		a.CreatedAt = t
	}
	if t, err := time.Parse(time.RFC3339Nano, updated); err == nil {
		a.UpdatedAt = t
	}
	if err := jsonUnmarshalStrict(delegateTargets, &a.DelegateTargets); err != nil {
		return nil, err
	}
	a.DeletedAt = nullTime(deletedAt)
	return a, nil
}

// UpdateOperator is an update, never an upsert: a missing id returns
// ErrOperatorNotFound and creates no row. It is a plain UPDATE (not
// INSERT OR REPLACE) so an update never silently clobbers or materializes
// state, matching the memory store's contract.
func (s *SQLite) UpdateOperator(ctx context.Context, a *perchline.Operator) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	created := a.CreatedAt
	if created.IsZero() {
		created = time.Now().UTC()
	}
	res, err := s.db.ExecContext(ctx,
		"UPDATE agents SET name=?,description=?,prompt=?,model=?,provider=?,model_opts=?,permissions=?,imports=?,schedule=?,webhook_secret=?,max_runtime=?,max_rounds=?,enabled=?,source=?,created_at=?,updated_at=?,deleted_at=?,delegate_targets=? WHERE id=?",
		a.Name, a.Description, a.Prompt, a.Model, a.Provider, mustJSON(a.ModelOpts),
		mustJSON(a.Permissions), mustJSON(a.Imports), scheduleJSON(a.Schedule),
		a.WebhookSecret, a.MaxRuntime, a.MaxRounds, boolToInt(a.Enabled),
		a.Source, created.Format(time.RFC3339Nano), now, ptrTime(a.DeletedAt), mustJSON(a.DelegateTargets), a.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return perchline.ErrOperatorNotFound
	}
	return nil
}

func (s *SQLite) DeleteOperator(ctx context.Context, id string) error {
	// Soft delete: the operator record stays (runs included) but is marked deleted
	// and hidden from the UI and the API.
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := s.db.ExecContext(ctx, "UPDATE agents SET deleted_at=?, updated_at=? WHERE id=? AND deleted_at IS NULL", now, now, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return perchline.ErrOperatorNotFound
	}
	return nil
}

func (s *SQLite) ListOperators(ctx context.Context, opts perchline.ListOpts) ([]*perchline.Operator, error) {
	query := "SELECT " + operatorCols + " FROM agents WHERE deleted_at IS NULL"
	var args []any
	var where []string
	if opts.Enabled != nil {
		where = append(where, "enabled=?")
		args = append(args, boolToInt(*opts.Enabled))
	}
	if opts.Scheduled != nil {
		if *opts.Scheduled {
			where = append(where, "schedule IS NOT NULL AND schedule != ''")
		} else {
			where = append(where, "schedule IS NULL OR schedule = ''")
		}
	}
	if len(where) > 0 {
		query += " AND " + joinWhere(where)
	}
	query += " ORDER BY id ASC"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanOperators(rows)
}

func scanOperators(rows *sql.Rows) ([]*perchline.Operator, error) {
	var out []*perchline.Operator
	for rows.Next() {
		a, err := scanOperator(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// --- Memory operators ---

func (m *Memory) CreateOperator(ctx context.Context, a *perchline.Operator) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.operators[a.ID]; ok {
		return perchline.ErrOperatorConflict
	}
	clone := *a
	m.operators[a.ID] = &clone
	return nil
}

func (m *Memory) GetOperator(ctx context.Context, id string) (*perchline.Operator, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	a, ok := m.operators[id]
	if !ok {
		return nil, perchline.ErrOperatorNotFound
	}
	clone := *a
	return &clone, nil
}

func (m *Memory) UpdateOperator(ctx context.Context, a *perchline.Operator) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.operators[a.ID]; !ok {
		return perchline.ErrOperatorNotFound
	}
	clone := *a
	clone.UpdatedAt = time.Now().UTC()
	m.operators[a.ID] = &clone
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
		clone := *a
		out = append(out, &clone)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

var _ perchline.Store = (*Memory)(nil)
