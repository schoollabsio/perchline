package perchline

// The operator-visibility rule has one owner: visibility.go. These tests pin the
// rule on the owner itself, so a caller cannot re-derive it by hand, and the two
// outcomes the rule has to keep apart stay distinct:
//
//   - an id that exists and is not deleted resolves;
//   - a soft-deleted id does not resolve (ErrOperatorNotFound);
//   - an id that was never stored does not resolve;
//   - an infrastructure failure is never reported as "not found".

import (
	"context"
	"errors"
	"testing"
	"time"
)

// errStoreRead is the infrastructure failure the rule must never read as
// "operator not found".
var errStoreRead = errors.New("store read failed")

// ruleStoreStub is a Store whose operator read the test controls: a fixed
// registry, or a fixed failure. Everything else is out of scope here, so the
// embedded interface makes those calls fail loudly instead of silently returning
// nothing.
type ruleStoreStub struct {
	Store
	ops map[string]*Operator
	err error
}

func (s ruleStoreStub) GetOperator(_ context.Context, id string) (*Operator, error) {
	if s.err != nil {
		return nil, s.err
	}
	a, ok := s.ops[id]
	if !ok {
		return nil, ErrOperatorNotFound
	}
	return a, nil
}

// newRuleServer builds a server over the given operator read, the same way the
// other in-package tests build one.
func newRuleServer(st Store) *Server {
	return &Server{store: st}
}

// TestLiveOperatorResolvesOnlyVisibleOperators is the rule, stated once: a live
// record resolves, a soft-deleted record does not, and an id that was never
// stored does not either.
func TestLiveOperatorResolvesOnlyVisibleOperators(t *testing.T) {
	deleted := time.Now().UTC()
	srv := newRuleServer(ruleStoreStub{ops: map[string]*Operator{
		"live": {ID: "live", Name: "Live", Prompt: "Summarize", Model: "m", Enabled: true},
		"hidden": {
			ID:        "hidden",
			Name:      "Hidden",
			Prompt:    "Summarize",
			Model:     "m",
			Enabled:   true,
			DeletedAt: &deleted,
		},
	}})

	a, err := srv.getLiveOperator(context.Background(), "live")
	if err != nil {
		t.Fatalf("getLiveOperator(live): %v", err)
	}
	if a == nil || a.ID != "live" {
		t.Fatalf("getLiveOperator(live) = %+v, want the stored record", a)
	}

	if _, err := srv.getLiveOperator(context.Background(), "hidden"); !errors.Is(err, ErrOperatorNotFound) {
		t.Fatalf("getLiveOperator(hidden): err = %v, want ErrOperatorNotFound", err)
	}
	if _, err := srv.getLiveOperator(context.Background(), "ghost"); !errors.Is(err, ErrOperatorNotFound) {
		t.Fatalf("getLiveOperator(ghost): err = %v, want ErrOperatorNotFound", err)
	}
}

// wantRead is what a registry read is expected to report for one id: the record
// (nil when the id is not in the registry) and the state the rule derives from it.
type wantRead struct {
	record bool
	state  operatorVisibility
}

// TestLookupOperatorReportsTheState pins the read that has to tell an id that is
// free from an id that was deleted: the create-or-update path and the
// operator-scoped runs listing both need that difference.
func TestLookupOperatorReportsTheState(t *testing.T) {
	deleted := time.Now().UTC()
	srv := newRuleServer(ruleStoreStub{ops: map[string]*Operator{
		"live":   {ID: "live", Enabled: true},
		"hidden": {ID: "hidden", Enabled: true, DeletedAt: &deleted},
	}})

	for _, tc := range []struct {
		id   string
		want wantRead
	}{
		{id: "live", want: wantRead{record: true, state: operatorVisible}},
		{id: "hidden", want: wantRead{record: true, state: operatorHidden}},
		{id: "ghost", want: wantRead{record: false, state: operatorAbsent}},
	} {
		a, state, err := srv.lookupOperator(context.Background(), tc.id)
		if err != nil {
			t.Fatalf("lookupOperator(%q): %v", tc.id, err)
		}
		if state != tc.want.state {
			t.Errorf("lookupOperator(%q) state = %v, want %v", tc.id, state, tc.want.state)
		}
		if (a != nil) != tc.want.record {
			t.Errorf("lookupOperator(%q) returned record = %v, want one: %v", tc.id, a != nil, tc.want.record)
		}
	}
}

// TestInfrastructureFailureIsNotNotFound is the other half of the rule: a failed
// read stays a failure. Reporting it as "not found" would hide an outage behind
// an operator that looks absent.
func TestInfrastructureFailureIsNotNotFound(t *testing.T) {
	srv := newRuleServer(ruleStoreStub{err: errStoreRead})

	if _, _, err := srv.lookupOperator(context.Background(), "live"); !errors.Is(err, errStoreRead) {
		t.Fatalf("lookupOperator: err = %v, want the store failure", err)
	}
	if _, err := srv.getLiveOperator(context.Background(), "live"); !errors.Is(err, errStoreRead) {
		t.Fatalf("getLiveOperator: err = %v, want the store failure", err)
	}
	if errors.Is(errStoreRead, ErrOperatorNotFound) {
		t.Fatal("a store failure must not read as the typed sentinel")
	}
}

// TestVisibilityOfRecords pins the rule as applied to a record a caller was
// already handed (the scheduler arms its schedules from records it received, so
// it never reads the registry itself).
func TestVisibilityOfRecords(t *testing.T) {
	deleted := time.Now().UTC()
	cases := []struct {
		name string
		op   *Operator
		want operatorVisibility
	}{
		{name: "nil record", op: nil, want: operatorAbsent},
		{name: "live record", op: &Operator{ID: "live", Enabled: true}, want: operatorVisible},
		{name: "deleted record", op: &Operator{ID: "gone", Enabled: true, DeletedAt: &deleted}, want: operatorHidden},
		{name: "disabled record", op: &Operator{ID: "off", Enabled: false}, want: operatorVisible},
	}
	for _, tc := range cases {
		if got := visibleOperator(tc.op); got != tc.want {
			t.Errorf("visibleOperator(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}
}
