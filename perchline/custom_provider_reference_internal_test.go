package perchline

import (
	"reflect"
	"testing"
)

// opFixture builds an Operator with just the fields the reference rule reads.
func opFixture(id, provider, model string) *Operator {
	return &Operator{ID: id, Provider: provider, Model: model}
}

// TestOperatorsReferencingSorted asserts the rule's ordering guarantee: matching
// ids come back sorted ascending, regardless of the input order, and the rule
// does not depend on the store having sorted anything.
func TestOperatorsReferencingSorted(t *testing.T) {
	// Deliberately unsorted input, and a non-matching operator in the middle.
	operators := []*Operator{
		opFixture("zeta", "radiance", ""),
		opFixture("builder", "openai", "gpt-4o"),
		opFixture("alpha", "radiance", ""),
		opFixture("mid", "", "radiance/llama-3"),
	}
	got := operatorsReferencing(operators, "radiance")
	want := []string{"alpha", "mid", "zeta"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("operatorsReferencing = %v, want %v", got, want)
	}
}

// TestOperatorsReferencingSkipsNilOperators asserts a nil entry in the slice is
// skipped rather than dereferenced: the rule must not depend on the caller's
// store to filter nils.
func TestOperatorsReferencingSkipsNilOperators(t *testing.T) {
	operators := []*Operator{
		nil,
		opFixture("alpha", "radiance", ""),
		nil,
		opFixture("beta", "radiance", ""),
	}
	got := operatorsReferencing(operators, "radiance")
	want := []string{"alpha", "beta"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("operatorsReferencing = %v, want %v", got, want)
	}
}

// TestOperatorsReferencingResolution asserts the rule matches on the same
// resolution the launch path uses: explicit provider wins, otherwise the model
// string's first path segment.
func TestOperatorsReferencingResolution(t *testing.T) {
	operators := []*Operator{
		opFixture("explicit", "radiance", "other/llama"), // explicit provider wins
		opFixture("inferred", "", "radiance/llama"),      // inferred from model
		opFixture("other", "openai", "gpt-4o"),
	}
	got := operatorsReferencing(operators, "radiance")
	want := []string{"explicit", "inferred"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("operatorsReferencing = %v, want %v", got, want)
	}
}

// TestOperatorsReferencingEmpty asserts the nil-vs-empty contract: no matches
// yields a nil result (not an empty slice), so the omitempty behaviour on the
// wire is unchanged.
func TestOperatorsReferencingEmpty(t *testing.T) {
	if got := operatorsReferencing(nil, "radiance"); got != nil {
		t.Fatalf("operatorsReferencing(nil, ...) = %v, want nil", got)
	}
	if got := operatorsReferencing([]*Operator{}, "radiance"); got != nil {
		t.Fatalf("operatorsReferencing(empty, ...) = %v, want nil", got)
	}
	if got := operatorsReferencing([]*Operator{opFixture("builder", "openai", "gpt-4o")}, "radiance"); got != nil {
		t.Fatalf("operatorsReferencing(no match, ...) = %v, want nil", got)
	}
	// A nil entry alone must not match (a nil has no ids to report).
	if got := operatorsReferencing([]*Operator{nil}, "radiance"); got != nil {
		t.Fatalf("operatorsReferencing(nil-only, ...) = %v, want nil", got)
	}
}
