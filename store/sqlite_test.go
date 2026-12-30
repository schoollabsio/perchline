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

// TestSQLiteResolveSecretErrorContract pins the Store error contract for
// ResolveSecret: true absence travels in the bool and never in the error,
// while any other query failure (a closed database, a canceled context) is a
// genuine infrastructure failure and propagates as an ordinary error — the
// old behavior collapsed both into ("", false), reporting a broken store as
// an absent secret.
func TestSQLiteResolveSecretErrorContract(t *testing.T) {
	db := openSQLiteTemp(t)
	defer db.Close()
	ctx := context.Background()

	// A truly absent name is absence, never an error.
	if v, ok, err := db.ResolveSecret(ctx, "MISSING_TOKEN"); err != nil || ok || v != "" {
		t.Fatalf("ResolveSecret on unknown name = (%q, %t, %v), want (\"\", false, nil)", v, ok, err)
	}

	// A stored value resolves with no error.
	if err := db.SetSecret(ctx, "PIN_TOKEN", "pin-value"); err != nil {
		t.Fatalf("set secret: %v", err)
	}
	if v, ok, err := db.ResolveSecret(ctx, "PIN_TOKEN"); err != nil || !ok || v != "pin-value" {
		t.Fatalf("ResolveSecret = (%q, %t, %v), want (pin-value, true, nil)", v, ok, err)
	}
}

// TestSQLiteResolveSecretInfrastructureFailure: when the query itself fails —
// a closed database, or a context that is already canceled — ResolveSecret must
// propagate the ordinary error, never disguise the failure as absence.
func TestSQLiteResolveSecretInfrastructureFailure(t *testing.T) {
	db := openSQLiteTemp(t)
	ctx := context.Background()

	// A canceled context is an infrastructure failure, not an absent secret.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if v, ok, err := db.ResolveSecret(canceled, "MISSING_TOKEN"); err == nil {
		t.Fatalf("ResolveSecret on a canceled context = (%q, %t, nil), want an error", v, ok)
	} else if ok || v != "" {
		t.Fatalf("ResolveSecret on a canceled context returned a value: (%q, %t), want absence to travel with err=nil", v, ok)
	}

	// A closed database is an infrastructure failure too.
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if v, ok, err := db.ResolveSecret(ctx, "MISSING_TOKEN"); err == nil {
		t.Fatalf("ResolveSecret on a closed database = (%q, %t, nil), want an error", v, ok)
	} else if ok || v != "" {
		t.Fatalf("ResolveSecret on a closed database returned a value: (%q, %t)", v, ok)
	}
}
