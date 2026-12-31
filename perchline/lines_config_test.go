package perchline_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

// writeLineConfig writes yaml as the config file the server reads at boot.
func writeLineConfig(t *testing.T, dir, yaml string) {
	t.Helper()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
}

// newLineConfigServerWith returns a server over the given store, reading the
// config from <dir>/config.yaml.
func newLineConfigServerWith(t *testing.T, st perchline.Store, dir, yaml string) *perchline.Server {
	t.Helper()
	writeLineConfig(t, dir, yaml)
	srv, err := perchline.New(perchline.Options{DataDir: dir, Store: st, ConfigPath: filepath.Join(dir, "config.yaml")})
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

// configStoreImpls are the store implementations a config-init assertion runs
// against. Both must reject and seed identically, so every init test walks the
// list rather than trusting one implementation to represent the other.
var configStoreImpls = []struct {
	name string
	open func(t *testing.T, dir string) perchline.Store
}{
	{
		name: "memory",
		open: func(t *testing.T, dir string) perchline.Store { return store.NewMemory() },
	},
	{
		name: "sqlite",
		open: func(t *testing.T, dir string) perchline.Store { return newSQLiteConfigStore(t, dir) },
	},
}

// assertNoStoredRows fails when the store still holds any of the ids the
// rejected config declared. The listings only return active records, so they
// miss a row hidden by soft deletion; the by-id lookups see every stored
// record and close that hole.
func assertNoStoredRows(t *testing.T, st perchline.Store, ids []string) {
	t.Helper()
	ctx := context.Background()
	if lines, err := st.ListLines(ctx); err != nil {
		t.Fatalf("list lines: %v", err)
	} else if len(lines) != 0 {
		t.Fatalf("store holds %d active line(s) after rejection: %+v", len(lines), lines)
	}
	if operators, err := st.ListOperators(ctx, perchline.ListOpts{}); err != nil {
		t.Fatalf("list operators: %v", err)
	} else if len(operators) != 0 {
		t.Fatalf("store holds %d active operator(s) after rejection: %+v", len(operators), operators)
	}
	// GetLine and GetOperator return soft-deleted records, so this also catches a
	// row the listings above cannot see.
	for _, id := range ids {
		if line, err := st.GetLine(ctx, id); err == nil {
			t.Fatalf("store still holds line %q after rejection: %+v", id, line)
		} else if !errors.Is(err, perchline.ErrLineNotFound) {
			t.Fatalf("get line %q: %v", id, err)
		}
		if op, err := st.GetOperator(ctx, id); err == nil {
			t.Fatalf("store still holds operator %q after rejection: %+v", id, op)
		} else if !errors.Is(err, perchline.ErrOperatorNotFound) {
			t.Fatalf("get operator %q: %v", id, err)
		}
	}
}

func newLineConfigServer(t *testing.T, yaml string) (*perchline.Server, *store.Memory, string) {
	t.Helper()
	dir := t.TempDir()
	st := store.NewMemory()
	return newLineConfigServerWith(t, st, dir, yaml), st, dir
}

func TestInitFromConfigSeedsLinesAndSnapshot(t *testing.T) {
	srv, st, dir := newLineConfigServer(t, `lines:
  - id: root
    name: Root
    output: finished work
  - id: child
    parent_line_id: root
    lead_operator_id: worker
agents:
  - id: worker
    name: Worker
    prompt: do work
    model: anthropic/claude-sonnet-4-6
    line_id: child
    enabled: true
    permissions: {}
`)
	res, err := srv.InitFromConfig(context.Background())
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	if res.SeededL != 2 || res.Seeded != 1 {
		t.Fatalf("seed counts = %+v, want 2 lines and 1 operator", res)
	}
	child, err := st.GetLine(context.Background(), "child")
	if err != nil {
		t.Fatal(err)
	}
	if child.ParentLineID == nil || *child.ParentLineID != "root" || child.LeadOperatorID != "worker" {
		t.Fatalf("child = %+v", child)
	}
	operator, err := st.GetOperator(context.Background(), "worker")
	if err != nil {
		t.Fatal(err)
	}
	if operator.LineID != "child" {
		t.Fatalf("operator line = %q, want child", operator.LineID)
	}
	if _, err := srv.SyncOperatorsFile(context.Background()); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	snapshotPath := filepath.Join(dir, "agents.yaml")
	snapshot, err := perchline.LoadConfig(snapshotPath)
	if err != nil {
		t.Fatalf("load snapshot: %v", err)
	}
	if len(snapshot.Lines) != 2 {
		t.Fatalf("snapshot lines = %d, want 2", len(snapshot.Lines))
	}
	if len(snapshot.Operators) != 1 || strings.TrimSpace(snapshot.Operators[0].LineID) != "child" {
		t.Fatalf("snapshot operators = %+v", snapshot.Operators)
	}
}

func TestInitFromConfigRejectsInvalidLineGraphBeforeSeeding(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		// ids are the Line and operator ids the config declares. A rejection must
		// leave every one of them absent from the store.
		ids []string
	}{
		{
			name: "unknown parent",
			ids:  []string{"child"},
			yaml: "lines:\n  - id: child\n    parent_line_id: missing\nagents: []\n",
		},
		{
			name: "cycle",
			ids:  []string{"a", "b"},
			yaml: "lines:\n  - id: a\n    parent_line_id: b\n  - id: b\n    parent_line_id: a\nagents: []\n",
		},
		{
			name: "unknown member",
			ids:  []string{"worker"},
			yaml: "agents:\n  - id: worker\n    prompt: p\n    model: anthropic/claude-sonnet-4-6\n    line_id: missing\n",
		},
		{
			name: "unknown lead",
			ids:  []string{"line"},
			yaml: "lines:\n  - id: line\n    lead_operator_id: missing\nagents: []\n",
		},
		{
			// An id with a slash is stored but can never be routed: GET
			// /v2/lines/a%2Fb addresses nothing. Rejecting it in the preflight
			// keeps the unroutable row out of the store entirely.
			name: "slash in line id",
			ids:  []string{"a/b"},
			yaml: "lines:\n  - id: a/b\n    name: Bad\nagents: []\n",
		},
		{
			name: "trailing slash in line id",
			ids:  []string{"child/"},
			yaml: "lines:\n  - id: child/\n    name: Bad\nagents: []\n",
		},
		{
			name: "slash in operator line_id",
			ids:  []string{"root", "worker"},
			yaml: "lines:\n  - id: root\n    name: Root\nagents:\n  - id: worker\n    prompt: p\n    model: anthropic/claude-sonnet-4-6\n    line_id: a/b\n",
		},
		{
			// The same rule the API enforces applies to the YAML path, on both
			// resources: an id with a slash is stored but can never be routed, so
			// GET /v2/operators/a%2Fb would address nothing. Rejecting it in the
			// preflight keeps the unroutable row out of the store entirely.
			name: "slash in operator id",
			ids:  []string{"a/b"},
			yaml: "agents:\n  - id: a/b\n    name: Bad\n    prompt: p\n    model: anthropic/claude-sonnet-4-6\n    permissions: {}\n",
		},
		{
			name: "trailing slash in operator id",
			ids:  []string{"worker/"},
			yaml: "agents:\n  - id: worker/\n    name: Bad\n    prompt: p\n    model: anthropic/claude-sonnet-4-6\n    permissions: {}\n",
		},
		{
			// An operator id is routed like a Line id, so an empty one is rejected
			// by the same rule, before any store write.
			name: "empty operator id",
			ids:  []string{""},
			yaml: "agents:\n  - id: \"\"\n    name: Bad\n    prompt: p\n    model: anthropic/claude-sonnet-4-6\n    permissions: {}\n",
		},
		{
			// Two entries declaring the same operator id must not silently
			// overwrite: the second would otherwise clobber the first and report
			// success. The preflight rejects the duplicate before any store write,
			// so nothing is seeded.
			name: "duplicate operator id",
			ids:  []string{"same"},
			yaml: "agents:\n  - id: same\n    name: First\n    prompt: do work\n    model: anthropic/claude-sonnet-4-6\n    permissions: {}\n  - id: same\n    name: Second\n    prompt: more work\n    model: anthropic/claude-sonnet-4-6\n    permissions: {}\n",
		},
		{
			// The same rule applies to Line ids: a duplicate declaration is a
			// rejection, not a silent overwrite.
			name: "duplicate line id",
			ids:  []string{"root"},
			yaml: "lines:\n  - id: root\n    name: First\n  - id: root\n    name: Second\nagents: []\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Both store implementations must reject the same config the same
			// way and leave the same empty store behind.
			for _, impl := range configStoreImpls {
				t.Run(impl.name, func(t *testing.T) {
					dir := t.TempDir()
					st := impl.open(t, dir)
					writeLineConfig(t, dir, tt.yaml)
					srv, err := perchline.New(perchline.Options{DataDir: dir, Store: st, ConfigPath: filepath.Join(dir, "config.yaml")})
					if err != nil {
						t.Fatal(err)
					}
					if _, err := srv.InitFromConfig(context.Background()); err == nil {
						t.Fatal("expected invalid config to fail")
					} else if !strings.Contains(err.Error(), "line") && !strings.Contains(err.Error(), "operator") {
						t.Fatalf("unexpected error: %v", err)
					}
					assertNoStoredRows(t, st, tt.ids)

					// A rejection must leave no row behind: the store is still
					// uninitialized, so the next boot applies the file instead of
					// skipping it because a partial write from the rejected config is
					// already there.
					writeLineConfig(t, dir, "lines:\n  - id: root\n    name: Root\nagents: []\n")
					if _, err := srv.InitFromConfig(context.Background()); err != nil {
						t.Fatalf("re-init after rejection: %v", err)
					}
					lines, err := st.ListLines(context.Background())
					if err != nil {
						t.Fatal(err)
					}
					if len(lines) != 1 || lines[0].ID != "root" {
						t.Fatalf("lines after re-init = %+v, want only root", lines)
					}
				})
			}
		})
	}
}

// TestInitFromConfigRestoresSoftDeletedLine covers the delete-last-Line
// scenario the review flagged: ListLines hides the soft-deleted row, so the
// init guard sees an empty store and a plain re-create of the same id would
// conflict. The seed loop must restore the stale row from the config definition
// instead of failing startup, on every store implementation.
func TestInitFromConfigRestoresSoftDeletedLine(t *testing.T) {
	tests := []struct {
		name string
		open func(t *testing.T, dir string) perchline.Store
	}{
		{
			name: "memory",
			open: func(t *testing.T, dir string) perchline.Store { return store.NewMemory() },
		},
		{
			name: "sqlite",
			open: func(t *testing.T, dir string) perchline.Store { return newSQLiteConfigStore(t, dir) },
		},
	}
	yaml := "lines:\n  - id: root\n    name: Root\n    output: finished work\nagents: []\n"
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			st := tt.open(t, dir)
			srv := newLineConfigServerWith(t, st, dir, yaml)
			res, err := srv.InitFromConfig(context.Background())
			if err != nil {
				t.Fatalf("first init: %v", err)
			}
			if res.SeededL != 1 {
				t.Fatalf("first init seeded = %+v, want 1 line", res)
			}
			// Soft-delete the only line. The row still holds the id, so a plain
			// re-create on the next startup would conflict.
			if err := st.DeleteLine(context.Background(), "root"); err != nil {
				t.Fatalf("delete line: %v", err)
			}
			active, err := st.ListLines(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(active) != 0 {
				t.Fatalf("active lines after delete = %+v, want none", active)
			}

			// Re-applying the original config must succeed: the stale
			// soft-deleted row is restored from the config definition
			// instead of blocking startup.
			res, err = srv.InitFromConfig(context.Background())
			if err != nil {
				t.Fatalf("second init: %v", err)
			}
			if res.SeededL != 1 {
				t.Fatalf("second init seeded = %+v, want 1 line", res)
			}
			restored, err := st.GetLine(context.Background(), "root")
			if err != nil {
				t.Fatal(err)
			}
			if restored.Deleted() {
				t.Fatalf("restored line is still deleted: %+v", restored)
			}
			if restored.Name != "Root" || restored.Output != "finished work" {
				t.Fatalf("restored line fields = %+v", restored)
			}
			active, err = st.ListLines(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(active) != 1 || active[0].ID != "root" {
				t.Fatalf("active lines after restore = %+v, want root", active)
			}
		})
	}
}

// newSQLiteConfigStore returns a fresh store over a throwaway file in dir, so
// the same config-init assertions run against the durable store as against the
// in-memory one.
func newSQLiteConfigStore(t *testing.T, dir string) perchline.Store {
	t.Helper()
	st, err := store.OpenSQLite(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// TestInitFromConfigRestoresSoftDeletedOperator covers the operator side of the
// stale-row rule: a soft-deleted operator row still holds its id, so the plain
// re-create on a later boot would return operator_conflict. The seed loop must
// restore the row from the config definition, exactly as it does for Lines,
// rather than fail startup and leave a half-seeded store that makes the next
// boot skip the file.
func TestInitFromConfigRestoresSoftDeletedOperator(t *testing.T) {
	tests := []struct {
		name string
		open func(t *testing.T, dir string) perchline.Store
	}{
		{
			name: "memory",
			open: func(t *testing.T, dir string) perchline.Store { return store.NewMemory() },
		},
		{
			name: "sqlite",
			open: func(t *testing.T, dir string) perchline.Store { return newSQLiteConfigStore(t, dir) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			st := tt.open(t, dir)
			// Boot 1: an operator and no Line.
			boot1 := "agents:\n  - id: worker\n    name: Worker\n    prompt: do work\n    model: anthropic/claude-sonnet-4-6\n    permissions: {}\n"
			srv := newLineConfigServerWith(t, st, dir, boot1)
			if res, err := srv.InitFromConfig(context.Background()); err != nil {
				t.Fatalf("first init: %v", err)
			} else if res.Seeded != 1 {
				t.Fatalf("first init seeded = %+v, want 1 operator", res)
			}

			// Soft-delete the only operator row. The row still holds the id, so a
			// plain re-create would conflict.
			if err := st.DeleteOperator(context.Background(), "worker"); err != nil {
				t.Fatalf("delete operator: %v", err)
			}
			active, err := st.ListOperators(context.Background(), perchline.ListOpts{})
			if err != nil {
				t.Fatal(err)
			}
			if len(active) != 0 {
				t.Fatalf("active operators after delete = %+v, want none", active)
			}

			// Boot 2: the same id, now declared alongside a Line and with different
			// fields. The stale row is restored from the config definition instead
			// of blocking startup.
			writeLineConfig(t, dir, "lines:\n  - id: root\n    name: Root\n    output: finished work\nagents:\n  - id: worker\n    name: Renamed\n    prompt: new prompt\n    model: anthropic/claude-sonnet-4-6\n    line_id: root\n    permissions: {}\n")
			res, err := srv.InitFromConfig(context.Background())
			if err != nil {
				t.Fatalf("second init: %v", err)
			}
			if res.Seeded != 1 || res.SeededL != 1 {
				t.Fatalf("second init seeded = %+v, want 1 operator and 1 line", res)
			}
			restored, err := st.GetOperator(context.Background(), "worker")
			if err != nil {
				t.Fatal(err)
			}
			if restored.Deleted() {
				t.Fatalf("restored operator is still deleted: %+v", restored)
			}
			if restored.Name != "Renamed" || restored.Prompt != "new prompt" || restored.LineID != "root" {
				t.Fatalf("restored operator fields = %+v", restored)
			}
			active, err = st.ListOperators(context.Background(), perchline.ListOpts{})
			if err != nil {
				t.Fatal(err)
			}
			if len(active) != 1 || active[0].ID != "worker" {
				t.Fatalf("active operators after restore = %+v, want worker", active)
			}
			line, err := st.GetLine(context.Background(), "root")
			if err != nil {
				t.Fatal(err)
			}
			if line.Deleted() || line.LeadOperatorID != "" {
				t.Fatalf("restored line = %+v", line)
			}
		})
	}
}
