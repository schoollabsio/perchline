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

// --- legacy-migration coverage ---
//
// The tests below are the reopen-a-legacy-database counterparts to
// TestSQLiteProviderColumnMigration and TestSQLiteInlineProviderMigration: each
// one hand-writes a database file that is missing exactly one column the
// embedded schema declares, reopens it through store.OpenSQLite (which is where
// the missing-column ALTER runs), and asserts the migrated column takes effect.
// Together they cover every column OpenSQLite adds.

// openLegacySQLite writes the hand-written legacy schema and its seed statements
// to a throwaway file, reopens that file the way the app does, and returns the
// store. The legacy statements are exactly the ones
// TestSQLiteProviderColumnMigration runs by hand, but as plain SQL with no
// guarantee that the resulting columns match store/schema.sql.
func openLegacySQLite(t *testing.T, stmts ...string) *store.SQLite {
	t.Helper()
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range stmts {
		if _, err := raw.Exec(s); err != nil {
			raw.Close()
			t.Fatalf("seed legacy database: %v", err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatalf("reopen legacy database: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// The legacy schemas below are the pre-migration tables written by hand. Each
// omits exactly one column, so the reopen exercises the ensureColumn path for
// that column only.

// agentsTableNoSoftDelete is the agents table before the deleted_at column
// existed (delegate_targets is already present).
const agentsTableNoSoftDelete = `CREATE TABLE agents (
	id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
	prompt TEXT NOT NULL, model TEXT NOT NULL DEFAULT 'anthropic/claude-sonnet-4-6',
	provider TEXT NOT NULL DEFAULT '', model_opts TEXT NOT NULL DEFAULT '{}',
	permissions TEXT NOT NULL DEFAULT '{}', imports TEXT NOT NULL DEFAULT '{}',
	schedule TEXT, webhook_secret TEXT, max_runtime TEXT NOT NULL DEFAULT '3m',
	max_rounds INTEGER NOT NULL DEFAULT 5, enabled INTEGER NOT NULL DEFAULT 1,
	source TEXT NOT NULL DEFAULT 'yaml', created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
	delegate_targets TEXT NOT NULL DEFAULT '[]'
);`

// agentsTableNoDelegateTargets is the agents table before the delegate_targets
// column existed (deleted_at is already present).
const agentsTableNoDelegateTargets = `CREATE TABLE agents (
	id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
	prompt TEXT NOT NULL, model TEXT NOT NULL DEFAULT 'anthropic/claude-sonnet-4-6',
	provider TEXT NOT NULL DEFAULT '', model_opts TEXT NOT NULL DEFAULT '{}',
	permissions TEXT NOT NULL DEFAULT '{}', imports TEXT NOT NULL DEFAULT '{}',
	schedule TEXT, webhook_secret TEXT, max_runtime TEXT NOT NULL DEFAULT '3m',
	max_rounds INTEGER NOT NULL DEFAULT 5, enabled INTEGER NOT NULL DEFAULT 1,
	source TEXT NOT NULL DEFAULT 'yaml', created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
	deleted_at TEXT
);`

// agentsTable is the agents table as the current schema declares it.
const agentsTable = `CREATE TABLE agents (
	id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
	prompt TEXT NOT NULL, model TEXT NOT NULL DEFAULT 'anthropic/claude-sonnet-4-6',
	provider TEXT NOT NULL DEFAULT '', model_opts TEXT NOT NULL DEFAULT '{}',
	permissions TEXT NOT NULL DEFAULT '{}', imports TEXT NOT NULL DEFAULT '{}',
	schedule TEXT, webhook_secret TEXT, max_runtime TEXT NOT NULL DEFAULT '3m',
	max_rounds INTEGER NOT NULL DEFAULT 5, enabled INTEGER NOT NULL DEFAULT 1,
	source TEXT NOT NULL DEFAULT 'yaml', created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
	deleted_at TEXT, delegate_targets TEXT NOT NULL DEFAULT '[]'
);`

// runsTableNoContainerID is the runs table before the container_id column
// existed.
const runsTableNoContainerID = `CREATE TABLE runs (
	id TEXT PRIMARY KEY, agent_id TEXT NOT NULL, trigger TEXT NOT NULL, input TEXT,
	status TEXT NOT NULL DEFAULT 'pending', output TEXT, error TEXT,
	tokens_in INTEGER NOT NULL DEFAULT 0, tokens_out INTEGER NOT NULL DEFAULT 0,
	cost_usd REAL NOT NULL DEFAULT 0.0, started_at TEXT, ended_at TEXT, duration_ms INTEGER
);`

// runsTable is the runs table as the current schema declares it.
const runsTable = `CREATE TABLE runs (
	id TEXT PRIMARY KEY, agent_id TEXT NOT NULL, trigger TEXT NOT NULL, input TEXT,
	status TEXT NOT NULL DEFAULT 'pending', output TEXT, error TEXT,
	tokens_in INTEGER NOT NULL DEFAULT 0, tokens_out INTEGER NOT NULL DEFAULT 0,
	cost_usd REAL NOT NULL DEFAULT 0.0, started_at TEXT, ended_at TEXT,
	duration_ms INTEGER, container_id TEXT NOT NULL DEFAULT ''
);`

// runEventsTableNoCreatedAt is the run_events table before the created_at
// column existed.
const runEventsTableNoCreatedAt = `CREATE TABLE run_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT, run_id TEXT NOT NULL, seq INTEGER NOT NULL,
	type TEXT NOT NULL, data TEXT NOT NULL
);`

const legacyOperator = "INSERT INTO agents (id,name,prompt,model,created_at,updated_at) " +
	"VALUES('old','Old','p','anthropic/x','2020-01-01T00:00:00Z','2020-01-01T00:00:00Z')"

// TestSQLiteDeletedAtColumnMigration verifies a database created before the
// agents.deleted_at column existed gains it on reopen, and that the legacy
// operator reads back as an operator that is not deleted.
func TestSQLiteDeletedAtColumnMigration(t *testing.T) {
	db := openLegacySQLite(t, agentsTableNoSoftDelete, legacyOperator)
	ctx := context.Background()

	got, err := db.GetOperator(ctx, "old")
	if err != nil {
		t.Fatalf("get after migration: %v", err)
	}
	if got.ID != "old" || got.Name != "Old" {
		t.Fatalf("legacy operator = %+v, want id old", got)
	}
	// The added column has no default, so the legacy row reads back as not
	// deleted rather than as a missing column.
	if got.DeletedAt != nil {
		t.Fatalf("legacy operator deleted_at = %v, want none", got.DeletedAt)
	}
	if got.Deleted() {
		t.Fatal("legacy operator reported as deleted before any delete")
	}

	// The added column is writable too: a soft delete through the store sticks.
	if err := db.DeleteOperator(ctx, "old"); err != nil {
		t.Fatalf("delete operator: %v", err)
	}
	again, err := db.GetOperator(ctx, "old")
	if err != nil {
		t.Fatalf("get after soft delete: %v", err)
	}
	if again.DeletedAt == nil {
		t.Fatal("deleted_at not persisted on soft delete")
	}
	// And the deleted operator is hidden from the list, as usual.
	live, err := db.ListOperators(ctx, perchline.ListOpts{})
	if err != nil {
		t.Fatalf("list operators: %v", err)
	}
	if len(live) != 0 {
		t.Fatalf("list operators = %+v, want none (the only operator is deleted)", live)
	}
}

// TestSQLiteDelegateTargetsColumnMigration verifies a database created before the
// agents.delegate_targets column existed gains it on reopen, with the declaration
// the schema uses (NOT NULL DEFAULT '[]'), so both the legacy row and new writes
// round-trip.
func TestSQLiteDelegateTargetsColumnMigration(t *testing.T) {
	db := openLegacySQLite(t, agentsTableNoDelegateTargets, legacyOperator)
	ctx := context.Background()

	got, err := db.GetOperator(ctx, "old")
	if err != nil {
		t.Fatalf("get after migration: %v", err)
	}
	// The added column defaults to the empty list, so the legacy operator has no
	// delegation targets rather than a missing column.
	if len(got.DelegateTargets) != 0 {
		t.Fatalf("legacy delegate targets = %+v, want none", got.DelegateTargets)
	}

	// The added column is writable: a create carries the whitelist and reads back.
	if err := db.CreateOperator(ctx, &perchline.Operator{
		ID: "new", Name: "New", Prompt: "p", Model: "anthropic/x",
		MaxRuntime: "30s", MaxRounds: 5, Enabled: true, Source: perchline.SourceAPI,
		DelegateTargets: []string{"builder", "cocnut-product-operator"},
	}); err != nil {
		t.Fatalf("create operator: %v", err)
	}
	created, err := db.GetOperator(ctx, "new")
	if err != nil {
		t.Fatalf("get created operator: %v", err)
	}
	if len(created.DelegateTargets) != 2 || created.DelegateTargets[0] != "builder" || created.DelegateTargets[1] != "cocnut-product-operator" {
		t.Fatalf("delegate targets = %+v, want the two declared targets", created.DelegateTargets)
	}
}

// TestSQLiteContainerIDColumnMigration verifies a database created before the
// runs.container_id column existed gains it on reopen, and that the container id
// then round-trips through the store.
func TestSQLiteContainerIDColumnMigration(t *testing.T) {
	db := openLegacySQLite(t, agentsTable, legacyOperator, runsTableNoContainerID,
		`INSERT INTO runs (id,agent_id,trigger,input,status) VALUES('r1','old','http','','ok')`)
	ctx := context.Background()

	got, err := db.GetRun(ctx, "r1")
	if err != nil {
		t.Fatalf("get after migration: %v", err)
	}
	// The added column defaults to the empty string, so the legacy run has no
	// container id rather than a missing column.
	if got.ID != "r1" || got.ContainerID != "" {
		t.Fatalf("legacy run = %+v, want id r1 with no container id", got)
	}

	// The added column is writable: the container id set through the store sticks.
	if err := db.SetContainerID(ctx, "r1", "cid-1"); err != nil {
		t.Fatalf("set container id: %v", err)
	}
	again, err := db.GetRun(ctx, "r1")
	if err != nil {
		t.Fatalf("get after set container id: %v", err)
	}
	if again.ContainerID != "cid-1" {
		t.Fatalf("container id = %q, want cid-1", again.ContainerID)
	}
	// And the filtered list sees the run, as usual.
	withContainer, err := db.ListRuns(ctx, perchline.RunQuery{HasContainerID: true})
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	if len(withContainer) != 1 || withContainer[0].ID != "r1" {
		t.Fatalf("list runs with container id = %+v, want only r1", withContainer)
	}
}

// TestSQLiteRunEventsCreatedAtColumnMigration verifies a database created before
// the run_events.created_at column existed gains it on reopen, and that the
// column then round-trips: the legacy row reads back with no timestamp and a new
// event is stamped on write.
func TestSQLiteRunEventsCreatedAtColumnMigration(t *testing.T) {
	db := openLegacySQLite(t, agentsTable, runsTable, legacyOperator,
		`INSERT INTO runs (id,agent_id,trigger,input,status) VALUES('r1','old','http','','ok')`,
		runEventsTableNoCreatedAt,
		`INSERT INTO run_events (run_id,seq,type,data) VALUES('r1',1,'text','{"x":1}')`)
	ctx := context.Background()

	events, err := db.ListEvents(ctx, "r1", 0)
	if err != nil {
		t.Fatalf("list events after migration: %v", err)
	}
	if len(events) != 1 || events[0].Seq != 1 || events[0].Type != "text" {
		t.Fatalf("legacy events = %+v, want one text event at seq 1", events)
	}
	// The added column has no default, so the legacy row reads back with no
	// timestamp rather than as a missing column.
	if events[0].CreatedAt != nil {
		t.Fatalf("legacy event created_at = %v, want none", events[0].CreatedAt)
	}

	// The added column is writable: an appended event is stamped on the write.
	if err := db.AppendEvent(ctx, &perchline.RunEvent{RunID: "r1", Type: "complete", Data: `{"x":2}`}); err != nil {
		t.Fatalf("append event: %v", err)
	}
	events, err = db.ListEvents(ctx, "r1", 0)
	if err != nil {
		t.Fatalf("list events after append: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("events = %+v, want the legacy event plus the appended one", events)
	}
	if events[1].Seq != 2 || events[1].Type != "complete" {
		t.Fatalf("appended event = %+v, want a complete event at seq 2", events[1])
	}
	if events[1].CreatedAt == nil {
		t.Fatal("appended event has no created_at")
	}
}
