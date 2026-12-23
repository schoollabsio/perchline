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
// These are the same operations the /v1 HTTP routes perform, factored into
// plain functions so the chat approval path (and tests) can reuse them
// without duplicating validation or side effects.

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

// createAgent applies a create-or-update: validates (schedule, provider,
// delegate targets) then writes to the store. Returns created=true when the
// agent is new.
func (s *Server) createAgent(ctx context.Context, a *Agent) (created bool, err error) {
	a.ID = strings.TrimSpace(a.ID)
	if a.ID == "" {
		return false, &ValidationError{Msg: "operator id is required"}
	}
	if a.Schedule != nil {
		if err := ValidateSchedule(a.Schedule); err != nil {
			return false, validationErrAt(err)
		}
		if a.Schedule.IsEmpty() {
			a.Schedule = nil
		}
	}
	registry, err := s.registryFor(ctx)
	if err != nil {
		return false, err
	}
	if problems := ProviderProblems(registry, a.Provider, a.Model); len(problems) > 0 {
		return false, &ValidationError{Msg: strings.Join(problems, "; ")}
	}
	a.Source = SourceAPI
	if err := s.validateDelegateTargets(ctx, a.ID, a.DelegateTargets); err != nil {
		return false, validationErrAt(err)
	}
	now := time.Now().UTC()

	existing, err := s.store.GetAgent(ctx, a.ID)
	if err != nil && !errors.Is(err, ErrAgentNotFound) {
		return false, err
	}
	if existing != nil && existing.Deleted() {
		return false, ErrAgentNotFound
	}
	if existing == nil {
		a.CreatedAt = now
		a.UpdatedAt = now
		if err := s.store.CreateAgent(ctx, a); err != nil {
			return false, err
		}
		return true, nil
	}
	a.CreatedAt = existing.CreatedAt
	a.UpdatedAt = now
	if err := s.store.UpdateAgent(ctx, a); err != nil {
		return false, err
	}
	return false, nil
}

// updateAgent applies a hot-patch to an existing agent. rawBody is the exact
// request body (needed to distinguish "schedule absent" from "schedule null").
func (s *Server) updateAgent(ctx context.Context, id string, in agentUpdate, rawBody []byte) (*Agent, error) {
	existing, err := s.store.GetAgent(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing.Deleted() {
		return nil, ErrAgentNotFound
	}

	var probe map[string]any
	_ = json.Unmarshal(rawBody, &probe)
	schedulePresent := false
	scheduleIsNull := false
	if v, ok := probe["schedule"]; ok {
		schedulePresent = true
		scheduleIsNull = v == nil
	}

	a := *existing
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

	registry, err := s.registryFor(ctx)
	if err != nil {
		return nil, err
	}
	if problems := ProviderProblems(registry, a.Provider, a.Model); len(problems) > 0 {
		return nil, &ValidationError{Msg: strings.Join(problems, "; ")}
	}
	if err := s.validateDelegateTargets(ctx, id, a.DelegateTargets); err != nil {
		return nil, validationErrAt(err)
	}
	a.ID = id
	a.Source = SourceAPI
	a.UpdatedAt = time.Now().UTC()

	if err := s.store.UpdateAgent(ctx, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// deleteAgent soft-deletes one agent.
func (s *Server) deleteAgent(ctx context.Context, id string) error {
	return s.store.DeleteAgent(ctx, id)
}

// createProvider validates and creates a shared provider entry.
func (s *Server) createProvider(ctx context.Context, name string, p CustomProvider) error {
	if err := validProviderName(name); err != nil {
		return validationErrAt(err)
	}
	if problems := ProviderEntryProblems(name, p, ""); len(problems) > 0 {
		return &ValidationError{Msg: strings.Join(problems, "; ")}
	}
	return s.store.CreateProvider(ctx, name, p)
}

// updateProvider hot-patches an existing provider entry.
func (s *Server) updateProvider(ctx context.Context, name string, in providerUpdate) (*CustomProvider, error) {
	existing, err := s.store.GetProvider(ctx, name)
	if err != nil {
		return nil, err
	}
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
		merged.APIKeyEnv = *in.APIKeyEnv
	}
	if in.Models != nil {
		merged.Models = *in.Models
	}
	if problems := ProviderEntryProblems(name, merged, ""); len(problems) > 0 {
		return nil, &ValidationError{Msg: strings.Join(problems, "; ")}
	}
	if err := s.store.UpdateProvider(ctx, name, merged); err != nil {
		return nil, err
	}
	return &merged, nil
}

// ProviderInUseError is returned by deleteProvider when agents still reference
// the provider. Referencing lists the agent ids.
type ProviderInUseError struct {
	Name        string
	Referencing []string
}

func (e *ProviderInUseError) Error() string {
	return fmt.Sprintf("provider %q is referenced by %d operator(s): %s", e.Name, len(e.Referencing), strings.Join(e.Referencing, ", "))
}

// deleteProvider removes a provider. Returns a *ProviderInUseError when
// agents still reference it.
func (s *Server) deleteProvider(ctx context.Context, name string) error {
	if _, err := s.store.GetProvider(ctx, name); err != nil {
		return err
	}
	agents, err := s.store.ListAgents(ctx, ListOpts{})
	if err != nil {
		return err
	}
	var referencing []string
	for _, a := range agents {
		if a == nil {
			continue
		}
		if resolveProviderForAgent(a.Provider, a.Model) == name {
			referencing = append(referencing, a.ID)
		}
	}
	if len(referencing) > 0 {
		sort.Strings(referencing)
		return &ProviderInUseError{Name: name, Referencing: referencing}
	}
	return s.store.DeleteProvider(ctx, name)
}
