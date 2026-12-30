package perchline

// Entity views: the single owner of "what the assistant and the UI see" for
// each domain entity. Every serializable shape of an Operator, a Run
// reference, or a CustomProvider registry entry is declared and built here,
// so the HTTP layer and the chat tool layer call the same builders and no
// module can drift into its own shape for the same entity.

import (
	"context"
	"time"
)

// operatorResponse returns a copy of the operator safe to write to API clients: the
// webhook secret is server-only state and is never returned (see docs/api.md).
// The stored operator is untouched.
func operatorResponse(a *Operator) *Operator {
	if a == nil {
		return nil
	}
	cp := *a
	cp.WebhookSecret = ""
	return &cp
}

// runRef is a compact reference to an operator's most recent run.
type runRef struct {
	ID        string     `json:"id"`
	Status    string     `json:"status"`
	StartedAt *time.Time `json:"started_at,omitempty"`
}

// operatorView enriches an operator with live status for the listing endpoint: the
// number of runs active right now and the most recent run's state. It answers
// the "which operators are running" question in a single call.
type operatorView struct {
	Operator
	Running int     `json:"running"`
	LastRun *runRef `json:"last_run,omitempty"`
}

// operatorViews annotates each operator with live run status. It issues one query per
// operator for active runs and one for the latest run.
func (s *Server) operatorViews(ctx context.Context, operators []*Operator) []*operatorView {
	views := make([]*operatorView, 0, len(operators))
	for _, a := range operators {
		v := &operatorView{Operator: *operatorResponse(a)}
		if active, err := s.store.ListRuns(ctx, RunQuery{OperatorID: a.ID, Status: StatusRunning}); err == nil {
			v.Running = len(active)
		}
		if latest, err := s.store.ListRuns(ctx, RunQuery{OperatorID: a.ID, Limit: 1}); err == nil && len(latest) > 0 {
			r := latest[0]
			v.LastRun = &runRef{ID: r.ID, Status: r.Status, StartedAt: r.StartedAt}
		}
		views = append(views, v)
	}
	return views
}

// operatorBrief is the assistant-facing view of one operator: the listing
// metadata only. It never carries the prompt, model options, or webhook secret.
type operatorBrief struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Enabled  bool   `json:"enabled"`
	Source   string `json:"source"`
}

// operatorBriefs builds the assistant-facing brief of each operator, dropping
// nil records the same way the listing does.
func operatorBriefs(operators []*Operator) []operatorBrief {
	out := make([]operatorBrief, 0, len(operators))
	for _, a := range operators {
		if a == nil {
			continue
		}
		out = append(out, operatorBrief{ID: a.ID, Name: a.Name, Provider: a.Provider, Enabled: a.Enabled, Source: a.Source})
	}
	return out
}

// provBrief is the assistant-facing view of one registry entry. It carries the
// connection metadata and model list only — never API key values.
type provBrief struct {
	Name      string        `json:"name"`
	BaseURL   string        `json:"base_url"`
	API       string        `json:"api"`
	APIKeyEnv string        `json:"api_key_env"`
	Models    []CustomModel `json:"models"`
}

// provBriefs builds the assistant-facing brief of each registry entry.
func provBriefs(providers map[string]CustomProvider) []provBrief {
	out := make([]provBrief, 0, len(providers))
	for n, p := range providers {
		out = append(out, provBrief{Name: n, BaseURL: p.BaseURL, API: p.API, APIKeyEnv: p.APIKeyEnv, Models: p.Models})
	}
	return out
}

// providerView is the API view of one registry entry. InUseBy lists the ids
// of operators that reference it (empty for unused entries) — used by the UI to
// make delete-blocking legible.
type providerView struct {
	Name       string        `json:"name"`
	BaseURL    string        `json:"base_url"`
	API        string        `json:"api"`
	AuthHeader bool          `json:"auth_header,omitempty"`
	APIKeyEnv  string        `json:"api_key_env"`
	Models     []CustomModel `json:"models"`
	InUseBy    []string      `json:"in_use_by,omitempty"`
}

func providerViewFor(name string, p CustomProvider, operators []*Operator) providerView {
	var inUse []string
	for _, a := range operators {
		if resolveProviderForOperator(a.Provider, a.Model) == name {
			inUse = append(inUse, a.ID)
		}
	}
	if len(inUse) == 0 {
		inUse = nil
	}
	return providerView{
		Name:       name,
		BaseURL:    p.BaseURL,
		API:        p.API,
		AuthHeader: p.AuthHeader,
		APIKeyEnv:  p.APIKeyEnv,
		Models:     p.Models,
		InUseBy:    inUse,
	}
}
