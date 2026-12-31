package perchline_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
	"github.com/schoollabsio/perchline/store"
)

func newLineConfigServer(t *testing.T, yaml string) (*perchline.Server, *store.Memory, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	st := store.NewMemory()
	srv, err := perchline.New(perchline.Options{DataDir: dir, Store: st, ConfigPath: path})
	if err != nil {
		t.Fatal(err)
	}
	return srv, st, dir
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
	}{
		{
			name: "unknown parent",
			yaml: "lines:\n  - id: child\n    parent_line_id: missing\nagents: []\n",
		},
		{
			name: "cycle",
			yaml: "lines:\n  - id: a\n    parent_line_id: b\n  - id: b\n    parent_line_id: a\nagents: []\n",
		},
		{
			name: "unknown member",
			yaml: "agents:\n  - id: worker\n    prompt: p\n    model: anthropic/claude-sonnet-4-6\n    line_id: missing\n",
		},
		{
			name: "unknown lead",
			yaml: "lines:\n  - id: line\n    lead_operator_id: missing\nagents: []\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, st, _ := newLineConfigServer(t, tt.yaml)
			if _, err := srv.InitFromConfig(context.Background()); err == nil {
				t.Fatal("expected invalid config to fail")
			} else if !strings.Contains(err.Error(), "line") && !strings.Contains(err.Error(), "operator") {
				t.Fatalf("unexpected error: %v", err)
			}
			lines, err := st.ListLines(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			operators, err := st.ListOperators(context.Background(), perchline.ListOpts{})
			if err != nil {
				t.Fatal(err)
			}
			if len(lines) != 0 || len(operators) != 0 {
				t.Fatalf("invalid config partially seeded: lines=%d operators=%d", len(lines), len(operators))
			}
		})
	}
}

func TestInitFromConfigRestoresSoftDeletedLine(t *testing.T) {
	yaml := "lines:\n  - id: root\n    name: Root\n    output: finished work\nagents: []\n"
	srv, st, _ := newLineConfigServer(t, yaml)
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

	// Re-applying the original config must succeed: the stale soft-deleted row
	// is restored from the config definition instead of blocking startup.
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
}
