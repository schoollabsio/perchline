package perchline

import (
	"context"
	"errors"
)

// The operator-visibility rule is owned by this file, and only by this file:
//
//	An operator is visible when its id is in the registry and the stored
//	record is not soft-deleted.
//
// The store deliberately does not filter — GetOperator returns a soft-deleted
// record, while the listing methods hide it (see the OperatorStore contract in
// store.go) — so turning "what is stored" into "what is visible" happens here,
// once, instead of being re-typed at every fetch site.
//
// Two entry points cover what callers need:
//
//   - getLiveOperator is the common case: the record, or the typed
//     ErrOperatorNotFound sentinel when the id is absent or hidden;
//   - lookupOperator reports the state alongside the record, for the two callers
//     that must tell an id that is free from an id that was deleted (the
//     create-or-update path, and the operator-scoped runs listing).
//
// An error other than the typed sentinel (a failed query, a canceled context)
// always propagates untouched, so an infrastructure failure stays
// distinguishable from an operator that is absent.

// operatorVisibility is the state of one operator id in the registry.
type operatorVisibility int

const (
	// operatorAbsent: the id is not in the registry, so the id is free to use.
	operatorAbsent operatorVisibility = iota
	// operatorHidden: the id is in the registry and its record is soft-deleted,
	// so the operator is invisible to every consumer.
	operatorHidden
	// operatorVisible: the id is in the registry and its record is not deleted.
	operatorVisible
)

// String renders the state for log and error messages.
func (v operatorVisibility) String() string {
	switch v {
	case operatorAbsent:
		return "absent"
	case operatorHidden:
		return "hidden"
	case operatorVisible:
		return "visible"
	}
	return "unknown"
}

// visibleOperator reports the visibility of a record a caller was already
// handed — the scheduler arms its schedules from records it received, without a
// read of its own. A nil record is absent: there is nothing to be visible.
func visibleOperator(a *Operator) operatorVisibility {
	if a == nil {
		return operatorAbsent
	}
	if a.Deleted() {
		return operatorHidden
	}
	return operatorVisible
}

// lookupOperator is the single entry point for a registry read: it returns the
// stored record and the state of its id. The returned state is meaningful only
// when err is nil.
func (s *Server) lookupOperator(ctx context.Context, id string) (*Operator, operatorVisibility, error) {
	a, err := s.store.GetOperator(ctx, id)
	if err != nil {
		if errors.Is(err, ErrOperatorNotFound) {
			// The store reports an id it has never stored with the typed
			// sentinel: that is the rule's "absent" case, not a failure.
			return nil, operatorAbsent, nil
		}
		return nil, operatorAbsent, err
	}
	return a, visibleOperator(a), nil
}

// getLiveOperator is the common need: the record for an id that is visible, or
// the typed ErrOperatorNotFound sentinel when the id is absent or hidden. Use
// it wherever a caller needs "the operator, if it can be used at all"; use
// lookupOperator when the caller must tell an absent id from a deleted one.
func (s *Server) getLiveOperator(ctx context.Context, id string) (*Operator, error) {
	a, state, err := s.lookupOperator(ctx, id)
	if err != nil {
		return nil, err
	}
	if state != operatorVisible {
		return nil, ErrOperatorNotFound
	}
	return a, nil
}
