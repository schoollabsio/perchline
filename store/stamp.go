package store

import (
	"time"

	"github.com/schoollabsio/perchline/perchline"
)

// The operator timestamp rule has one owner and one implementation, shared by
// the memory and SQLite backends, so the two stores can never drift apart on
// what a stored timestamp means.

// stampOperatorTimestamps applies the operator timestamp rule to an operator
// record before it is stored:
//
//   - create (onExisting == false): created_at is the incoming CreatedAt when
//     it is non-zero, otherwise now; updated_at is always now.
//   - update (onExisting == true): updated_at is always now, and created_at
//     keeps the value already on file — callers carry the stored CreatedAt
//     forward before stamping, and a zero incoming CreatedAt is never
//     normalized to now, so an update can never rewrite the creation time.
//
// The helper mutates the record in place and returns the "now" it stamped, so
// callers can reuse the same instant for any other column written with the
// record.
func stampOperatorTimestamps(a *perchline.Operator, onExisting bool) time.Time {
	now := time.Now().UTC()
	if !onExisting && a.CreatedAt.IsZero() {
		a.CreatedAt = now
	}
	a.UpdatedAt = now
	return now
}
