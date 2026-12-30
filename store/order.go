package store

// The ordering rule for ListRuns lives here, once, so the two implementations
// cannot drift apart: both return runs in the same, explicitly-defined order,
// and "the most recent run" is the same run whichever store is injected.
//
//   - Results are ordered by start time, most recent first.
//   - Runs with no start time sort last.
//   - Ties on start time are broken by id, descending.
//
// The SQLite store enforces the rule in SQL (ORDER BY started_at DESC, id
// DESC) on the canonical timestamp form defined below, where lexicographic
// order equals chronological order — so the ORDER BY on the TEXT column is
// exact, and the indexes on started_at serve it. The memory store enforces
// the same rule with sortRunsMostRecentFirst. Neither keeps a private
// comparison.

import (
	"sort"
	"time"

	"github.com/schoollabsio/perchline/perchline"
)

// canonicalLayout is the fixed-width timestamp layout every stored timestamp
// uses: nine fractional digits, always present, never trimmed. The
// zero-trimming RFC3339Nano layout does not compare lexicographically in
// chronological order ("…05.5" sorts before "…05" would need "." < "Z"),
// while this layout has the same shape for every value, so string order and
// time order always agree.
const canonicalLayout = "2006-01-02T15:04:05.000000000Z07:00"

// parseLayouts are the layouts a timestamp may arrive in: the canonical
// fixed-width form and the legacy zero-trimmed RFC3339Nano form, plus bare
// dates for cutoff parameters. time.Parse reads any number of fractional
// digits, so every historical form parses.
var parseLayouts = []string{time.RFC3339Nano, "2006-01-02"}

// formatTimestamp serializes t in the canonical fixed-width form. The value
// is converted to UTC first, so every stored string has the same shape and
// two timestamps compare lexicographically exactly like the instants they
// encode.
func formatTimestamp(t time.Time) string {
	return t.UTC().Format(canonicalLayout)
}

// parseTimestamp reads a stored timestamp, accepting the canonical form and
// the legacy zero-trimmed form, so an existing database keeps reading (and
// ordering) correctly after an upgrade.
func parseTimestamp(s string) (time.Time, bool) {
	for _, layout := range parseLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// canonicalCutoff converts a user-supplied cutoff (since/before: an RFC3339
// date or a date-only string) into the canonical form, so both stores compare
// the same instants in SQL and in Go. An unparseable cutoff is reported as
// "no cutoff", the same way the memory store's filters treat one.
func canonicalCutoff(s string) (string, bool) {
	t, ok := parseTimestamp(s)
	if !ok {
		return "", false
	}
	return formatTimestamp(t), true
}

// sortRunsMostRecentFirst applies the shared ordering rule: start time, most
// recent first; runs with no start time sort last; ties on start time are
// broken by id, descending. The SQLite store enforces the same rule with
// ORDER BY started_at DESC, id DESC on canonical strings, and the two orders
// agree because canonical strings compare lexicographically exactly like the
// instants they encode.
func sortRunsMostRecentFirst(runs []*perchline.Run) {
	sort.Slice(runs, func(i, j int) bool {
		ti, tj := runs[i].StartedAt, runs[j].StartedAt
		switch {
		case ti == nil && tj == nil:
			return runs[i].ID > runs[j].ID
		case ti == nil:
			return false // a run with no start time sorts last
		case tj == nil:
			return true
		case !ti.Equal(*tj):
			return ti.After(*tj)
		default:
			return runs[i].ID > runs[j].ID
		}
	})
}
