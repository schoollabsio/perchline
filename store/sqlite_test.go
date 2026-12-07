package store_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/schoollabsio/atc/atc"
	"github.com/schoollabsio/atc/store"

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

// TestSQLiteAgentRoundTrip exercises the SQLite agents path. It is the
// regression guard for the 16-column vs 15-placeholder INSERT bug, which
// only surfaced through the real store (the memory store never hit it).
func TestSQLiteAgentRoundTrip(t *testing.T) {
	db := openSQLiteTemp(t)
	defer db.Close()
	ctx := context.Background()

	a := &atc.Agent{
		ID:         "digest",
		Name:       "Digest",
		Prompt:     "Summarize the inbox",
		Model:      "anthropic/claude-sonnet-4-6",
		MaxRuntime: "30s",
		MaxRounds:  5,
		Enabled:    true,
		Source:     atc.SourceYAML,
	}
	if err := db.CreateAgent(ctx, a); err != nil {
		t.Fatalf("create agent: %v", err)
	}

	got, err := db.GetAgent(ctx, "digest")
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}
	if got.ID != "digest" || got.Name != "Digest" || !got.Enabled || got.MaxRounds != 5 {
		t.Fatalf("round-trip mismatch: %+v", got)
	}

	// Update (INSERT OR REPLACE path).
	got.Enabled = false
	got.Description = "Inbox summarizer"
	if err := db.UpdateAgent(ctx, got); err != nil {
		t.Fatalf("update agent: %v", err)
	}
	again, err := db.GetAgent(ctx, "digest")
	if err != nil {
		t.Fatalf("get after update: %v", err)
	}
	if again.Enabled {
		t.Fatalf("agent should be disabled after update")
	}
	if again.Description != "Inbox summarizer" {
		t.Fatalf("description not persisted: %q", again.Description)
	}

	// List.
	list, err := db.ListAgents(ctx, atc.ListOpts{})
	if err != nil {
		t.Fatalf("list agents: %v", err)
	}
	if len(list) != 1 || list[0].ID != "digest" {
		t.Fatalf("list agents = %+v", list)
	}
}

// TestSQLiteRunAndEvents exercises the SQLite runs + events path.
func TestSQLiteRunAndEvents(t *testing.T) {
	db := openSQLiteTemp(t)
	defer db.Close()
	ctx := context.Background()

	a := &atc.Agent{ID: "a", Name: "A", Prompt: "p", Model: "m", Enabled: true, Source: atc.SourceAPI}
	if err := db.CreateAgent(ctx, a); err != nil {
		t.Fatal(err)
	}
	r := &atc.Run{ID: "r1", AgentID: "a", Trigger: "http", Status: atc.StatusRunning}
	if err := db.InsertRun(ctx, r); err != nil {
		t.Fatalf("insert run: %v", err)
	}
	r.Status = atc.StatusOK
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
	if got.Status != atc.StatusOK || got.Output != "# Email Digest" || got.TokensIn != 240 {
		t.Fatalf("run round-trip mismatch: %+v", got)
	}

	for _, typ := range []string{"text", "complete"} {
		e := &atc.RunEvent{RunID: "r1", Type: typ, Data: `{"x":1}`}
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
}

// TestSQLiteAgentProviderRoundTrip verifies the explicit provider field is
// persisted and read back (create + update paths).
func TestSQLiteAgentProviderRoundTrip(t *testing.T) {
	db := openSQLiteTemp(t)
	defer db.Close()
	ctx := context.Background()

	a := &atc.Agent{
		ID: "gpt", Name: "GPT", Prompt: "p", Model: "openai/gpt-4o",
		Provider: "openai", Enabled: true, Source: atc.SourceAPI,
	}
	if err := db.CreateAgent(ctx, a); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := db.GetAgent(ctx, "gpt")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Provider != "openai" {
		t.Fatalf("provider = %q, want openai", got.Provider)
	}

	// Update path (INSERT OR REPLACE) preserves provider.
	got.Provider = "anthropic"
	if err := db.UpdateAgent(ctx, got); err != nil {
		t.Fatalf("update: %v", err)
	}
	again, err := db.GetAgent(ctx, "gpt")
	if err != nil {
		t.Fatalf("get after update: %v", err)
	}
	if again.Provider != "anthropic" {
		t.Fatalf("provider not preserved on update: %q", again.Provider)
	}
}

// TestSQLiteProviderColumnMigration verifies that a database created before the
// provider column existed is migrated (ALTER TABLE ADD COLUMN) on open, and the
// legacy agent still reads back.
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
	got, err := db.GetAgent(ctx, "old")
	if err != nil {
		t.Fatalf("get after migration: %v", err)
	}
	if got.Provider != "" {
		t.Fatalf("legacy agent provider = %q, want empty", got.Provider)
	}
}
