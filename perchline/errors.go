package perchline

import "errors"

// Typed errors returned by the perchline package. Callers map these to HTTP
// status codes (404 / 409 / 429 / 500).
var (
	// ErrLineNotFound is returned when a Line id does not exist or is hidden by
	// soft deletion at the API boundary.
	ErrLineNotFound = errors.New("line_not_found")
	// ErrLineConflict is returned when creating a Line with an existing id.
	ErrLineConflict = errors.New("line_conflict")
	// ErrOperatorNotFound is returned when an operator id does not exist.
	ErrOperatorNotFound = errors.New("operator_not_found")
	// ErrOperatorDisabled is returned when an operator exists but is disabled.
	ErrOperatorDisabled = errors.New("operator_disabled")
	// ErrOperatorConflict is returned when creating an operator that already exists.
	ErrOperatorConflict = errors.New("operator_conflict")
	// ErrQueueFull is returned when all workers are busy (429).
	ErrQueueFull = errors.New("queue_full")
	// ErrProviderNotFound is returned when a provider name does not exist in
	// the registry.
	ErrProviderNotFound = errors.New("provider_not_found")
	// ErrProviderConflict is returned when creating a provider that already exists.
	ErrProviderConflict = errors.New("provider_conflict")
	// ErrProviderInUse is returned when deleting a provider that operators still
	// reference (blocked so operators don't silently break).
	ErrProviderInUse = errors.New("provider_in_use")
	// ErrRunNotFound is returned when a run id does not exist.
	ErrRunNotFound = errors.New("run_not_found")
	// ErrRunConflict is returned when a run with the same id already exists.
	// InsertRun requires a fresh, never-used run id; a duplicate id is the
	// typed conflict sentinel, never a silent overwrite.
	ErrRunConflict = errors.New("run_conflict")
	// ErrRunTerminal is returned when a run is already terminal and cannot be stopped.
	ErrRunTerminal = errors.New("run_terminal")
)

// APIError is an error with a stable type and HTTP status, surfaced in the
// API error envelope.
type APIError struct {
	Type       string `json:"type"`
	Message    string `json:"message"`
	OperatorID string `json:"operator_id,omitempty"`
	LineID     string `json:"line_id,omitempty"`
}

func (e *APIError) Error() string { return e.Message }

// NewAPIError builds an APIError, wrapping a typed error when possible.
func NewAPIError(err error, status int, operatorID string) *APIError {
	msg := err.Error()
	typ := err.Error()
	switch {
	case errors.Is(err, ErrLineNotFound):
		typ = "line_not_found"
		msg = "line '" + operatorID + "' does not exist"
	case errors.Is(err, ErrLineConflict):
		typ = "line_conflict"
		msg = "line '" + operatorID + "' already exists"
	case errors.Is(err, ErrOperatorNotFound):
		typ = "operator_not_found"
		msg = "operator '" + operatorID + "' does not exist"
	case errors.Is(err, ErrOperatorDisabled):
		typ = "operator_disabled"
		msg = "operator '" + operatorID + "' is disabled"
	case errors.Is(err, ErrOperatorConflict):
		typ = "operator_conflict"
		msg = "operator '" + operatorID + "' already exists"
	case errors.Is(err, ErrProviderNotFound):
		typ = "provider_not_found"
		msg = "provider '" + operatorID + "' does not exist"
	case errors.Is(err, ErrProviderConflict):
		typ = "provider_conflict"
		msg = "provider '" + operatorID + "' already exists"
	case errors.Is(err, ErrProviderInUse):
		typ = "provider_in_use"
		// The concrete error lists the referencing operator ids; a bare
		// sentinel only yields the generic message.
		var inUse *ProviderInUseError
		if errors.As(err, &inUse) {
			msg = inUse.Error()
		} else {
			msg = "provider '" + operatorID + "' is referenced by one or more operators"
		}
	case errors.Is(err, ErrQueueFull):
		typ = "queue_full"
		msg = "all workers busy"
	case errors.Is(err, ErrRunNotFound):
		typ = "run_not_found"
		msg = "run '" + operatorID + "' does not exist"
	case errors.Is(err, ErrRunConflict):
		typ = "run_conflict"
		msg = "run '" + operatorID + "' already exists"
	case errors.Is(err, ErrRunTerminal):
		typ = "run_terminal"
		msg = "run '" + operatorID + "' is already terminal"
	}
	apiErr := &APIError{Type: typ, Message: msg}
	switch {
	case errors.Is(err, ErrOperatorNotFound), errors.Is(err, ErrOperatorDisabled), errors.Is(err, ErrOperatorConflict):
		apiErr.OperatorID = operatorID
	}
	return apiErr
}

// NewLineAPIError builds an error envelope for a Line resource. Existing
// callers of NewAPIError keep their original response shape.
func NewLineAPIError(err error, status int, lineID string) *APIError {
	apiErr := NewAPIError(err, status, lineID)
	apiErr.LineID = lineID
	return apiErr
}
