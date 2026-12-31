package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/schoollabsio/perchline/perchline"
)

func TestStoreConformanceLineCRUDAndMembership(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			line := &perchline.Line{ID: "line-a", Name: "A", Output: "a result"}
			if err := st.CreateLine(ctx, line); err != nil {
				t.Fatalf("create line: %v", err)
			}
			if err := st.CreateLine(ctx, &perchline.Line{ID: "line-a"}); !errors.Is(err, perchline.ErrLineConflict) {
				t.Fatalf("duplicate line error = %v, want ErrLineConflict", err)
			}
			if err := st.UpdateLine(ctx, &perchline.Line{ID: "missing"}); !errors.Is(err, perchline.ErrLineNotFound) {
				t.Fatalf("missing update error = %v, want ErrLineNotFound", err)
			}
			if _, err := st.GetLine(ctx, "missing"); !errors.Is(err, perchline.ErrLineNotFound) {
				t.Fatalf("missing get error = %v, want ErrLineNotFound", err)
			}

			operator := newTestOperator("member")
			operator.LineID = line.ID
			if err := st.CreateOperator(ctx, operator); err != nil {
				t.Fatalf("create member: %v", err)
			}
			gotOperator, err := st.GetOperator(ctx, operator.ID)
			if err != nil {
				t.Fatalf("get member: %v", err)
			}
			if gotOperator.LineID != "line-a" {
				t.Fatalf("member line_id = %q, want line-a", gotOperator.LineID)
			}

			line.Name = "renamed"
			if err := st.UpdateLine(ctx, line); err != nil {
				t.Fatalf("update line: %v", err)
			}
			got, err := st.GetLine(ctx, line.ID)
			if err != nil {
				t.Fatalf("get line: %v", err)
			}
			if got.Name != "renamed" || got.Output != "a result" {
				t.Fatalf("updated line = %+v", got)
			}
		})
	}
}

func TestStoreConformanceLineSoftDeleteRepairsGraph(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()

			top := &perchline.Line{ID: "top"}
			root := &perchline.Line{ID: "root"}
			topID := top.ID
			root.ParentLineID = &topID
			child := &perchline.Line{ID: "child"}
			parent := "root"
			child.ParentLineID = &parent
			grandchild := &perchline.Line{ID: "grandchild"}
			childID := child.ID
			grandchild.ParentLineID = &childID
			for _, line := range []*perchline.Line{top, root, child, grandchild} {
				if err := st.CreateLine(ctx, line); err != nil {
					t.Fatalf("create %s: %v", line.ID, err)
				}
			}
			operator := newTestOperator("member")
			operator.LineID = root.ID
			if err := st.CreateOperator(ctx, operator); err != nil {
				t.Fatalf("create member: %v", err)
			}

			if err := st.DeleteLine(ctx, root.ID); err != nil {
				t.Fatalf("delete root: %v", err)
			}
			if err := st.DeleteLine(ctx, root.ID); !errors.Is(err, perchline.ErrLineNotFound) {
				t.Fatalf("second delete error = %v, want ErrLineNotFound", err)
			}
			deleted, err := st.GetLine(ctx, root.ID)
			if err != nil || !deleted.Deleted() {
				t.Fatalf("deleted line = %+v, err=%v", deleted, err)
			}
			lines, err := st.ListLines(ctx)
			if err != nil {
				t.Fatalf("list active lines: %v", err)
			}
			if len(lines) != 3 {
				t.Fatalf("active lines = %d, want 3", len(lines))
			}
			gotOperator, err := st.GetOperator(ctx, operator.ID)
			if err != nil {
				t.Fatalf("get member: %v", err)
			}
			if gotOperator.LineID != "" {
				t.Fatalf("member remained attached to deleted line: %q", gotOperator.LineID)
			}
			gotChild, err := st.GetLine(ctx, child.ID)
			if err != nil {
				t.Fatalf("get promoted child: %v", err)
			}
			if gotChild.ParentLineID == nil || *gotChild.ParentLineID != top.ID {
				t.Fatalf("promoted child parent = %v, want %q", gotChild.ParentLineID, top.ID)
			}
			gotGrandchild, err := st.GetLine(ctx, grandchild.ID)
			if err != nil {
				t.Fatalf("get grandchild: %v", err)
			}
			if gotGrandchild.ParentLineID == nil || *gotGrandchild.ParentLineID != child.ID {
				t.Fatalf("grandchild parent changed unexpectedly: %v", gotGrandchild.ParentLineID)
			}
		})
	}
}

func TestStoreConformanceDeletingOperatorClearsLineLead(t *testing.T) {
	for _, impl := range conformanceStores(t) {
		t.Run(impl.name, func(t *testing.T) {
			st, done := impl.open(t)
			defer done()
			ctx := context.Background()
			if err := st.CreateOperator(ctx, newTestOperator("lead")); err != nil {
				t.Fatal(err)
			}
			if err := st.CreateLine(ctx, &perchline.Line{ID: "line", LeadOperatorID: "lead"}); err != nil {
				t.Fatal(err)
			}
			if err := st.DeleteOperator(ctx, "lead"); err != nil {
				t.Fatal(err)
			}
			line, err := st.GetLine(ctx, "line")
			if err != nil {
				t.Fatal(err)
			}
			if line.LeadOperatorID != "" {
				t.Fatalf("lead after operator deletion = %q, want empty", line.LeadOperatorID)
			}
		})
	}
}
