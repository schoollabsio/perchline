package perchline

import "errors"

// Typed errors returned by the perchline package. Callers map these to HTTP
// status codes (404 / 409 / 429 / 500).
var (
	// ErrAgentNotFound is returned when an agent id does not exist.
	ErrAgentNotFound = errors.New("operator_not_found")
	// ErrAgentDisabled is returned when an agent exists but is disabled.
	ErrAgentDisabled = errors.New("operator_disabled")
	// ErrAgentConflict is returned when creating an agent that already exists.
	ErrAgentConflict = errors.New("operator_conflict")
	// ErrQueueFull is returned when all workers are busy (429).
	ErrQueueFull = errors.New("queue_full")
	// ErrProviderNotFound is returned when a provider name does not exist in
	// the registry.
	ErrProviderNotFound = errors.New("provider_not_found")
	// ErrProviderConflict is returned when creating a provider that already exists.
	ErrProviderConflict = errors.New("provider_conflict")
	// ErrProviderInUse is returned when deleting a provider that agents still
	// reference (blocked so agents don't silently break).
	ErrProviderInUse = errors.New("provider_in_use")
	// ErrRunNotFound is returned when a run id does not exist.
	ErrRunNotFound = errors.New("run_not_found")
	// ErrRunTerminal is returned when a run is already terminal and cannot be stopped.
	ErrRunTerminal = errors.New("run_terminal")
)

// APIError is an error with a stable type and HTTP status, surfaced in the
// API error envelope.
type APIError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	AgentID string `json:"operator_id,omitempty"`
}

func (e *APIError) Error() string { return e.Message }

// NewAPIError builds an APIError, wrapping a typed error when possible.
func NewAPIError(err error, status int, agentID string) *APIError {
	msg := err.Error()
	typ := err.Error()
	switch {
	case errors.Is(err, ErrAgentNotFound):
		typ = "operator_not_found"
		msg = "operator '" + agentID + "' does not exist"
	case errors.Is(err, ErrAgentDisabled):
		typ = "operator_disabled"
		msg = "operator '" + agentID + "' is disabled"
	case errors.Is(err, ErrAgentConflict):
		typ = "operator_conflict"
		msg = "operator '" + agentID + "' already exists"
	case errors.Is(err, ErrProviderNotFound):
		typ = "provider_not_found"
		msg = "provider '" + agentID + "' does not exist"
	case errors.Is(err, ErrProviderConflict):
		typ = "provider_conflict"
		msg = "provider '" + agentID + "' already exists"
	case errors.Is(err, ErrProviderInUse):
		typ = "provider_in_use"
		msg = "provider '" + agentID + "' is referenced by one or more operators"
	case errors.Is(err, ErrQueueFull):
		typ = "queue_full"
		msg = "all workers busy"
	case errors.Is(err, ErrRunNotFound):
		typ = "run_not_found"
		msg = "run '" + agentID + "' does not exist"
	case errors.Is(err, ErrRunTerminal):
		typ = "run_terminal"
		msg = "run '" + agentID + "' is already terminal"
	}
	apiErr := &APIError{Type: typ, Message: msg}
	switch {
	case errors.Is(err, ErrAgentNotFound), errors.Is(err, ErrAgentDisabled), errors.Is(err, ErrAgentConflict):
		apiErr.AgentID = agentID
	}
	return apiErr
}
