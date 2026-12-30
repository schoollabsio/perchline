package store

import (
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
	return &SQLite{db: db, key: key}, nil
}

// DB exposes the underlying handle (for tests).
func (s *SQLite) DB() *sql.DB { return s.db }

func (s *SQLite) Close() error { return s.db.Close() }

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

var _ perchline.Store = (*SQLite)(nil)
