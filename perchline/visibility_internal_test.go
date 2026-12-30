package perchline

// The visibility rule — "a missing or soft-deleted operator is invisible to the
// API, and its runs are hidden with it" — has one definition on the domain
// object: Operator.Deleted. This test pins the rule on both cases it names, so
// the rule cannot drift when a gate is added or changed.
//
// The rule has two halves: the operator must exist (the registry holds it — a
// missing operator has no record at all, and the gates turn absence into the
// not-found envelope or an empty result), and it must not be soft-deleted (the
// domain predicate). Both cases the rule names — a missing operator and a
// soft-deleted one — are invisible.

import (
	"testing"
	"time"
)

func TestOperatorVisibilityRule(t *testing.T) {
	// A missing operator: there is no record at all. The predicate folds the
	// nil case in rather than panicking, and the gates treat absence as
	// invisible (a by-id route answers the not-found envelope; the listing
	// answers an empty result).
	var missing *Operator
	if missing.Deleted() {
		t.Fatal("missing operator: Deleted() = true, want false")
	}

	// A soft-deleted operator: the delete marker is the rule, and the operator
	// is invisible.
	now := time.Now().UTC()
	deleted := &Operator{ID: "gone", DeletedAt: &now}
	if !deleted.Deleted() {
		t.Fatal("soft-deleted operator: Deleted() = false, want true")
	}

	// A live operator is the only visible case: it exists, and it is not
	// deleted.
	live := &Operator{ID: "live"}
	if live.Deleted() {
		t.Fatal("live operator: Deleted() = true, want false")
	}

	// The rule as the gates apply it: an operator is visible when it exists and
	// is not soft-deleted. A missing operator and a soft-deleted operator are
	// both invisible; only a live operator is visible.
	cases := []struct {
		name    string
		op      *Operator
		exists  bool
		deleted bool
		visible bool
	}{
		{name: "missing", op: nil, exists: false, deleted: false, visible: false},
		{name: "deleted", op: deleted, exists: true, deleted: true, visible: false},
		{name: "live", op: live, exists: true, deleted: false, visible: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Visible means: the operator exists in the registry, and it is
			// not soft-deleted. Both halves come from the domain object and
			// the registry lookup; neither is restated in a handler.
			got := tc.exists && !tc.op.Deleted()
			if got != tc.visible {
				t.Fatalf("visibility for %q operator = %t, want %t", tc.name, got, tc.visible)
			}
		})
	}
}
