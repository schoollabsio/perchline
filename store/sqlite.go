package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/schoollabsio/perchline/perchline"
)

//go:embed schema.sql
var schemaFS embed.FS

// SQLite is an perchline.Store backed by a single SQLite file (WAL mode). Secret
// values are AES-256-GCM ciphertext at rest; the key lives in a sibling
// file (<path>.key) created with 0600 permissions on first run.
type SQLite struct {
	db  *sql.DB
	key []byte
}

// OpenSQLite opens (creating if needed) the SQLite store at path and runs
// the embedded schema.
func OpenSQLite(path string) (*SQLite, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	key, err := loadOrCreateSecretKey(path + ".key")
	if err != nil {
		db.Close()
		return nil, err
	}
	// modernc.org/sqlite pragma wiring via DSN query params.
	// Busy timeout is set via the DSN so every pooled connection waits
	// instead of failing immediately with SQLITE_BUSY under concurrent writes
	// (e.g. two interval operators firing at the same instant).
	if _, err := db.Exec("PRAGMA journal_mode=WAL;"); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec("PRAGMA foreign_keys=ON;"); err != nil {
		db.Close()
		return nil, err
	}
	schema, err := schemaFS.ReadFile("schema.sql")
	if err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(string(schema)); err != nil {
		db.Close()
		return nil, err
	}
	if err := ensureColumn(db, "agents", "provider", "TEXT NOT NULL DEFAULT ''"); err != nil {
		db.Close()
		return nil, err
	}
	if err := ensureColumn(db, "agents", "deleted_at", "TEXT"); err != nil {
		db.Close()
		return nil, err
	}
	if err := ensureColumn(db, "agents", "delegate_targets", "TEXT NOT NULL DEFAULT '[]'"); err != nil {
		db.Close()
		return nil, err
	}
	if err := ensureColumn(db, "runs", "container_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		db.Close()
		return nil, err
	}
	if err := ensureColumn(db, "run_events", "created_at", "TEXT"); err != nil {
		db.Close()
		return nil, err
	}
	// Migrate legacy databases: the agents table once carried providers inline.
	// Move each entry into the shared registry and drop the column.
	if err := migrateInlineProviders(db); err != nil {
		db.Close()
		return nil, err
	}
	// Legacy databases may hold timestamps in the zero-trimmed RFC3339Nano
	// form, which does not compare lexicographically in chronological order.
	// Rewrite them into the canonical fixed-width form once, on open, so the
	// ORDER BY on the started_at column is chronological for every row.
	if err := normalizeRunTimestamps(db); err != nil {
		db.Close()
		return nil, err
	}
	return &SQLite{db: db, key: key}, nil
}

// DB exposes the underlying handle (for tests).
func (s *SQLite) DB() *sql.DB { return s.db }

func (s *SQLite) Close() error { return s.db.Close() }

// --- agents ---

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

// --- providers ---

func (s *SQLite) ListProviders(ctx context.Context) (map[string]perchline.CustomProvider, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT name, base_url, api, auth_header, api_key_env, models FROM custom_providers ORDER BY name ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]perchline.CustomProvider)
	for rows.Next() {
		var name, baseURL, api, keyEnv, models string
		var authHeader int
		if err := rows.Scan(&name, &baseURL, &api, &authHeader, &keyEnv, &models); err != nil {
			return nil, err
		}
		p := perchline.CustomProvider{
			BaseURL: baseURL, API: api, AuthHeader: authHeader != 0, APIKeyEnv: keyEnv,
		}
		if err := jsonUnmarshalStrict(models, &p.Models); err != nil {
			return nil, err
		}
		out[name] = p
	}
	return out, rows.Err()
}

func (s *SQLite) GetProvider(ctx context.Context, name string) (*perchline.CustomProvider, error) {
	query := "SELECT name, base_url, api, auth_header, api_key_env, models FROM custom_providers WHERE name=?"
	row := s.db.QueryRowContext(ctx, query, name)
	var n, baseURL, api, keyEnv, models string
	var authHeader int
	if err := row.Scan(&n, &baseURL, &api, &authHeader, &keyEnv, &models); err != nil {
		if err == sql.ErrNoRows {
			return nil, perchline.ErrProviderNotFound
		}
		return nil, err
	}
	p := &perchline.CustomProvider{
		BaseURL: baseURL, API: api, AuthHeader: authHeader != 0, APIKeyEnv: keyEnv,
	}
	if err := jsonUnmarshalStrict(models, &p.Models); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *SQLite) CreateProvider(ctx context.Context, name string, p perchline.CustomProvider) error {
	models, err := jsonMarshal(p.Models)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		"INSERT INTO custom_providers (name, base_url, api, auth_header, api_key_env, models) VALUES(?,?,?,?,?,?)",
		name, p.BaseURL, p.API, boolToInt(p.AuthHeader), p.APIKeyEnv, string(models))
	if err != nil {
		if isUniqueViolation(err) {
			return perchline.ErrProviderConflict
		}
		return err
	}
	return nil
}

func (s *SQLite) UpdateProvider(ctx context.Context, name string, p perchline.CustomProvider) error {
	models, err := jsonMarshal(p.Models)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		"UPDATE custom_providers SET base_url=?, api=?, auth_header=?, api_key_env=?, models=? WHERE name=?",
		p.BaseURL, p.API, boolToInt(p.AuthHeader), p.APIKeyEnv, string(models), name)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return perchline.ErrProviderNotFound
	}
	return nil
}

func (s *SQLite) DeleteProvider(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM custom_providers WHERE name=?", name)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return perchline.ErrProviderNotFound
	}
	return nil
}

// --- runs ---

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
	// Cutoffs are converted to the canonical form, so both stores compare the
	// same instants; an unparseable cutoff is dropped ("no cutoff"), matching
	// the memory store's filters.
	if q.Since != "" {
		if c, ok := canonicalCutoff(q.Since); ok {
			where = append(where, "started_at >= ?")
			args = append(args, c)
		}
	}
	if q.Before != "" {
		if c, ok := canonicalCutoff(q.Before); ok {
			where = append(where, "started_at < ?")
			args = append(args, c)
		}
	}
	if len(where) > 0 {
		query += " WHERE " + joinWhere(where)
	}
	// The shared ordering rule (order.go): start time, most recent first; runs
	// with no start time (NULL) sort last; ties on start time are broken by
	// id, descending.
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

// --- events ---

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

// --- helpers ---

func mustJSON(v any) string {
	b, err := jsonMarshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func scheduleJSON(s *perchline.Schedule) sql.NullString {
	if s == nil {
		return sql.NullString{Valid: false}
	}
	b, err := jsonMarshal(s)
	if err != nil {
		return sql.NullString{String: "{}", Valid: true}
	}
	return sql.NullString{String: string(b), Valid: true}
}

// --- migrations ---

// migrateInlineProviders moves each operator's legacy inline providers into the
// shared registry (custom_providers, keyed by name), then drops the column
// from agents. It is idempotent — a no-op once the column is gone.
func migrateInlineProviders(db *sql.DB) error {
	// Does the agents table still carry a providers column?
	cols, err := tableColumns(db, "agents")
	if err != nil {
		return err
	}
	if _, ok := cols["providers"]; !ok {
		return nil
	}
	// Read each operator's inline providers.
	rows, err := db.Query("SELECT id, providers FROM agents WHERE providers IS NOT NULL AND providers != '' AND providers != '{}'")
	if err != nil {
		return err
	}
	var legacy map[string]map[string]perchline.CustomProvider
	legacy = map[string]map[string]perchline.CustomProvider{}
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return err
		}
		var p map[string]perchline.CustomProvider
		if err := jsonUnmarshalStrict(raw, &p); err != nil {
			rows.Close()
			return fmt.Errorf("legacy providers for operator %s: %w", id, err)
		}
		if len(p) > 0 {
			legacy[id] = p
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// Insert into the registry (first-write-wins on name collisions: a hand-
	// edited registry entry beats a legacy inline copy).
	for _, entries := range legacy {
		for name, p := range entries {
			p.Models = append([]perchline.CustomModel(nil), p.Models...)
			var exists bool
			err := db.QueryRow("SELECT 1 FROM custom_providers WHERE name=?", name).Scan(&exists)
			if err == nil && exists {
				continue
			}
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			models, err := jsonMarshal(p.Models)
			if err != nil {
				return err
			}
			if _, err := db.Exec("INSERT INTO custom_providers (name, base_url, api, auth_header, api_key_env, models) VALUES(?,?,?,?,?,?)",
				name, p.BaseURL, p.API, boolToInt(p.AuthHeader), p.APIKeyEnv, string(models)); err != nil {
				return fmt.Errorf("migrate provider %s: %w", name, err)
			}
		}
	}
	// Drop the legacy column.
	if _, err := db.Exec("ALTER TABLE agents DROP COLUMN providers"); err != nil {
		return fmt.Errorf("drop agents.providers: %w", err)
	}
	return nil
}

// normalizeRunTimestamps rewrites every stored run timestamp that is not in
// the canonical fixed-width form into it, in one transaction. The legacy
// write path used the zero-trimming RFC3339Nano layout, and those strings do
// not compare lexicographically in chronological order ("…05.5" sorts before
// "…05", because "." < "Z"). Rewriting them on open keeps the ORDER BY on
// the raw TEXT column chronological for every row, so an upgrade never
// silently reorders or makes run history unreadable. It is idempotent: rows
// already in canonical form are left untouched, and a timestamp that fails
// to parse is kept as-is (there is no safe way to rewrite it).
func normalizeRunTimestamps(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	rows, err := tx.Query("SELECT id, started_at, ended_at FROM runs")
	if err != nil {
		return err
	}
	type legacyRow struct {
		id             string
		started, ended sql.NullString
	}
	var legacy []legacyRow
	for rows.Next() {
		var r legacyRow
		if err := rows.Scan(&r.id, &r.started, &r.ended); err != nil {
			rows.Close()
			return err
		}
		// Only collect rows that actually need a rewrite: a row already in the
		// canonical form, and an unparseable value (there is no safe way to
		// rewrite it), are both left untouched.
		started, ended := canonicalizeNullTime(r.started), canonicalizeNullTime(r.ended)
		if started.String != r.started.String || ended.String != r.ended.String {
			legacy = append(legacy, legacyRow{id: r.id, started: started, ended: ended})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	for _, r := range legacy {
		if _, err := tx.Exec("UPDATE runs SET started_at=?, ended_at=? WHERE id=?",
			r.started, r.ended, r.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// canonicalizeNullTime rewrites a stored timestamp into the canonical form.
// A NULL, an empty value, and a value that fails to parse are returned
// unchanged: there is no safe way to rewrite them.
func canonicalizeNullTime(s sql.NullString) sql.NullString {
	if !s.Valid || s.String == "" {
		return s
	}
	t, ok := parseTimestamp(s.String)
	if !ok {
		return s
	}
	return sql.NullString{String: formatTimestamp(t), Valid: true}
}

// tableColumns returns the column names present in a table.
func tableColumns(db *sql.DB, table string) (map[string]bool, error) {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, colType string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &colType, &notnull, &dflt, &pk); err != nil {
			return nil, err
		}
		out[name] = true
	}
	return out, rows.Err()
}

// isUniqueViolation reports whether err is a SQLite UNIQUE constraint
// violation (modernc.org/sqlite surfaces it as a plain error string).
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed")
}

// ensureColumn adds a column to an existing table if it is missing — a minimal,
// idempotent migration for schema evolution (e.g. adding the provider column).
func ensureColumn(db *sql.DB, table, col, decl string) error {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return err
	}
	defer rows.Close()
	exists := false
	for rows.Next() {
		var (
			cid     int
			name    string
			colType string
			notnull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &colType, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if name == col {
			exists = true
			break
		}
	}
	if exists {
		return nil
	}
	_, err = db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, col, decl))
	return err
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func ptrTime(t *time.Time) sql.NullString {
	if t == nil {
		return sql.NullString{Valid: false}
	}
	return sql.NullString{String: formatTimestamp(*t), Valid: true}
}

func nullTime(s sql.NullString) *time.Time {
	if !s.Valid {
		return nil
	}
	if t, ok := parseTimestamp(s.String); ok {
		return &t
	}
	return nil
}

func joinWhere(parts []string) string {
	out := parts[0]
	for i := 1; i < len(parts); i++ {
		out += " AND " + parts[i]
	}
	return out
}

var _ perchline.Store = (*SQLite)(nil)
