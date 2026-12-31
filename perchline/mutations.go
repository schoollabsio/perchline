package perchline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ---- extracted mutation helpers ----
//
// These are the same operations the /v2 HTTP routes perform, factored into
// plain functions so the chat approval path (and tests) can reuse them
// without duplicating validation or side effects.
//
// The request-body → stored-shape merge and the entry validation live here
// exactly once: the REST routes (createProvider/updateProvider/...) and the
// proposal path (validateProposal/executeProposal) call the same helpers, so
// staging and execution always see byte-identical merge and validation.

// ValidationError marks an input-validation failure (bad schedule, bad
// provider reference, bad delegate targets, ...). Callers map it to HTTP 400.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func validationErrAt(err error) error {
	if err == nil {
		return nil
	}
	return &ValidationError{Msg: err.Error()}
}

// newCustomProvider builds a CustomProvider from a create request body. The
// provider name travels alongside (in providerIn.Name / the URL), not inside
// the struct. The env var name is stored trimmed, so what the registry holds
// is byte-identical to the name the rule validated.
func newCustomProvider(in providerIn) CustomProvider {
	return CustomProvider{
		BaseURL:    in.BaseURL,
		API:        in.API,
		AuthHeader: in.AuthHeader,
		APIKeyEnv:  strings.TrimSpace(in.APIKeyEnv),
		Models:     in.Models,
	}
}

// mergeProviderUpdate applies a providerUpdate hot-patch to a stored entry:
// fields present in the patch overwrite the stored value; absent keys (a nil
// pointer in the body) preserve it. It does not write to the store or
// validate — see providerValidationError and the callers.
func mergeProviderUpdate(existing *CustomProvider, in providerUpdate) CustomProvider {
	merged := *existing
	if in.BaseURL != nil {
		merged.BaseURL = *in.BaseURL
	}
	if in.API != nil {
		merged.API = *in.API
	}
	if in.AuthHeader != nil {
		merged.AuthHeader = *in.AuthHeader
	}
	if in.APIKeyEnv != nil {
		// The patch is trimmed where it becomes a stored entry, so the value the
		// registry holds is byte-identical to the name the rule validated.
		merged.APIKeyEnv = strings.TrimSpace(*in.APIKeyEnv)
	}
	if in.Models != nil {
		merged.Models = *in.Models
	}
	return merged
}

// providerValidationError validates one provider entry and returns the joined
// problems as a *ValidationError, or nil when the entry is valid.
func providerValidationError(name string, p CustomProvider) error {
	if problems := ProviderEntryProblems(name, p, ""); len(problems) > 0 {
		return &ValidationError{Msg: strings.Join(problems, "; ")}
	}
	return nil
}

// createOperator applies a create-or-update: validates (schedule, provider,
// delegate targets) then writes to the store. Returns created=true when the
// operator is new.
func (s *Server) createOperator(ctx context.Context, a *Operator) (created bool, err error) {
	a.ID = strings.TrimSpace(a.ID)
	a.LineID = strings.TrimSpace(a.LineID)
	// The id rule is the one rule both routed resources share, applied here and
	// on every other operator path: an id a client can store must be an id the
	// item routes can address back.
	if err := operatorIDProblem(a.ID); err != nil {
		return false, err
	}
	// deleted_at is a server-managed field, not request input: the create path
	// never carries the delete marker, so a body cannot create a row that is
	// already hidden from every listing. The same rule createLine enforces.
	a.DeletedAt = nil
	if a.Schedule != nil {
		if err := ValidateSchedule(a.Schedule); err != nil {
			return false, validationErrAt(err)
		}
		if a.Schedule.IsEmpty() {
			a.Schedule = nil
		}
	}
	if err := s.checkOperatorProviderModel(ctx, a.Provider, a.Model); err != nil {
		return false, err
	}
	// An operator may only declare env var names the rule accepts — the same
	// rule the secrets routes and the provider registry enforce.
	if err := validateEnvVarNames("permissions.env", a.Permissions.Env); err != nil {
		return false, validationErrAt(err)
	}
	// The stored list is the validated list: surrounding whitespace is trimmed
	// here, the one place the request becomes a stored entry, so the names
	// reaching launch time are byte-identical to the ones the rule accepted.
	a.Permissions.Env = normalizeEnvVarNames(a.Permissions.Env)
	a.Source = SourceAPI
	if err := s.validateDelegateTargets(ctx, a.ID, a.DelegateTargets); err != nil {
		return false, validationErrAt(err)
	}
	if err := s.validateOperatorLine(ctx, a.LineID); err != nil {
		return false, err
	}
	now := time.Now().UTC()

	existing, err := s.store.GetOperator(ctx, a.ID)
	if err != nil && !errors.Is(err, ErrOperatorNotFound) {
		return false, err
	}
	if existing != nil && existing.Deleted() {
		return false, ErrOperatorNotFound
	}
	if existing == nil {
		a.CreatedAt = now
		a.UpdatedAt = now
		if err := s.store.CreateOperator(ctx, a); err != nil {
			return false, err
		}
		return true, nil
	}
	a.CreatedAt = existing.CreatedAt
	a.UpdatedAt = now
	if err := s.store.UpdateOperator(ctx, a); err != nil {
		return false, err
	}
	return false, nil
}

// checkOperatorProviderModel verifies an operator's provider/model pair against
// the shared registry, returning the joined problems as a *ValidationError
// (or a registry-load error), or nil when the pair is valid.
func (s *Server) checkOperatorProviderModel(ctx context.Context, provider, model string) error {
	registry, err := s.registryFor(ctx)
	if err != nil {
		return err
	}
	if problems := ProviderProblems(registry, provider, model); len(problems) > 0 {
		return &ValidationError{Msg: strings.Join(problems, "; ")}
	}
	return nil
}

// mergeOperatorUpdate applies an operatorUpdate hot-patch to a stored
// operator: fields present in the patch overwrite the stored value; absent
// keys are preserved. rawBody is the exact request body, needed to
// distinguish a "schedule" key that is absent from one that is explicitly
// null (null clears the schedule; an absent key preserves it). Returns a
// *ValidationError when the patch carries an invalid schedule. It does not
// write to the store.
func mergeOperatorUpdate(existing *Operator, in operatorUpdate, rawBody []byte) (*Operator, error) {
	a := *existing
	var probe map[string]any
	_ = json.Unmarshal(rawBody, &probe)
	schedulePresent := false
	scheduleIsNull := false
	if v, ok := probe["schedule"]; ok {
		schedulePresent = true
		scheduleIsNull = v == nil
	}
	lineIDPresent := false
	lineIDIsNull := false
	if v, ok := probe["line_id"]; ok {
		lineIDPresent = true
		lineIDIsNull = v == nil
	}

	if in.Name != nil {
		a.Name = *in.Name
	}
	if in.Description != nil {
		a.Description = *in.Description
	}
	if in.Prompt != nil {
		a.Prompt = *in.Prompt
	}
	if in.Model != nil {
		a.Model = *in.Model
	}
	if in.Provider != nil {
		a.Provider = *in.Provider
	}
	if in.MaxRuntime != nil {
		a.MaxRuntime = *in.MaxRuntime
	}
	if in.MaxRounds != nil {
		a.MaxRounds = *in.MaxRounds
	}
	if in.Enabled != nil {
		a.Enabled = *in.Enabled
	}
	if in.ModelOpts != nil {
		a.ModelOpts = *in.ModelOpts
	}
	if in.Permissions != nil {
		a.Permissions = *in.Permissions
	}
	if in.Imports != nil {
		a.Imports = *in.Imports
	}
	if schedulePresent {
		if scheduleIsNull {
			a.Schedule = nil
		} else {
			if in.Schedule == nil {
				in.Schedule = &Schedule{}
			}
			if err := ValidateSchedule(in.Schedule); err != nil {
				return nil, validationErrAt(err)
			}
			if in.Schedule.IsEmpty() {
				a.Schedule = nil
			} else {
				a.Schedule = in.Schedule
			}
		}
	}
	if in.DelegateTargets != nil {
		a.DelegateTargets = *in.DelegateTargets
	}
	if in.WebhookSecret != nil {
		a.WebhookSecret = *in.WebhookSecret
	}
	if lineIDPresent {
		if lineIDIsNull {
			a.LineID = ""
		} else if in.LineID != nil {
			a.LineID = *in.LineID
		}
	}
	return &a, nil
}

// updateOperator applies a hot-patch to an existing operator. rawBody is the exact
// request body (needed to distinguish "schedule absent" from "schedule null").
func (s *Server) updateOperator(ctx context.Context, id string, in operatorUpdate, rawBody []byte) (*Operator, error) {
	// The id rule is checked before the read, the same way the Line paths do it:
	// an id this route cannot address back is a bad request, not a missing record.
	if err := operatorIDProblem(id); err != nil {
		return nil, err
	}
	existing, err := s.store.GetOperator(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing.Deleted() {
		return nil, ErrOperatorNotFound
	}
	a, err := mergeOperatorUpdate(existing, in, rawBody)
	if err != nil {
		return nil, err
	}
	a.LineID = strings.TrimSpace(a.LineID)
	if err := s.validateOperatorLine(ctx, a.LineID); err != nil {
		return nil, err
	}
	if err := s.checkOperatorProviderModel(ctx, a.Provider, a.Model); err != nil {
		return nil, err
	}
	if err := s.validateDelegateTargets(ctx, id, a.DelegateTargets); err != nil {
		return nil, validationErrAt(err)
	}
	// Same rule on the hot-patch path: a name the secrets routes would reject is
	// rejected here too, and the stored list is the validated list — trimmed, so
	// the names reaching launch time are byte-identical to the ones the rule
	// accepted.
	if err := validateEnvVarNames("permissions.env", a.Permissions.Env); err != nil {
		return nil, validationErrAt(err)
	}
	a.Permissions.Env = normalizeEnvVarNames(a.Permissions.Env)
	a.ID = id
	a.Source = SourceAPI
	a.UpdatedAt = time.Now().UTC()

	if err := s.store.UpdateOperator(ctx, a); err != nil {
		return nil, err
	}
	return a, nil
}

// deleteOperator soft-deletes one operator. The id rule is the same one the
// create and update paths enforce, checked before the delete is applied.
func (s *Server) deleteOperator(ctx context.Context, id string) error {
	if err := operatorIDProblem(id); err != nil {
		return err
	}
	return s.store.DeleteOperator(ctx, id)
}

// createProvider validates and creates a shared provider entry.
func (s *Server) createProvider(ctx context.Context, name string, p CustomProvider) error {
	if err := validProviderName(name); err != nil {
		return validationErrAt(err)
	}
	if err := providerValidationError(name, p); err != nil {
		return err
	}
	return s.store.CreateProvider(ctx, name, p)
}

// updateProvider hot-patches an existing provider entry.
func (s *Server) updateProvider(ctx context.Context, name string, in providerUpdate) (*CustomProvider, error) {
	existing, err := s.store.GetProvider(ctx, name)
	if err != nil {
		return nil, err
	}
	merged := mergeProviderUpdate(existing, in)
	if err := providerValidationError(name, merged); err != nil {
		return nil, err
	}
	if err := s.store.UpdateProvider(ctx, name, merged); err != nil {
		return nil, err
	}
	return &merged, nil
}

// ProviderInUseError is returned by deleteProvider when operators still reference
// the provider. Referencing lists the operator ids.
type ProviderInUseError struct {
	Name        string
	Referencing []string
}

func (e *ProviderInUseError) Error() string {
	return fmt.Sprintf("provider %q is referenced by %d operator(s): %s", e.Name, len(e.Referencing), strings.Join(e.Referencing, ", "))
}

// Is makes errors.Is(err, ErrProviderInUse) match this concrete error, so
// status mapping and error-type handling treat it as the typed sentinel
// without a caller-side type switch.
func (e *ProviderInUseError) Is(target error) bool { return target == ErrProviderInUse }

// deleteProvider removes a provider. Returns a *ProviderInUseError when
// operators still reference it.
func (s *Server) deleteProvider(ctx context.Context, name string) error {
	if _, err := s.store.GetProvider(ctx, name); err != nil {
		return err
	}
	operators, err := s.store.ListOperators(ctx, ListOpts{})
	if err != nil {
		return err
	}
	var referencing []string
	for _, a := range operators {
		if a == nil {
			continue
		}
		if resolveProviderForOperator(a.Provider, a.Model) == name {
			referencing = append(referencing, a.ID)
		}
	}
	if len(referencing) > 0 {
		sort.Strings(referencing)
		return &ProviderInUseError{Name: name, Referencing: referencing}
	}
	return s.store.DeleteProvider(ctx, name)
}
