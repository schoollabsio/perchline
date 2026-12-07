package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"time"

	_ "modernc.org/sqlite"

	"github.com/schoollabsio/atc/atc"
)

//go:embed schema.sql
var schemaFS embed.FS

// SQLite is an atc.Store backed by a single SQLite file (WAL mode).
type SQLite struct {
	db *sql.DB
}

// OpenSQLite opens (creating if needed) the SQLite store at path and runs
// the embedded schema.
func OpenSQLite(path string) (*SQLite, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	// modernc.org/sqlite pragma wiring via DSN query params.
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
	// Migrate existing databases: add the provider column if missing.
	if err := ensureColumn(db, "agents", "provider", "TEXT NOT NULL DEFAULT ''"); err != nil {
		db.Close()
		return nil, err
	}
	return &SQLite{db: db}, nil
}

// DB exposes the underlying handle (for tests).
func (s *SQLite) DB() *sql.DB { return s.db }

func (s *SQLite) Close() error { return s.db.Close() }

// --- agents ---

// agentCols is the canonical agents column list, in scanAgent's expected order.
// An explicit list (not SELECT *) keeps scanAgent correct whether the provider
// column was created in place (fresh schema) or appended by the migration.
const agentCols = "id,name,description,prompt,model,provider,model_opts,permissions,imports,schedule,webhook_secret,max_runtime,max_rounds,enabled,source,created_at,updated_at"

func (s *SQLite) CreateAgent(ctx context.Context, a *atc.Agent) error {
	return s.upsertAgent(ctx, a, false)
}

func (s *SQLite) upsertAgent(ctx context.Context, a *atc.Agent, replace bool) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	created := a.CreatedAt
	if created.IsZero() {
		created = time.Now().UTC()
	}
	query := "INSERT INTO agents (id,name,description,prompt,model,provider,model_opts,permissions,imports,schedule,webhook_secret,max_runtime,max_rounds,enabled,source,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)"
	if replace {
		query = "INSERT OR REPLACE INTO agents (id,name,description,prompt,model,provider,model_opts,permissions,imports,schedule,webhook_secret,max_runtime,max_rounds,enabled,source,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)"
	}
	_, err := s.db.ExecContext(ctx, query,
		a.ID, a.Name, a.Description, a.Prompt, a.Model, a.Provider, mustJSON(a.ModelOpts),
		mustJSON(a.Permissions), mustJSON(a.Imports), scheduleJSON(a.Schedule),
		a.WebhookSecret, a.MaxRuntime, a.MaxRounds, boolToInt(a.Enabled),
		a.Source, created.Format(time.RFC3339Nano), now)
	return err
}

func (s *SQLite) GetAgent(ctx context.Context, id string) (*atc.Agent, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+agentCols+" FROM agents WHERE id=?", id)
	a, err := scanAgent(row)
	if err == sql.ErrNoRows {
		return nil, atc.ErrAgentNotFound
	}
	if err != nil {
		return nil, err
	}
	return a, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanAgent(r rowScanner) (*atc.Agent, error) {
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
	)
	err := r.Scan(&n, &name, &desc, &prompt, &model, &provider, &mo, &perms, &imports, &schedule, &secret, &maxRuntime, &maxRounds, &enabled, &source, &created, &updated)
	if err != nil {
		return nil, err
	}
	a := &atc.Agent{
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
		a.Schedule = &atc.Schedule{}
		_ = jsonUnmarshalStrict(schedule.String, &a.Schedule)
	}
	if t, err := time.Parse(time.RFC3339Nano, created); err == nil {
		a.CreatedAt = t
	}
	if t, err := time.Parse(time.RFC3339Nano, updated); err == nil {
		a.UpdatedAt = t
	}
	return a, nil
}

func (s *SQLite) UpdateAgent(ctx context.Context, a *atc.Agent) error {
	a.UpdatedAt = time.Now().UTC()
	return s.upsertAgent(ctx, a, true)
}

func (s *SQLite) DeleteAgent(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM agents WHERE id=?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return atc.ErrAgentNotFound
	}
	return nil
}

func (s *SQLite) ListAgents(ctx context.Context, opts atc.ListOpts) ([]*atc.Agent, error) {
	query := "SELECT " + agentCols + " FROM agents"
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
		query += " WHERE " + joinWhere(where)
	}
	query += " ORDER BY id ASC"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAgents(rows)
}

func scanAgents(rows *sql.Rows) ([]*atc.Agent, error) {
	var out []*atc.Agent
	for rows.Next() {
		a, err := scanAgent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// --- runs ---

func (s *SQLite) InsertRun(ctx context.Context, r *atc.Run) error {
	return s.upsertRun(ctx, r, false)
}

func (s *SQLite) upsertRun(ctx context.Context, r *atc.Run, replace bool) error {
	query := "INSERT INTO runs (id,agent_id,trigger,input,status,output,error,tokens_in,tokens_out,cost_usd,started_at,ended_at,duration_ms) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)"
	if replace {
		query = "INSERT OR REPLACE INTO runs (id,agent_id,trigger,input,status,output,error,tokens_in,tokens_out,cost_usd,started_at,ended_at,duration_ms) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)"
	}
	_, err := s.db.ExecContext(ctx, query, r.ID, r.AgentID, r.Trigger, r.Input,
		r.Status, r.Output, r.Error, r.TokensIn, r.TokensOut, r.CostUSD,
		ptrTime(r.StartedAt), ptrTime(r.EndedAt), r.DurationMs)
	return err
}

func (s *SQLite) GetRun(ctx context.Context, id string) (*atc.Run, error) {
	row := s.db.QueryRowContext(ctx, "SELECT * FROM runs WHERE id=?", id)
	r, err := scanRun(row)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("run %q not found", id)
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

func (s *SQLite) UpdateRun(ctx context.Context, r *atc.Run) error {
	return s.upsertRun(ctx, r, true)
}

func (s *SQLite) ListRuns(ctx context.Context, q atc.RunQuery) ([]*atc.Run, error) {
	query := "SELECT * FROM runs"
	var args []any
	var where []string
	if q.AgentID != "" {
		where = append(where, "agent_id=?")
		args = append(args, q.AgentID)
	}
	if q.Status != "" {
		where = append(where, "status=?")
		args = append(args, q.Status)
	}
	if q.Since != "" {
		where = append(where, "started_at >= ?")
		args = append(args, q.Since)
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
	var out []*atc.Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func scanRun(r rowScanner) (*atc.Run, error) {
	var (
		n, agentID, trigger, status, output, errStr sql.NullString
		input                                       string
		tin, tout                                   int
		cost                                        float64
		dur                                         sql.NullInt64
		started, ended                              sql.NullString
	)
	err := r.Scan(&n, &agentID, &trigger, &input, &status, &output, &errStr, &tin, &tout, &cost, &started, &ended, &dur)
	if err != nil {
		return nil, err
	}
	return &atc.Run{
		ID: n.String, AgentID: agentID.String, Trigger: trigger.String, Input: input,
		Status: status.String, Output: output.String, Error: errStr.String,
		TokensIn: tin, TokensOut: tout, CostUSD: cost, DurationMs: int64(dur.Int64),
		StartedAt: nullTime(started), EndedAt: nullTime(ended),
	}, nil
}

// --- events ---

func (s *SQLite) AppendEvent(ctx context.Context, e *atc.RunEvent) error {
	// Compute next seq under a transaction to stay correct under concurrency.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var maxSeq sql.NullInt64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM run_events WHERE run_id=?", e.RunID).Scan(&maxSeq); err != nil {
		return err
	}
	e.Seq = int(maxSeq.Int64 + 1)
	_, err = tx.ExecContext(ctx, "INSERT INTO run_events(run_id, seq, type, data) VALUES(?,?,?,?)",
		e.RunID, e.Seq, e.Type, e.Data)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLite) ListEvents(ctx context.Context, runID string, afterSeq int) ([]*atc.RunEvent, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT id, run_id, seq, type, data FROM run_events WHERE run_id=? AND seq > ? ORDER BY seq ASC",
		runID, afterSeq)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*atc.RunEvent
	for rows.Next() {
		var idI, seqI int
		var runID2, typ, data string
		err := rows.Scan(&idI, &runID2, &seqI, &typ, &data)
		if err != nil {
			return nil, err
		}
		out = append(out, &atc.RunEvent{ID: idI, RunID: runID2, Seq: seqI, Type: typ, Data: data})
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

func scheduleJSON(s *atc.Schedule) sql.NullString {
	if s == nil {
		return sql.NullString{Valid: false}
	}
	b, err := jsonMarshal(s)
	if err != nil {
		return sql.NullString{String: "{}", Valid: true}
	}
	return sql.NullString{String: string(b), Valid: true}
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
	return sql.NullString{String: t.Format(time.RFC3339Nano), Valid: true}
}

func nullTime(s sql.NullString) *time.Time {
	if !s.Valid {
		return nil
	}
	if t, err := time.Parse(time.RFC3339Nano, s.String); err == nil {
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

var _ atc.Store = (*SQLite)(nil)
