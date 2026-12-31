// Package perchline is the core of Agent Traffic Control. It loads operator
// definitions, spawns pi to execute each operator, records runs and events,
// and exposes an HTTP API and a scheduler on top. See the project
// specification for the full design.
package perchline

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// Source marks where an operator definition came from.
const (
	SourceYAML = "yaml"
	SourceAPI  = "api"
)

// Run status values.
const (
	StatusPending   = "pending"
	StatusRunning   = "running"
	StatusOK        = "ok"
	StatusError     = "error"
	StatusTimeout   = "timeout"
	StatusMaxRounds = "max_rounds"
	StatusCancelled = "cancelled"
)

// Operator is a fully-resolved runtime operator (what the API and store use).
type Operator struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	Prompt        string            `json:"prompt"`
	Model         string            `json:"model"`
	Provider      string            `json:"provider,omitempty"` // explicit provider (e.g. "anthropic"); inferred from Model when empty
	ModelOpts     ModelOpts         `json:"model_opts"`
	Permissions   Perms             `json:"permissions"`
	Imports       map[string]string `json:"imports"` // resolved: {"mail": "file:///..."}
	Schedule      *Schedule         `json:"schedule"`
	WebhookSecret string            `json:"webhook_secret,omitempty"`
	MaxRuntime    string            `json:"max_runtime"`
	MaxRounds     int               `json:"max_rounds"`
	Enabled       bool              `json:"enabled"`
	Source        string            `json:"source"` // "yaml" | "api"
	CreatedAt     time.Time         `json:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at"`
	// DeletedAt marks a soft-deleted operator: the record (and its runs) survive in
	// the store, but the operator is hidden from the UI and the API.
	// DelegateTargets lists the operators this one may hand tasks to (operator →
	// operator invoke). Empty means delegation is disabled: no delegate extension
	// is injected and the delegate route is inert for this operator.
	DelegateTargets []string `json:"delegate_targets,omitempty"`
	// LineID is the single organizational Line this operator belongs to.
	// Empty means unassigned. Line membership is metadata only; it does not
	// change invocation, scheduling, or execution behavior.
	LineID    string     `json:"line_id"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
}

// Deleted reports whether the operator is soft-deleted.
func (a *Operator) Deleted() bool { return a != nil && a.DeletedAt != nil }

// ModelOpts holds optional LLM tuning for an operator.
type ModelOpts struct {
	Temperature *float64 `json:"temperature,omitempty"`
	MaxTokens   *int     `json:"max_tokens,omitempty"`
	System      string   `json:"system,omitempty"`
}

// Perms maps directly to Deno CLI flags.
type Perms struct {
	Net   []string `json:"net,omitempty"`
	Read  []string `json:"read,omitempty"`
	Write []string `json:"write,omitempty"`
	Env   []string `json:"env,omitempty"`
}

// DenoFlags renders the permissions as Deno --allow-* flags. read/write
// paths are resolved relative to operatorDir.
func (p Perms) DenoFlags(operatorDir string) []string {
	var flags []string
	if len(p.Net) > 0 {
		flags = append(flags, "--allow-net="+strings.Join(p.Net, ","))
	}
	for _, path := range p.Read {
		flags = append(flags, "--allow-read="+filepath.Join(operatorDir, path))
	}
	for _, path := range p.Write {
		flags = append(flags, "--allow-write="+filepath.Join(operatorDir, path))
	}
	if len(p.Env) > 0 {
		flags = append(flags, "--allow-env="+strings.Join(p.Env, ","))
	}
	return flags
}

// Schedule is either a cron expression or an interval.
type Schedule struct {
	Cron     string `json:"cron,omitempty"`
	Interval string `json:"interval,omitempty"`
	Input    string `json:"input,omitempty"`
}

// ValidateSchedule checks a schedule for correctness: at most one of cron or
// interval (both set is an error), a syntactically valid cron expression, and
// a duration-safe interval (parses and is greater than zero). A nil schedule
// is valid — it means "no schedule". An empty schedule (no cron/interval) is
// also considered valid; callers normalize it to nil.
func ValidateSchedule(s *Schedule) error {
	if s == nil {
		return nil
	}
	if s.Cron != "" && s.Interval != "" {
		return errors.New("schedule has both cron and interval")
	}
	if s.Cron != "" {
		if _, err := cron.ParseStandard(s.Cron); err != nil {
			return fmt.Errorf("invalid cron %q: %w", s.Cron, err)
		}
		return nil
	}
	if s.Interval != "" {
		d, err := time.ParseDuration(s.Interval)
		if err != nil {
			return fmt.Errorf("invalid interval %q: %w", s.Interval, err)
		}
		if d <= 0 {
			return fmt.Errorf("interval %q must be greater than zero", s.Interval)
		}
		return nil
	}
	return nil
}

// IsEmpty reports whether a schedule carries neither cron nor interval
// (semantically "no schedule", even when stored as a non-nil pointer).
func (s *Schedule) IsEmpty() bool {
	return s == nil || (s.Cron == "" && s.Interval == "")
}

// OperatorDir returns the on-disk directory for an operator under dataDir.
func OperatorDir(dataDir, id string) string {
	return filepath.Join(dataDir, "agents", id)
}

// PiDir returns the operator's isolated pi config dir (.pi).
func PiDir(dataDir, id string) string {
	return filepath.Join(OperatorDir(dataDir, id), ".pi")
}
