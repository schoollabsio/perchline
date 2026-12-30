package perchline

// The tests below pin the shared provider-reference rule
// (operatorIDsReferencing): safe nil handling, deterministic (sorted) id
// ordering, and the nil "unused" result the API and delete-guard paths rely
// on. The rule is defined once here and exercised by both providerViewFor and
// deleteProvider.

import (
	"reflect"
	"testing"
)

func TestOperatorIDsReferencingSkipsNilOperators(t *testing.T) {
	operators := []*Operator{
		nil,
		{ID: "builder", Provider: "radiance"},
		nil,
		{ID: "worker", Model: "radiance/inkling-2-mini"}, // inferred from model
	}
	got := operatorIDsReferencing(operators, "radiance")
	want := []string{"builder", "worker"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("operatorIDsReferencing = %v, want %v", got, want)
	}
}

func TestOperatorIDsReferencingIsDeterministicallyOrdered(t *testing.T) {
	// The rule must not depend on the order the store returned: feeding the
	// same ids in a shuffled order must produce the same sorted output.
	base := []*Operator{
		{ID: "zeta", Provider: "radiance"},
		{ID: "alpha", Provider: "radiance"},
		{ID: "mu", Model: "radiance/inkling-2-mini"},
	}
	shuffled := []*Operator{base[2], base[0], base[1]}
	got := operatorIDsReferencing(base, "radiance")
	want := operatorIDsReferencing(shuffled, "radiance")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ordering depends on input order: %v vs %v", got, want)
	}
	sorted := []string{"alpha", "mu", "zeta"}
	if !reflect.DeepEqual(got, sorted) {
		t.Fatalf("operatorIDsReferencing = %v, want sorted %v", got, sorted)
	}
}

func TestOperatorIDsReferencingNoMatchReturnsNil(t *testing.T) {
	operators := []*Operator{
		{ID: "builder", Provider: "openai"},
		{ID: "worker", Model: "anthropic/claude"},
	}
	if got := operatorIDsReferencing(operators, "radiance"); got != nil {
		t.Fatalf("operatorIDsReferencing = %v, want nil for an unused provider", got)
	}
	if got := operatorIDsReferencing(nil, "radiance"); got != nil {
		t.Fatalf("operatorIDsReferencing(nil list) = %v, want nil", got)
	}
	if got := operatorIDsReferencing([]*Operator{nil, nil}, "radiance"); got != nil {
		t.Fatalf("all-nil operator list = %v, want nil", got)
	}
}