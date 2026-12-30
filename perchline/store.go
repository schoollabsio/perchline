package perchline

import (
	"context"
	"time"
)

// Run is one execution of an operator.
type Run struct {
	ID          string     `json:"id"`
	OperatorID  string     `json:"operator_id"`
	Trigger     string     `json:"trigger"`
	Input       string     `json:"input,omitempty"`
	Status      string     `json:"status"`
	Output      string     `json:"output,omitempty"`
	Error       string     `json:"error,omitempty"`
	TokensIn    int        `json:"tokens_in"`
	TokensOut   int        `json:"tokens_out"`
	CostUSD     float64    `json:"cost_usd"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
	DurationMs  int64      `json:"duration_ms,omitempty"`
	ContainerID string     `json:"container_id,omitempty"`
}

// RunEvent is one recorded event in a run's event stream.
type RunEvent struct {
	ID        int        `json:"id"`
	RunID     string     `json:"run_id"`
	Seq       int        `json:"seq"`
	Type      string     `json:"type"` // event type constant below
	Data      string     `json:"data"` // JSON
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

// Run event type values stored in run_events.type.
const (
	EventText       = "text"
	EventToolCall   = "tool_call"
	EventToolResult = "tool_result"
	EventError      = "error"
	EventComplete   = "complete"
	EventMissed     = "missed" // scheduled run dropped (disabled, queue full, or server down)
)

// ListOpts filters ListOperators.
type ListOpts struct {
	Enabled   *bool // nil = no filter
	Scheduled *bool // non-nil: only operators with a non-nil Schedule
}

// RunQuery filters ListRuns.
type RunQuery struct {
	OperatorID     string
	Status         string // empty = any
	Limit          int    // 0 = unlimited; a positive value caps the rows returned
	Since          string // RFC3339 date or date-only, optional
	Before         string // RFC3339 date or date-only, optional — only runs started before this
	HasContainerID bool   // only runs with a container ID set
}

// RunStatsQuery filters a runs roll-up. There is deliberately no Limit field:
// the roll-up counts and sums the whole match set, so the totals can never be
// silently truncated by a row cap.
type RunStatsQuery struct {
	// Since keeps runs started on or after this instant: an RFC3339 timestamp
	// or a date-only string (YYYY-MM-DD), matching RunQuery.Since. Empty means
	// no lower bound.
	Since string
}

// RunStats is the result of the runs roll-up: the size of the match set, the
// number of those runs that completed (status "ok"), and the summed cost in
// USD over every matching run, whatever its status.
type RunStats struct {
	Total     int
	Completed int
	CostUSD   float64
}

// RunActivity is the live run status of one operator, computed in the store so
// a caller never loads run rows just to count them.
type RunActivity struct {
	Running   int  // runs whose status is "running"
	LatestRun *Run // the most recent matching run, or nil
}

// The persistence surface is split into four role-oriented interfaces, one
// per domain, so each consumer can depend on only the methods it uses:
// OperatorStore, ProviderStore, RunStore, and SecretStore. store.SQLite and
// store.Memory satisfy all four (and therefore the composed Store). Prefer the
// narrow domain interface when a helper only touches one domain; use the
// composed Store when the full surface is genuinely needed (e.g. the HTTP
// handlers and the executor).

// OperatorStore persists the operator registry.
//
// The registry is not upsert-shaped: a create on an id that is already taken is
// the typed ErrOperatorConflict sentinel, and an update or delete on an id that
// is not in the registry is the typed ErrOperatorNotFound sentinel, on every
// implementation — a rejected write leaves the stored record untouched.
//
// DeleteOperator is a soft delete. A deleted operator stays in the registry, so
// the by-id lookups still return it and its runs, while the listing methods
// hide it: ListOperators drops deleted operators and ListRuns drops the runs of
// a deleted operator.
type OperatorStore interface {
	// CreateOperator stores a new operator under the given id. A duplicate id is
	// ErrOperatorConflict on every implementation, and a rejected create never
	// overwrites the stored record.
	CreateOperator(ctx context.Context, a *Operator) error
	// GetOperator returns the stored record, a deleted operator included, or the
	// typed ErrOperatorNotFound sentinel when the id is not in the registry.
	GetOperator(ctx context.Context, id string) (*Operator, error)
	// UpdateOperator is an update, never an upsert: a missing id is
	// ErrOperatorNotFound and no row is created. The incoming record replaces
	// the stored one in full, the delete marker included — an update carrying a
	// nil DeletedAt clears it.
	UpdateOperator(ctx context.Context, a *Operator) error
	// DeleteOperator soft-deletes the operator: the record and its runs stay in
	// the store, hidden from the listing methods. A second delete on the same id
	// is ErrOperatorNotFound, not a no-op.
	DeleteOperator(ctx context.Context, id string) error
	// ListOperators returns the matching operators, ordered by id. A deleted
	// operator, and a filter that matches nothing, both yield an empty list and
	// never an error.
	ListOperators(ctx context.Context, opts ListOpts) ([]*Operator, error)
}

// ProviderStore persists the shared custom-provider registry, keyed by name.
//
// The provider domain has the same shape as the operator domain: a create on a
// name that is already taken is the typed ErrProviderConflict sentinel, and an
// update or delete on a name that is not in the registry is the typed
// ErrProviderNotFound sentinel, on every implementation. Providers carry no
// delete marker: DeleteProvider removes the row outright, and the name is then
// unknown rather than deleted.
type ProviderStore interface {
	// ListProviders returns every stored provider, keyed by name. An empty
	// registry yields an empty map, never an error.
	ListProviders(ctx context.Context) (map[string]CustomProvider, error)
	// GetProvider returns the stored entry or the typed ErrProviderNotFound
	// sentinel.
	GetProvider(ctx context.Context, name string) (*CustomProvider, error)
	// CreateProvider stores a new entry under the given name. A duplicate name is
	// ErrProviderConflict on every implementation, and a rejected create never
	// overwrites the stored entry.
	CreateProvider(ctx context.Context, name string, p CustomProvider) error
	// UpdateProvider overwrites the stored entry: a missing name is
	// ErrProviderNotFound, and no entry is created.
	UpdateProvider(ctx context.Context, name string, p CustomProvider) error
	// DeleteProvider removes the entry. A missing name is ErrProviderNotFound,
	// not a no-op.
	DeleteProvider(ctx context.Context, name string) error
}

// RunStore persists runs and their event streams.
//
// Mutating methods in this domain (InsertRun, UpdateRun, SetContainerID,
// AppendEvent) report a missing id with the typed ErrRunNotFound /
// ErrOperatorNotFound sentinels; the listing methods (ListRuns, ListEvents)
// are queries and an id that matches nothing simply returns an empty result.
type RunStore interface {
	// InsertRun stores a run under a fresh, never-used id. A duplicate id is
	// ErrRunConflict and an id for an operator that does not exist is
	// ErrOperatorNotFound, on every implementation: a rejected insert never
	// overwrites the existing run and never leaves an orphan run behind.
	InsertRun(ctx context.Context, r *Run) error
	// GetRun returns the stored run or the typed ErrRunNotFound sentinel; it
	// never returns a bare driver error for a missing id.
	GetRun(ctx context.Context, id string) (*Run, error)
	// UpdateRun is an update, never an upsert: a missing run id is
	// ErrRunNotFound, and so is an id for an operator that does not exist.
	UpdateRun(ctx context.Context, r *Run) error
	// ListRuns returns the runs matching the filter. A filter that matches no run
	// returns an empty list, never an error — that includes an operator id that
	// does not exist, and one that has been deleted (the runs of a deleted
	// operator stay readable by id, but are hidden from the listing).
	//
	// The row order is not part of the cross-store contract: the SQLite store
	// orders by started_at and then id, while the memory store keeps its own
	// insertion order. A caller that needs a defined order must sort the
	// results itself.
	ListRuns(ctx context.Context, q RunQuery) ([]*Run, error)
	// RunStats rolls the run set up into counts and cost: the size of the
	// match set, the number of those runs that completed (status "ok"), and
	// the summed cost over every matching run, whatever its status. The
	// filter type deliberately has no Limit field, so the roll-up is uncapped
	// by construction and the totals are never silently truncated. Runs of a
	// missing or soft-deleted operator are excluded, exactly as in ListRuns.
	RunStats(ctx context.Context, q RunStatsQuery) (RunStats, error)
	// RunActivity returns the live run status for the given operators in one
	// call, keyed by operator id: the number of runs currently running and the
	// most recent run. Every requested id has an entry; an operator with no
	// visible run gets the zero RunActivity. Runs of a missing or soft-deleted
	// operator are excluded, exactly as in ListRuns — the batched call exists
	// so a caller never pays one store call per operator.
	RunActivity(ctx context.Context, operatorIDs []string) (map[string]*RunActivity, error)
	// SetContainerID sets (or clears, with "") a run's container ID without
	// touching any other column. A missing run id is the typed ErrRunNotFound
	// sentinel. It is a single-column write so it never clobbers a terminal
	// finish record written from a concurrent goroutine.
	SetContainerID(ctx context.Context, runID, id string) error
	// AppendEvent records an event on an existing run's stream. A missing run
	// id returns ErrRunNotFound on every implementation; an event never
	// materializes a stream for a run that does not exist.
	AppendEvent(ctx context.Context, e *RunEvent) error
	// ListEvents returns the recorded events for a run, in sequence order.
	// An id that has never recorded an event — including an id that does not
	// exist — returns an empty list, never an error.
	ListEvents(ctx context.Context, runID string, afterSeq int) ([]*RunEvent, error)
}

// SecretStore persists the shared secret registry, global and keyed by
// env-var name. Values are never returned by any method — only ResolveSecret
// (the execution path) yields a value, and ListSecrets returns metadata only.
//
// This domain deliberately does not follow the operator/provider/run
// not-found/conflict sentinel contract: a secret name is created on first
// write and simply does not exist until then, so absence is reported through
// the return values, never through an error. Every mutation method here is an
// upsert (or an idempotent no-op), and an unknown name is not an error.
type SecretStore interface {
	// ListSecrets returns metadata for every stored name, ordered by name.
	// An empty registry yields an empty list, never an error.
	ListSecrets(ctx context.Context) ([]SecretMeta, error)
	// ResolveSecret returns the effective value for name — the manual override
	// if one is set, otherwise the environment-seeded value. An unknown name
	// (or an undecryptable row) is reported as ("", false), never as an error.
	ResolveSecret(ctx context.Context, name string) (string, bool)
	// SeedSecret inserts the environment-seeded value only when the name is
	// not yet stored: stored values win, and a second seed is a no-op, not a
	// conflict.
	SeedSecret(ctx context.Context, name, value string) error
	// SetSecret is an upsert: it creates the manual value or overwrites the
	// existing manual override. The environment value (if any) stays in place;
	// the manual value wins at resolution time.
	SetSecret(ctx context.Context, name, value string) error
	// DeleteSecret clears the manual override, falling back to the
	// environment value (or to unset when no environment value exists). It
	// is idempotent: an unknown name returns nil, not a sentinel.
	DeleteSecret(ctx context.Context, name string) error
}

// Store is the composed persistence interface: the full 24-method surface.
// Implemented by the SQLite and in-memory stores; injectable for tests.
//
// Error contract. In the operator, provider, and run domains, every
// implementation honors the same typed error contract, matched with errors.Is:
//
//   - a lookup or mutate method on an id that does not exist returns the
//     typed not-found sentinel (ErrOperatorNotFound, ErrRunNotFound,
//     ErrProviderNotFound, ...);
//   - a duplicate create returns the typed conflict sentinel
//     (ErrOperatorConflict, ErrRunConflict, ErrProviderConflict, ...);
//   - a write that references an id which does not exist (a run under an
//     unknown operator, an event under an unknown run) returns the typed
//     sentinel for the id that is missing.
//
// Inserts and updates never upsert: a duplicate id fails with the typed
// conflict sentinel, and an update on a missing id fails instead of silently
// creating the row. Listing methods are the exception to the missing-id rule:
// a filter that matches nothing (an unknown operator or run id) returns an
// empty result, never an error.
//
// Deletes differ by domain, and the difference is visible in the listings.
// DeleteOperator is a soft delete: the record and its runs stay readable by id
// but are hidden from every listing, and a second delete on the same id is
// ErrOperatorNotFound. DeleteProvider removes the row outright, so the name is
// then unknown. Each domain interface below spells out its own rules.
//
// The secret methods follow their own, upsert-shaped semantics rather than
// the not-found/conflict sentinels: SeedSecret is a no-op on a stored name,
// SetSecret upserts the manual value, DeleteSecret is idempotent (an unknown
// name returns nil), and ResolveSecret reports absence through its bool
// return. See SecretStore for the per-method contract.
//
// The typed sentinels are the only errors a caller can codes against; their
// message text is not a contract. Any other error a method returns (a failed
// database query, a secret-key read/write failure, a canceled context) is a
// genuine infrastructure failure and propagates as an ordinary error, without
// a typed sentinel. store/store_errors_test.go pins this contract on every
// implementation.
type Store interface {
	OperatorStore
	ProviderStore
	RunStore
	SecretStore
}

// GetOperatorOrNotFound returns an operator or ErrOperatorNotFound.
func GetOperatorOrNotFound(a *Operator, err error) (*Operator, error) {
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, ErrOperatorNotFound
	}
	return a, nil
}
