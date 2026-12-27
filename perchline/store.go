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
	Limit          int    // 0 = default (100)
	Since          string // RFC3339 date or date-only, optional
	Before         string // RFC3339 date or date-only, optional — only runs started before this
	HasContainerID bool   // only runs with a container ID set
}

// The persistence surface is split into four role-oriented interfaces, one
// per domain, so each consumer can depend on only the methods it uses:
// OperatorStore, ProviderStore, RunStore, and SecretStore. store.SQLite and
// store.Memory satisfy all four (and therefore the composed Store). Prefer the
// narrow domain interface when a helper only touches one domain; use the
// composed Store when the full surface is genuinely needed (e.g. the HTTP
// handlers and the executor).

// OperatorStore persists the operator registry.
type OperatorStore interface {
	CreateOperator(ctx context.Context, a *Operator) error
	GetOperator(ctx context.Context, id string) (*Operator, error)
	UpdateOperator(ctx context.Context, a *Operator) error
	DeleteOperator(ctx context.Context, id string) error
	ListOperators(ctx context.Context, opts ListOpts) ([]*Operator, error)
}

// ProviderStore persists the shared custom-provider registry.
type ProviderStore interface {
	ListProviders(ctx context.Context) (map[string]CustomProvider, error)
	GetProvider(ctx context.Context, name string) (*CustomProvider, error)
	CreateProvider(ctx context.Context, name string, p CustomProvider) error
	UpdateProvider(ctx context.Context, name string, p CustomProvider) error
	DeleteProvider(ctx context.Context, name string) error
}

// RunStore persists runs and their event streams.
type RunStore interface {
	// InsertRun stores a run under a fresh, never-used id. A duplicate id is
	// ErrRunConflict and an id for an operator that does not exist is
	// ErrOperatorNotFound, on every implementation: a rejected insert never
	// overwrites the existing run and never leaves an orphan run behind.
	InsertRun(ctx context.Context, r *Run) error
	GetRun(ctx context.Context, id string) (*Run, error)
	// UpdateRun is an update, never an upsert: a missing run id is
	// ErrRunNotFound, and so is an id for an operator that does not exist.
	UpdateRun(ctx context.Context, r *Run) error
	ListRuns(ctx context.Context, q RunQuery) ([]*Run, error)
	// SetContainerID sets (or clears, with "") a run's container ID without
	// touching any other column. It is a single-column write so it never
	// clobbers a terminal finish record written from a concurrent goroutine.
	SetContainerID(ctx context.Context, runID, id string) error
	// AppendEvent records an event on an existing run's stream. A missing run
	// id returns ErrRunNotFound on every implementation; an event never
	// materializes a stream for a run that does not exist.
	AppendEvent(ctx context.Context, e *RunEvent) error
	ListEvents(ctx context.Context, runID string, afterSeq int) ([]*RunEvent, error)
}

// SecretStore persists the shared secret registry, global and keyed by
// env-var name. Values are never returned by any method — only ResolveSecret
// (the execution path) yields a value, and ListSecrets returns metadata only.
type SecretStore interface {
	ListSecrets(ctx context.Context) ([]SecretMeta, error)
	ResolveSecret(ctx context.Context, name string) (string, bool)
	SeedSecret(ctx context.Context, name, value string) error
	SetSecret(ctx context.Context, name, value string) error
	DeleteSecret(ctx context.Context, name string) error
}

// Store is the composed persistence interface: the full 22-method surface.
// Implemented by the SQLite and in-memory stores; injectable for tests.
// Every implementation honors the same typed error contract, matched with
// errors.Is:
//
//   - a missing id on a lookup or mutate method returns the typed not-found
//     sentinel (ErrOperatorNotFound, ErrRunNotFound, ErrProviderNotFound, ...);
//   - a duplicate create returns the typed conflict sentinel
//     (ErrOperatorConflict, ErrRunConflict, ErrProviderConflict, ...);
//   - a write that references an id which does not exist (a run under an
//     unknown operator, an event under an unknown run) returns the typed
//     sentinel for the id that is missing.
//
// Inserts and updates never upsert: a duplicate id fails with the typed
// conflict sentinel, and an update on a missing id fails instead of silently
// creating the row. No method returns a bare driver error: the sentinel is the
// only error a caller can codes against, and store/store_errors_test.go pins
// it on every implementation.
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
