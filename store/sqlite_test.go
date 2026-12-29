package store_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"

	_ "modernc.org/sqlite"
)

// openSQLiteTemp opens a SQLite store backed by a throwaway file in a
// per-test temp dir.
func openSQLiteTemp(t *testing.T) *store.SQLite {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// TestSQLiteOperatorRoundTrip exercises the SQLite agents path. It is the
// regression guard for the 16-column vs 15-placeholder INSERT bug, which
// only surfaced through the real store (the memory store never hit it).
func TestSQLiteOperatorRoundTrip(t *testing.T) {
	db := openSQLiteTemp(t)
	defer db.Close()
	ctx := context.Background()

	a := &perchline.Operator{
		ID:         "digest",
		Name:       "Digest",
		Prompt:     "Summarize the inbox",
		Model:      "anthropic/claude-sonnet-4-6",
		MaxRuntime: "30s",
		MaxRounds:  5,
		Enabled:    true,
		Source:     perchline.SourceYAML,
	}
	if err := db.CreateOperator(ctx, a); err != nil {
		t.Fatalf("create operator: %v", err)
	}

	got, err := db.GetOperator(ctx, "digest")
	if err != nil {
		t.Fatalf("get operator: %v", err)
	}
	if got.ID != "digest" || got.Name != "Digest" || !got.Enabled || got.MaxRounds != 5 {
		t.Fatalf("round-trip mismatch: %+v", got)
	}

	// Update (INSERT OR REPLACE path).
	got.Enabled = false
	got.Description = "Inbox summarizer"
	if err := db.UpdateOperator(ctx, got); err != nil {
		t.Fatalf("update operator: %v", err)
	}
	again, err := db.GetOperator(ctx, "digest")
	if err != nil {
		t.Fatalf("get after update: %v", err)
	}
	if again.Enabled {
		t.Fatalf("operator should be disabled after update")
	}
	if again.Description != "Inbox summarizer" {
		t.Fatalf("description not persisted: %q", again.Description)
	}

	// List.
	list, err := db.ListOperators(ctx, perchline.ListOpts{})
	if err != nil {
		t.Fatalf("list operators: %v", err)
	}
	if len(list) != 1 || list[0].ID != "digest" {
		t.Fatalf("list operators = %+v", list)
	}
}

// TestSQLiteRunAndEvents exercises the SQLite runs + events path.
func TestSQLiteRunAndEvents(t *testing.T) {
	db := openSQLiteTemp(t)
	defer db.Close()
	ctx := context.Background()

	a := &perchline.Operator{ID: "a", Name: "A", Prompt: "p", Model: "m", Enabled: true, Source: perchline.SourceAPI}
	if err := db.CreateOperator(ctx, a); err != nil {
		t.Fatal(err)
	}
	r := &perchline.Run{ID: "r1", OperatorID: "a", Trigger: "http", Status: perchline.StatusRunning}
	if err := db.InsertRun(ctx, r); err != nil {
		t.Fatalf("insert run: %v", err)
	}
	r.Status = perchline.StatusOK
	r.Output = "# Email Digest"
	r.TokensIn = 240
	r.TokensOut = 95
	if err := db.UpdateRun(ctx, r); err != nil {
		t.Fatalf("update run: %v", err)
	}
	got, err := db.GetRun(ctx, "r1")
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	if got.Status != perchline.StatusOK || got.Output != "# Email Digest" || got.TokensIn != 240 {
		t.Fatalf("run round-trip mismatch: %+v", got)
	}

	for _, typ := range []string{"text", "complete"} {
		e := &perchline.RunEvent{RunID: "r1", Type: typ, Data: `{"x":1}`}
		if err := db.AppendEvent(ctx, e); err != nil {
			t.Fatalf("append event: %v", err)
		}
	}
	events, err := db.ListEvents(ctx, "r1", 0)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	if len(events) != 2 || events[0].Seq != 1 || events[1].Seq != 2 {
		t.Fatalf("events = %+v", events)
	}
	for _, e := range events {
		if e.CreatedAt == nil {
			t.Fatalf("event %d missing created_at", e.Seq)
		}
	}
}

// TestSQLiteOperatorProviderRoundTrip verifies the explicit provider field is
// persisted and read back (create + update paths).
func TestSQLiteOperatorProviderRoundTrip(t *testing.T) {
	db := openSQLiteTemp(t)
	defer db.Close()
	ctx := context.Background()

	a := &perchline.Operator{
		ID: "gpt", Name: "GPT", Prompt: "p", Model: "openai/gpt-4o",
		Provider: "openai", Enabled: true, Source: perchline.SourceAPI,
	}
	if err := db.CreateOperator(ctx, a); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := db.GetOperator(ctx, "gpt")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Provider != "openai" {
		t.Fatalf("provider = %q, want openai", got.Provider)
	}

	// Update path (INSERT OR REPLACE) preserves provider.
	got.Provider = "anthropic"
	if err := db.UpdateOperator(ctx, got); err != nil {
		t.Fatalf("update: %v", err)
	}
	again, err := db.GetOperator(ctx, "gpt")
	if err != nil {
		t.Fatalf("get after update: %v", err)
	}
	if again.Provider != "anthropic" {
		t.Fatalf("provider not preserved on update: %q", again.Provider)
	}
}

// TestSQLiteProviderColumnMigration verifies that a database created before the
// provider column existed is migrated (ALTER TABLE ADD COLUMN) on open, and the
// legacy operator still reads back.
func TestSQLiteProviderColumnMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	ctx := context.Background()

	// Legacy 15-column schema (no provider), written directly.
	legacySchema := `CREATE TABLE agents (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
		prompt TEXT NOT NULL, model TEXT NOT NULL DEFAULT 'anthropic/claude-sonnet-4-6',
		model_opts TEXT NOT NULL DEFAULT '{}', permissions TEXT NOT NULL DEFAULT '{}',
		imports TEXT NOT NULL DEFAULT '{}', schedule TEXT, webhook_secret TEXT,
		max_runtime TEXT NOT NULL DEFAULT '3m', max_rounds INTEGER NOT NULL DEFAULT 5,
		enabled INTEGER NOT NULL DEFAULT 1, source TEXT NOT NULL DEFAULT 'yaml',
		created_at TEXT NOT NULL, updated_at TEXT NOT NULL);`
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(legacySchema); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO agents (id,name,prompt,model,created_at,updated_at) VALUES('old','Old','p','anthropic/x','2020-01-01T00:00:00Z','2020-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen with OpenSQLite: it must migrate the missing provider column.
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	got, err := db.GetOperator(ctx, "old")
	if err != nil {
		t.Fatalf("get after migration: %v", err)
	}
	if got.Provider != "" {
		t.Fatalf("legacy operator provider = %q, want empty", got.Provider)
	}
}

// TestSQLiteProviderRoundTrip exercises the shared-registry CRUD contract.
func TestSQLiteProviderRoundTrip(t *testing.T) {
	db := openSQLiteTemp(t)
	defer db.Close()
	ctx := context.Background()

	p := perchline.CustomProvider{
		BaseURL:    "http://titan/radiance/v1",
		API:        "openai-completions",
		AuthHeader: true,
		APIKeyEnv:  "RADIANCE_API_KEY",
		Models: []perchline.CustomModel{
			{ID: "inkling-2-mini", Name: "Inkling 2 Mini", ContextWindow: 131072},
		},
	}
	if err := db.CreateProvider(ctx, "radiance", p); err != nil {
		t.Fatalf("create: %v", err)
	}

	// Conflict on duplicate name.
	if err := db.CreateProvider(ctx, "radiance", p); err == nil {
		t.Fatal("expected conflict on duplicate create")
	}

	got, err := db.GetProvider(ctx, "radiance")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.BaseURL != "http://titan/radiance/v1" || !got.AuthHeader || got.APIKeyEnv != "RADIANCE_API_KEY" {
		t.Fatalf("provider = %+v", got)
	}
	if len(got.Models) != 1 || got.Models[0].ID != "inkling-2-mini" || got.Models[0].ContextWindow != 131072 {
		t.Fatalf("models = %+v", got.Models)
	}

	// Update preserves the identity and swaps fields.
	got.BaseURL = "http://titan/radiance/v2"
	got.Models = append(got.Models, perchline.CustomModel{ID: "inkling-2-small"})
	if err := db.UpdateProvider(ctx, "radiance", *got); err != nil {
		t.Fatalf("update: %v", err)
	}
	updated, err := db.GetProvider(ctx, "radiance")
	if err != nil {
		t.Fatalf("get after update: %v", err)
	}
	if updated.BaseURL != "http://titan/radiance/v2" || len(updated.Models) != 2 {
		t.Fatalf("updated = %+v", updated)
	}

	// List returns the registry.
	if err := db.CreateProvider(ctx, "acme", perchline.CustomProvider{BaseURL: "http://acme/v1", API: "openai-completions", APIKeyEnv: "ACME_KEY", Models: []perchline.CustomModel{{ID: "big"}}}); err != nil {
		t.Fatalf("create acme: %v", err)
	}
	list, err := db.ListProviders(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 || list["acme"].BaseURL != "http://acme/v1" || list["radiance"].BaseURL != "http://titan/radiance/v2" {
		t.Fatalf("list = %+v", list)
	}

	// Delete: not-found path and happy path.
	if err := db.DeleteProvider(ctx, "nonexistent"); err == nil {
		t.Fatal("expected not-found on delete of missing provider")
	}
	if err := db.DeleteProvider(ctx, "acme"); err != nil {
		t.Fatalf("delete acme: %v", err)
	}
	if _, err := db.GetProvider(ctx, "acme"); err == nil {
		t.Fatal("expected not-found after delete")
	}
}

// TestSQLiteInlineProviderMigration verifies that a database created before the
// registry existed (with providers inline on agents) migrates: the entries land
// in custom_providers, the providers column is dropped, and the operator reads back.
func TestSQLiteInlineProviderMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	ctx := context.Background()

	legacySchema := `CREATE TABLE agents (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
		prompt TEXT NOT NULL, model TEXT NOT NULL DEFAULT '',
		provider TEXT NOT NULL DEFAULT '', model_opts TEXT NOT NULL DEFAULT '{}',
		permissions TEXT NOT NULL DEFAULT '{}', imports TEXT NOT NULL DEFAULT '{}',
		schedule TEXT, webhook_secret TEXT, max_runtime TEXT NOT NULL DEFAULT '3m',
		max_rounds INTEGER NOT NULL DEFAULT 5, enabled INTEGER NOT NULL DEFAULT 1,
		source TEXT NOT NULL DEFAULT 'yaml', created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
		providers TEXT);`
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(legacySchema); err != nil {
		t.Fatal(err)
	}
	providers := `{"radiance":{"base_url":"http://titan/radiance/v1","api":"openai-completions","auth_header":true,"api_key_env":"RADIANCE_API_KEY","models":[{"id":"inkling-2-mini","name":"Inkling 2 Mini","context_window":131072}]}}`
	if _, err := raw.Exec(`INSERT INTO agents (id,name,prompt,model,created_at,updated_at,providers) VALUES('old','Old','p','inkling-2-mini','2020-01-01T00:00:00Z','2020-01-01T00:00:00Z',?)`, providers); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen with OpenSQLite: it must migrate the inline providers.
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// The operator still reads back (with the column dropped).
	got, err := db.GetOperator(ctx, "old")
	if err != nil {
		t.Fatalf("get after migration: %v", err)
	}
	if got.ID != "old" {
		t.Fatalf("operator id = %q, want old", got.ID)
	}

	// The registry gained the entry.
	p, err := db.GetProvider(ctx, "radiance")
	if err != nil {
		t.Fatalf("get migrated provider: %v", err)
	}
	if p.BaseURL != "http://titan/radiance/v1" || p.API != "openai-completions" || !p.AuthHeader || p.APIKeyEnv != "RADIANCE_API_KEY" {
		t.Fatalf("migrated provider = %+v", p)
	}
	if len(p.Models) != 1 || p.Models[0].ID != "inkling-2-mini" || p.Models[0].ContextWindow != 131072 {
		t.Fatalf("migrated models = %+v", p.Models)
	}
}

func TestSQLiteDelegateTargetsRoundTrip(t *testing.T) {
	db := openSQLiteTemp(t)
	defer db.Close()
	ctx := context.Background()

	// Create with a whitelist.
	a := &perchline.Operator{
		ID: "dispatcher", Name: "Dispatcher", Prompt: "p", Model: "anthropic/x",
		MaxRuntime: "30s", Enabled: true, Source: perchline.SourceAPI,
		DelegateTargets: []string{"builder", "cocnut-product-operator"},
	}
	if err := db.CreateOperator(ctx, a); err != nil {
		t.Fatalf("create operator: %v", err)
	}
	got, err := db.GetOperator(ctx, "dispatcher")
	if err != nil {
		t.Fatalf("get operator: %v", err)
	}
	if len(got.DelegateTargets) != 2 || got.DelegateTargets[0] != "builder" || got.DelegateTargets[1] != "cocnut-product-operator" {
		t.Fatalf("delegate targets = %+v", got.DelegateTargets)
	}

	// Update with an empty whitelist (the empty list, not nil).
	got.DelegateTargets = []string{}
	if err := db.UpdateOperator(ctx, got); err != nil {
		t.Fatalf("update operator: %v", err)
	}
	again, err := db.GetOperator(ctx, "dispatcher")
	if err != nil {
		t.Fatalf("get after update: %v", err)
	}
	if len(again.DelegateTargets) != 0 {
		t.Fatalf("delegate targets not cleared: %+v", again.DelegateTargets)
	}
}

// writeLegacySchema writes the given statements to a throwaway database file
// and returns the path. The statements mimic a database written by an older
// build of the store, with the column under test missing, so reopening it via
// store.OpenSQLite exercises the missing-column migration paths.
func writeLegacySchema(t *testing.T, stmts ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range stmts {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// legacyAgentsWithoutDeletedAt is the agents table as it existed before the
// deleted_at column: no provider, deleted_at, or delegate_targets column.
const legacyAgentsWithoutDeletedAt = `CREATE TABLE agents (
	id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
	prompt TEXT NOT NULL, model TEXT NOT NULL DEFAULT '',
	model_opts TEXT NOT NULL DEFAULT '{}', permissions TEXT NOT NULL DEFAULT '{}',
	imports TEXT NOT NULL DEFAULT '{}', schedule TEXT, webhook_secret TEXT,
	max_runtime TEXT NOT NULL DEFAULT '3m', max_rounds INTEGER NOT NULL DEFAULT 5,
	enabled INTEGER NOT NULL DEFAULT 1, source TEXT NOT NULL DEFAULT 'yaml',
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`

// TestSQLiteDeletedAtColumnMigration verifies that a database created before the
// deleted_at column existed gains the column on open, and the column takes
// effect: the pre-existing row reads back as not deleted, and a soft delete
// through the store API hides the operator from listings.
func TestSQLiteDeletedAtColumnMigration(t *testing.T) {
	path := writeLegacySchema(t,
		legacyAgentsWithoutDeletedAt,
		`INSERT INTO agents (id,name,prompt,model,created_at,updated_at) VALUES('old','Old','p','anthropic/x','2020-01-01T00:00:00Z','2020-01-01T00:00:00Z')`,
	)
	ctx := context.Background()
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	got, err := db.GetOperator(ctx, "old")
	if err != nil {
		t.Fatalf("get after migration: %v", err)
	}
	if got.Deleted() {
		t.Fatal("migrated deleted_at = non-nil, want the legacy operator to read back as not deleted")
	}

	if err := db.DeleteOperator(ctx, "old"); err != nil {
		t.Fatalf("delete operator: %v", err)
	}
	list, err := db.ListOperators(ctx, perchline.ListOpts{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("list after soft delete = %+v, want empty", list)
	}
}

// TestSQLiteDelegateTargetsColumnMigration verifies that a database created
// before the delegate_targets column existed gains the column (with an empty
// JSON-list default) on open, and values written after the migration
// round-trip through it.
func TestSQLiteDelegateTargetsColumnMigration(t *testing.T) {
	path := writeLegacySchema(t,
		legacyAgentsWithoutDeletedAt,
		`INSERT INTO agents (id,name,prompt,model,created_at,updated_at) VALUES('old','Old','p','anthropic/x','2020-01-01T00:00:00Z','2020-01-01T00:00:00Z')`,
	)
	ctx := context.Background()
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// The migrated column defaults to the empty JSON list: the legacy operator
	// reads back with an empty delegate-target list.
	got, err := db.GetOperator(ctx, "old")
	if err != nil {
		t.Fatalf("get after migration: %v", err)
	}
	if len(got.DelegateTargets) != 0 {
		t.Fatalf("legacy operator delegate targets = %+v, want empty", got.DelegateTargets)
	}

	// The column takes effect: values written after the migration read back.
	a := &perchline.Operator{
		ID: "dispatcher", Name: "Dispatcher", Prompt: "p", Model: "anthropic/x",
		MaxRuntime: "30s", Enabled: true, Source: perchline.SourceAPI,
		DelegateTargets: []string{"builder"},
	}
	if err := db.CreateOperator(ctx, a); err != nil {
		t.Fatalf("create operator: %v", err)
	}
	got2, err := db.GetOperator(ctx, "dispatcher")
	if err != nil {
		t.Fatalf("get operator: %v", err)
	}
	if len(got2.DelegateTargets) != 1 || got2.DelegateTargets[0] != "builder" {
		t.Fatalf("delegate targets = %+v, want [builder]", got2.DelegateTargets)
	}
}

// TestSQLiteRunContainerIDColumnMigration verifies that a database created
// before the runs.container_id column existed gains the column (with an empty
// string default) on open, and the column takes effect: the pre-existing run
// reads back with an empty container ID, and SetContainerID through the store
// API updates the value that reads back.
func TestSQLiteRunContainerIDColumnMigration(t *testing.T) {
	path := writeLegacySchema(t,
		legacyAgentsWithoutDeletedAt,
		`INSERT INTO agents (id,name,prompt,model,created_at,updated_at) VALUES('old','Old','p','anthropic/x','2020-01-01T00:00:00Z','2020-01-01T00:00:00Z')`,
		`CREATE TABLE runs (
			id TEXT PRIMARY KEY, agent_id TEXT NOT NULL, trigger TEXT NOT NULL, input TEXT,
			status TEXT NOT NULL DEFAULT 'pending', output TEXT, error TEXT,
			tokens_in INTEGER NOT NULL DEFAULT 0, tokens_out INTEGER NOT NULL DEFAULT 0,
			cost_usd REAL NOT NULL DEFAULT 0.0, started_at TEXT, ended_at TEXT, duration_ms INTEGER)`,
		`INSERT INTO runs (id,agent_id,trigger,input,status,output,error,tokens_in,tokens_out,cost_usd,started_at,ended_at,duration_ms) VALUES('r1','old','http','','pending','','',0,0,0.0,NULL,NULL,NULL)`,
	)
	ctx := context.Background()
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	got, err := db.GetRun(ctx, "r1")
	if err != nil {
		t.Fatalf("get after migration: %v", err)
	}
	if got.ContainerID != "" {
		t.Fatalf("migrated container_id = %q, want empty", got.ContainerID)
	}

	if err := db.SetContainerID(ctx, "r1", "ctr-1"); err != nil {
		t.Fatalf("set container id: %v", err)
	}
	got2, err := db.GetRun(ctx, "r1")
	if err != nil {
		t.Fatalf("get after set: %v", err)
	}
	if got2.ContainerID != "ctr-1" {
		t.Fatalf("container_id = %q, want ctr-1", got2.ContainerID)
	}
}

// TestSQLiteRunEventsCreatedAtColumnMigration verifies that a database created
// before the run_events.created_at column existed gains the column on open,
// and the column takes effect: pre-existing events read back with a nil
// created_at, and events written after the migration carry one.
func TestSQLiteRunEventsCreatedAtColumnMigration(t *testing.T) {
	path := writeLegacySchema(t,
		legacyAgentsWithoutDeletedAt,
		`INSERT INTO agents (id,name,prompt,model,created_at,updated_at) VALUES('old','Old','p','anthropic/x','2020-01-01T00:00:00Z','2020-01-01T00:00:00Z')`,
		`CREATE TABLE runs (
			id TEXT PRIMARY KEY, agent_id TEXT NOT NULL, trigger TEXT NOT NULL, input TEXT,
			status TEXT NOT NULL DEFAULT 'pending', output TEXT, error TEXT,
			tokens_in INTEGER NOT NULL DEFAULT 0, tokens_out INTEGER NOT NULL DEFAULT 0,
			cost_usd REAL NOT NULL DEFAULT 0.0, started_at TEXT, ended_at TEXT, duration_ms INTEGER)`,
		`CREATE TABLE run_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			run_id TEXT NOT NULL, seq INTEGER NOT NULL,
			type TEXT NOT NULL, data TEXT NOT NULL)`,
		`INSERT INTO runs (id,agent_id,trigger,input,status,output,error,tokens_in,tokens_out,cost_usd,started_at,ended_at,duration_ms) VALUES('r1','old','http','','pending','','',0,0,0.0,NULL,NULL,NULL)`,
		`INSERT INTO run_events (run_id,seq,type,data) VALUES('r1',1,'text','{"x":1}')`,
	)
	ctx := context.Background()
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// The pre-existing event reads back with a nil created_at.
	events, err := db.ListEvents(ctx, "r1", 0)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	if len(events) != 1 || events[0].CreatedAt != nil {
		t.Fatalf("events after migration = %+v, want one event with nil created_at", events)
	}

	// The column takes effect: events written after the migration carry one.
	if _, err := db.GetRun(ctx, "r1"); err != nil {
		t.Fatalf("get run: %v", err)
	}
	e := &perchline.RunEvent{RunID: "r1", Type: perchline.EventText, Data: `{"x":2}`}
	if err := db.AppendEvent(ctx, e); err != nil {
		t.Fatalf("append event: %v", err)
	}
	events, err = db.ListEvents(ctx, "r1", 0)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	if len(events) != 2 || events[1].CreatedAt == nil {
		t.Fatalf("appended event missing created_at: %+v", events)
	}
}
