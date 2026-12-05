package atc

import "errors"

// Typed errors returned by the atc package. Callers map these to HTTP
// status codes (404 / 409 / 429 / 500).
var (
	// ErrAgentNotFound is returned when an agent id does not exist.
	ErrAgentNotFound = errors.New("agent_not_found")
	// ErrAgentDisabled is returned when an agent exists but is disabled.
	ErrAgentDisabled = errors.New("agent_disabled")
	// ErrAgentConflict is returned when creating an agent that already exists.
	ErrAgentConflict = errors.New("agent_conflict")
	// ErrQueueFull is returned when all workers are busy (429).
	ErrQueueFull = errors.New("queue_full")
)

// APIError is an error with a stable type and HTTP status, surfaced in the
// API error envelope.
type APIError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	AgentID string `json:"agent_id,omitempty"`
}

func (e *APIError) Error() string { return e.Message }

// NewAPIError builds an APIError, wrapping a typed error when possible.
func NewAPIError(err error, status int, agentID string) *APIError {
	msg := err.Error()
	typ := err.Error()
	switch {
	case errors.Is(err, ErrAgentNotFound):
		typ = "agent_not_found"
		msg = "agent '" + agentID + "' does not exist"
	case errors.Is(err, ErrAgentDisabled):
		typ = "agent_disabled"
		msg = "agent '" + agentID + "' is disabled"
	case errors.Is(err, ErrAgentConflict):
		typ = "agent_conflict"
		msg = "agent '" + agentID + "' already exists"
	case errors.Is(err, ErrQueueFull):
		typ = "queue_full"
		msg = "all workers busy"
	}
	return &APIError{Type: typ, Message: msg, AgentID: agentID}
}
