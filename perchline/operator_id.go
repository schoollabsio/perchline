package perchline

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// The one server-side definition of "what is a valid operator id": an id
// becomes a directory name under the agents/ tree (OperatorDir), so the rule
// refuses anything that could introduce a new path segment or escape the tree.
// The client-side copy (frontend/src/lib/operatorId.ts) enforces the same rule,
// so both sides accept exactly the same set of ids. Change the rule here AND
// there, never a third copy.

// operatorIDMax is the length cap on an operator id, counted in characters,
// not bytes. A non-ASCII id is measured the same way the client counts it
// ([...id].length), so both sides accept exactly the same set.
const operatorIDMax = 64

// operatorIDRule is the one prose form of the rule, so every entry point that
// rejects an id says the same thing. It is built from operatorIDMax, so the
// number quoted in the message can never drift from the cap the rule enforces.
var operatorIDRule = fmt.Sprintf(
	"must be non-empty, must not contain / or \\, must not be . or .., and must be at most %d characters",
	operatorIDMax,
)

// validOperatorID is the authoritative rule: it reports whether id is an
// acceptable operator id — non-empty after trimming, no path separators, not a
// segment that would resolve to a parent directory, and within the length cap.
// Surrounding whitespace is ignored, so an id is checked the same way on every
// path that accepts one (REST routes, the proposal path, config validation).
// The rule rejects; it never normalizes — an id over the cap or containing a
// separator is refused, not rewritten.
func validOperatorID(id string) bool {
	n := strings.TrimSpace(id)
	if n == "" || n == "." || n == ".." {
		return false
	}
	if strings.ContainsAny(n, `/\`) {
		return false
	}
	return utf8.RuneCountInString(n) <= operatorIDMax
}

// operatorIDError words the rule for one rejected id, so the rejection reads
// the same on every entry point that enforces the rule.
func operatorIDError(id string) string {
	return fmt.Sprintf("operator id %q is not valid (%s)", id, operatorIDRule)
}

// ValidateOperatorID enforces the operator id rule on one id: it returns nil
// when the id is acceptable, or an error carrying the rule's message. An id
// that is empty after trimming is a missing id, worded the way every entry
// point words it. This is the exported face of the rule for callers outside
// the package (the perchline validate CLI); inside the package, call the
// predicate and message builder directly.
func ValidateOperatorID(id string) error {
	if validOperatorID(id) {
		return nil
	}
	if strings.TrimSpace(id) == "" {
		return errors.New("operator id is required")
	}
	return errors.New(operatorIDError(strings.TrimSpace(id)))
}