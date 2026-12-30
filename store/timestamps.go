package store

import (
	"time"

	"github.com/schoollabsio/perchline/perchline"
)

// The created_at / updated_at pair is store-owned metadata, and this file is the
// single owner of the rule that sets it, so the two backends cannot drift apart
// again. The rule:
//
//   - created_at is write-once. A create stamps it: the incoming CreatedAt when
//     the caller supplied a non-zero value (an import carrying a historical
//     timestamp keeps it) and now otherwise. An update never rewrites it, so the
//     value already on file always survives.
//   - updated_at is now on every write.
//
// Each backend renders the pair its own way: the memory store keeps the
// time.Time values on the record, and the SQLite store writes them as
// RFC3339Nano text and leaves created_at out of the UPDATE statement.

// stampOperatorTimestamps resolves the created_at / updated_at pair for one
// operator write, so both backends honor the rule identically:
//
//   - onFile is the created_at already on file, and the zero time when the
//     caller is creating the record. The value on file wins, which is what makes
//     the rule one rule: an update carries the stored creation time forward
//     untouched, and only a create may set it.
//   - the incoming CreatedAt is what a create stamps from when there is no value
//     on file yet, and now is the fallback when even that is zero, so a record a
//     store wrote never carries 0001-01-01.
//
// It returns the pair to store; the caller renders it.
func stampOperatorTimestamps(incoming *perchline.Operator, onFile time.Time) (created, updated time.Time) {
	now := time.Now().UTC()
	created = onFile
	if created.IsZero() {
		created = incoming.CreatedAt
	}
	if created.IsZero() {
		created = now
	}
	return created, now
}
