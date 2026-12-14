package perchline

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// Handler returns the HTTP API router for the server, wired to the spec's
// /v1 paths (see spec §5). All endpoints are JSON. Errors use the
// {"error": {...}} envelope (see errors.go) with a status code derived from
// the typed error.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(middleware.RealIP)
	r.Use(middleware.RequestID)

	r.Get("/v1/health", s.handleHealth)
	r.Get("/v1/stats", s.handleStats)

	r.Post("/v1/reload", s.handleReload)

	r.Post("/v1/agents", s.handleCreateAgent)
	r.Get("/v1/agents", s.handleListAgents)
	r.Put("/v1/agents/{id}", s.handleUpdateAgent)
	r.Delete("/v1/agents/{id}", s.handleDeleteAgent)
	r.Get("/v1/agents/{id}", s.handleGetAgent)
	r.Post("/v1/agents/{id}/invoke", s.handleInvokeAgent)
	r.Post("/v1/agents/{id}/delegate", s.handleDelegateAgent)
	r.Post("/v1/webhooks/{id}", s.handleWebhook)

	r.Get("/v1/providers", s.handleListProviders)
	r.Post("/v1/providers", s.handleCreateProvider)
	r.Get("/v1/providers/{name}", s.handleGetProvider)
	r.Put("/v1/providers/{name}", s.handleUpdateProvider)
	r.Delete("/v1/providers/{name}", s.handleDeleteProvider)

	r.Get("/v1/secrets", s.handleListSecrets)
	r.Put("/v1/secrets/{name}", s.handlePutSecret)
	r.Delete("/v1/secrets/{name}", s.handleDeleteSecret)

	r.Get("/v1/agents/{id}/runs", s.handleListAgentRuns)
	r.Get("/v1/runs/{id}", s.handleGetRun)
	r.Get("/v1/runs/{id}/events", s.handleListEvents)
	r.Get("/v1/runs/{id}/session.jsonl", s.handleSessionJSONL)
	r.Get("/v1/runs/{id}/stream", s.handleStreamRun)
	r.Post("/v1/runs/{id}/stop", s.handleStopRun)
	r.Get("/v1/runs", s.handleListRuns)

	// The embedded SPA: serves /, assets, and /components (dev mode only).
	s.registerUI(r)

	return r
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// agentResponse returns a copy of the agent safe to write to API clients: the
// webhook secret is server-only state and is never returned (see docs/api.md).
// The stored agent is untouched.
func agentResponse(a *Agent) *Agent {
	if a == nil {
		return nil
	}
	cp := *a
	cp.WebhookSecret = ""
	return &cp
}

// apiErrorBody is the spec §5 error envelope: {"error": {type,message,agent_id}}.
type apiErrorBody struct {
	Error *APIError `json:"error"`
}

// writeErr writes the spec error envelope for a typed error.
func writeErr(w http.ResponseWriter, status int, err error, agentID string) {
	writeJSON(w, status, apiErrorBody{Error: NewAPIError(err, status, agentID)})
}

// writeAPIError maps a typed error to an HTTP status and writes the error
// envelope.
func (s *Server) writeAPIError(w http.ResponseWriter, err error, agentID string) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrAgentNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrAgentConflict), errors.Is(err, ErrAgentDisabled):
		status = http.StatusConflict
	case errors.Is(err, ErrProviderNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrProviderConflict), errors.Is(err, ErrProviderInUse):
		status = http.StatusConflict
	case errors.Is(err, ErrQueueFull):
		status = http.StatusTooManyRequests
	case errors.Is(err, ErrRunNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrRunTerminal):
		status = http.StatusConflict
	}
	writeErr(w, status, err, agentID)
}

// --- health / stats ---

func (s *Server) handleHealth(w http.ResponseWriter, req *http.Request) {
	agents, err := s.store.ListAgents(req.Context(), ListOpts{})
	agentCount := 0
	if err == nil {
		agentCount = len(agents)
	}
	execution := s.opts.Execution
	if execution == "" {
		execution = "in-process"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"agents":    agentCount,
		"running":   s.running.Load(),
		"execution": execution,
	})
}

func (s *Server) handleStats(w http.ResponseWriter, req *http.Request) {
	// completed_today and cost_today aggregate runs since the start of the
	// day (UTC). A generous limit keeps this a single query for v1.
	today := time.Now().UTC().Format("2006-01-02")
	runs, err := s.store.ListRuns(req.Context(), RunQuery{Since: today, Limit: 10_000})
	if err != nil {
		s.writeAPIError(w, err, "")
		return
	}
	var completedToday int
	var costToday float64
	for _, r := range runs {
		if r.Status == StatusOK {
			completedToday++
		}
		costToday += r.CostUSD
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"running":         s.running.Load(),
		"queued":          s.queued.Load(),
		"completed_today": completedToday,
		"cost_today_usd":  costToday,
	})
}

func (s *Server) handleReload(w http.ResponseWriter, req *http.Request) {
	res, err := s.Reload(req.Context())
	if err != nil {
		s.writeAPIError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// syncYAMLSnapshot rewrites the canonical agents.yaml snapshot after a
// mutation. Failures are logged and never fail the API write — the file is a
// convenience mirror of the store.
func (s *Server) syncYAMLSnapshot(ctx context.Context) {
	if _, err := s.SyncAgentsFile(ctx); err != nil {
		logfErr("perchline: agents.yaml sync failed: %v", err)
	}
}

// agentIn is the request body for POST /v1/agents (create-or-update).
type agentIn struct {
	Agent `json:",inline"`
}

// agentUpdate is the request body for PUT /v1/agents/{id}: every field is a
// raw pointer so an absent key preserves the stored value (hot-patch) instead
// of zeroing it.
type agentUpdate struct {
	Name            *string            `json:"name"`
	Description     *string            `json:"description"`
	Prompt          *string            `json:"prompt"`
	Model           *string            `json:"model"`
	Provider        *string            `json:"provider"`
	MaxRuntime      *string            `json:"max_runtime"`
	MaxRounds       *int               `json:"max_rounds"`
	Enabled         *bool              `json:"enabled"`
	ModelOpts       *ModelOpts         `json:"model_opts"`
	Permissions     *Perms             `json:"permissions"`
	Imports         *map[string]string `json:"imports"`
	Schedule        *Schedule          `json:"schedule"`
	WebhookSecret   *string            `json:"webhook_secret"`
	DelegateTargets *[]string          `json:"delegate_targets"`
}

// registryFor loads the shared provider registry for validation paths.
func (s *Server) registryFor(ctx context.Context) (map[string]CustomProvider, error) {
	return s.store.ListProviders(ctx)
}

// handleCreateAgent creates an agent or, if the id already exists, updates
// it (create-or-update), mirroring the YAML reload reconcile.
func (s *Server) handleCreateAgent(w http.ResponseWriter, req *http.Request) {
	var in agentIn
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err, "")
		return
	}
	a := in.Agent
	if a.ID == "" {
		err := errors.New("agent id is required")
		writeErr(w, http.StatusBadRequest, err, "")
		return
	}
	// Validate the schedule up front so a bad arm is rejected at write time
	// instead of being silently dropped by the scheduler. An empty schedule
	// (neither cron nor interval) normalizes to nil — "no schedule".
	if a.Schedule != nil {
		if err := ValidateSchedule(a.Schedule); err != nil {
			writeErr(w, http.StatusBadRequest, err, a.ID)
			return
		}
		if a.Schedule.IsEmpty() {
			a.Schedule = nil
		}
	}
	// A custom-provider agent must reference a valid entry in the shared
	// registry (for its explicit or inferred provider). Reject the write otherwise.
	registry, err := s.registryFor(req.Context())
	if err != nil {
		s.writeAPIError(w, err, a.ID)
		return
	}
	if problems := ProviderProblems(registry, a.Provider, a.Model); len(problems) > 0 {
		writeErr(w, http.StatusBadRequest, errors.New(strings.Join(problems, "; ")), a.ID)
		return
	}
	a.Source = SourceAPI
	if err := s.validateDelegateTargets(req.Context(), a.ID, a.DelegateTargets); err != nil {
		writeErr(w, http.StatusBadRequest, err, a.ID)
		return
	}
	now := time.Now().UTC()

	created := false
	existing, err := s.store.GetAgent(req.Context(), a.ID)
	if err != nil && !errors.Is(err, ErrAgentNotFound) {
		s.writeAPIError(w, err, a.ID)
		return
	}
	if existing != nil && existing.Deleted() {
		// Soft-deleted: the agent is invisible and must not be resurrected via create.
		s.writeAPIError(w, ErrAgentNotFound, a.ID)
		return
	}
	if existing == nil {
		a.CreatedAt = now
		a.UpdatedAt = now
		if err := s.store.CreateAgent(req.Context(), &a); err != nil {
			s.writeAPIError(w, err, a.ID)
			return
		}
		created = true
	} else {
		a.CreatedAt = existing.CreatedAt
		a.UpdatedAt = now
		if err := s.store.UpdateAgent(req.Context(), &a); err != nil {
			s.writeAPIError(w, err, a.ID)
			return
		}
	}
	s.rearmSchedules(req.Context())
	s.syncYAMLSnapshot(req.Context())
	if created {
		writeJSON(w, http.StatusCreated, agentResponse(&a))
	} else {
		writeJSON(w, http.StatusOK, agentResponse(&a))
	}
}

// runRef is a compact reference to an agent's most recent run.
type runRef struct {
	ID        string     `json:"id"`
	Status    string     `json:"status"`
	StartedAt *time.Time `json:"started_at,omitempty"`
}

// agentView enriches an agent with live status for the listing endpoint: the
// number of runs active right now and the most recent run's state. It answers
// the "which agents are running" question in a single call.
type agentView struct {
	Agent
	Running int     `json:"running"`
	LastRun *runRef `json:"last_run,omitempty"`
}

// agentViews annotates each agent with live run status. It issues one query per
// agent for active runs and one for the latest run.
func (s *Server) agentViews(ctx context.Context, agents []*Agent) []*agentView {
	views := make([]*agentView, 0, len(agents))
	for _, a := range agents {
		v := &agentView{Agent: *agentResponse(a)}
		if active, err := s.store.ListRuns(ctx, RunQuery{AgentID: a.ID, Status: StatusRunning}); err == nil {
			v.Running = len(active)
		}
		if latest, err := s.store.ListRuns(ctx, RunQuery{AgentID: a.ID, Limit: 1}); err == nil && len(latest) > 0 {
			r := latest[0]
			v.LastRun = &runRef{ID: r.ID, Status: r.Status, StartedAt: r.StartedAt}
		}
		views = append(views, v)
	}
	return views
}

func (s *Server) handleListAgents(w http.ResponseWriter, req *http.Request) {
	opts := ListOpts{}
	if v := req.URL.Query().Get("enabled"); v != "" {
		enabled := v == "true" || v == "1"
		opts.Enabled = &enabled
	}
	if v := req.URL.Query().Get("scheduled"); v != "" {
		scheduled := v == "true" || v == "1"
		opts.Scheduled = &scheduled
	}
	agents, err := s.store.ListAgents(req.Context(), opts)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err, "")
		return
	}
	if agents == nil {
		agents = []*Agent{}
	}
	writeJSON(w, http.StatusOK, s.agentViews(req.Context(), agents))
}

// handleUpdateAgent hot-patches an existing agent (spec: PUT — "hot-patch").
// Fields present in the body overwrite the stored value; absent fields are
// preserved. The id always comes from the URL and the source is always "api".
// 404 if the agent does not exist.
func (s *Server) handleUpdateAgent(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")

	existing, err := s.store.GetAgent(req.Context(), id)
	if err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	if existing.Deleted() {
		s.writeAPIError(w, ErrAgentNotFound, id)
		return
	}

	rawBody, err := io.ReadAll(req.Body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err, id)
		return
	}
	var in agentUpdate
	if err := json.Unmarshal(rawBody, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err, id)
		return
	}
	// Distinguish a missing schedule key (preserve the stored schedule) from an
	// explicit null (clear it) with a probe: absent → preserve, null → clear,
	// object → validate and apply.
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
			if in.Schedule == nil { // object failed decode — defensive
				in.Schedule = &Schedule{}
			}
			if err := ValidateSchedule(in.Schedule); err != nil {
				writeErr(w, http.StatusBadRequest, err, id)
				return
			}
			if in.Schedule.IsEmpty() {
				a.Schedule = nil // empty object clears the schedule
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
	registry, err := s.registryFor(req.Context())
	if err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	if problems := ProviderProblems(registry, a.Provider, a.Model); len(problems) > 0 {
		writeErr(w, http.StatusBadRequest, errors.New(strings.Join(problems, "; ")), id)
		return
	}
	if err := s.validateDelegateTargets(req.Context(), id, a.DelegateTargets); err != nil {
		writeErr(w, http.StatusBadRequest, err, id)
		return
	}
	a.ID = id
	a.Source = SourceAPI
	a.CreatedAt = existing.CreatedAt
	a.UpdatedAt = time.Now().UTC()

	if err := s.store.UpdateAgent(req.Context(), &a); err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	s.rearmSchedules(req.Context())
	s.syncYAMLSnapshot(req.Context())
	writeJSON(w, http.StatusOK, agentResponse(&a))
}

// --- providers ---

// providerView is the API view of one registry entry. InUseBy lists the ids
// of agents that reference it (empty for unused entries) — used by the UI to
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

func providerViewFor(name string, p CustomProvider, agents []*Agent) providerView {
	var inUse []string
	for _, a := range agents {
		if resolveProviderForAgent(a.Provider, a.Model) == name {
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

// validProviderName enforces the name contract: a slug-like name (lowercase
// letters, digits, dot, underscore, dash) that is not a built-in provider.
// It becomes the key in models.json and the string agents reference.
func validProviderName(name string) error {
	if name == "" {
		return errors.New("provider name is required")
	}
	if len(name) > 64 {
		return errors.New("provider name must be at most 64 characters")
	}
	for _, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-'
		if !ok {
			return fmt.Errorf("provider name may contain only lowercase letters, digits, '.', '_' and '-'")
		}
	}
	if _, builtin := ProviderEnvVar(name); builtin {
		return fmt.Errorf("provider name %q is a built-in (%s) — pick another name for the custom entry", name, name)
	}
	return nil
}

// providerIn is the request body for POST /v1/providers: the name comes in the
// body, every field is required (a provider is defined once, in full).
type providerIn struct {
	Name       string        `json:"name"`
	BaseURL    string        `json:"base_url"`
	API        string        `json:"api"`
	AuthHeader bool          `json:"auth_header"`
	APIKeyEnv  string        `json:"api_key_env"`
	Models     []CustomModel `json:"models"`
}

func (s *Server) handleListProviders(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	providers, err := s.store.ListProviders(ctx)
	if err != nil {
		s.writeAPIError(w, err, "")
		return
	}
	agents, err := s.store.ListAgents(ctx, ListOpts{})
	if err != nil {
		s.writeAPIError(w, err, "")
		return
	}
	names := make([]string, 0, len(providers))
	for name := range providers {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]providerView, 0, len(names))
	for _, name := range names {
		out = append(out, providerViewFor(name, providers[name], agents))
	}
	writeJSON(w, http.StatusOK, struct {
		Providers []providerView `json:"providers"`
	}{Providers: out})
}

func (s *Server) handleCreateProvider(w http.ResponseWriter, req *http.Request) {
	var in providerIn
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err, "")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if err := validProviderName(in.Name); err != nil {
		writeErr(w, http.StatusBadRequest, err, in.Name)
		return
	}
	p := CustomProvider{
		BaseURL:    in.BaseURL,
		API:        in.API,
		AuthHeader: in.AuthHeader,
		APIKeyEnv:  in.APIKeyEnv,
		Models:     in.Models,
	}
	// Validate the entry itself (no agent context — no model check).
	if problems := ProviderEntryProblems(in.Name, p, ""); len(problems) > 0 {
		writeErr(w, http.StatusBadRequest, errors.New(strings.Join(problems, "; ")), in.Name)
		return
	}
	ctx := req.Context()
	if err := s.store.CreateProvider(ctx, in.Name, p); err != nil {
		s.writeAPIError(w, err, in.Name)
		return
	}
	agents, err := s.store.ListAgents(ctx, ListOpts{})
	if err != nil {
		s.writeAPIError(w, err, in.Name)
		return
	}
	s.syncYAMLSnapshot(req.Context())
	writeJSON(w, http.StatusCreated, providerViewFor(in.Name, p, agents))
}

func (s *Server) handleGetProvider(w http.ResponseWriter, req *http.Request) {
	name := strings.TrimSpace(chi.URLParam(req, "name"))
	ctx := req.Context()
	p, err := s.store.GetProvider(ctx, name)
	if err != nil {
		s.writeAPIError(w, err, name)
		return
	}
	agents, err := s.store.ListAgents(ctx, ListOpts{})
	if err != nil {
		s.writeAPIError(w, err, name)
		return
	}
	writeJSON(w, http.StatusOK, providerViewFor(name, *p, agents))
}

// providerUpdate is the request body for PUT /v1/providers/{name}: every field
// is a raw pointer so an absent key preserves the stored value (hot-patch).
type providerUpdate struct {
	BaseURL    *string        `json:"base_url"`
	API        *string        `json:"api"`
	AuthHeader *bool          `json:"auth_header"`
	APIKeyEnv  *string        `json:"api_key_env"`
	Models     *[]CustomModel `json:"models"`
}

func (s *Server) handleUpdateProvider(w http.ResponseWriter, req *http.Request) {
	name := strings.TrimSpace(chi.URLParam(req, "name"))
	ctx := req.Context()
	existing, err := s.store.GetProvider(ctx, name)
	if err != nil {
		s.writeAPIError(w, err, name)
		return
	}
	var in providerUpdate
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err, name)
		return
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
		writeErr(w, http.StatusBadRequest, errors.New(strings.Join(problems, "; ")), name)
		return
	}
	if err := s.store.UpdateProvider(ctx, name, merged); err != nil {
		s.writeAPIError(w, err, name)
		return
	}
	agents, err := s.store.ListAgents(ctx, ListOpts{})
	if err != nil {
		s.writeAPIError(w, err, name)
		return
	}
	s.syncYAMLSnapshot(req.Context())
	writeJSON(w, http.StatusOK, providerViewFor(name, merged, agents))
}

func (s *Server) handleDeleteProvider(w http.ResponseWriter, req *http.Request) {
	name := strings.TrimSpace(chi.URLParam(req, "name"))
	ctx := req.Context()
	if _, err := s.store.GetProvider(ctx, name); err != nil {
		s.writeAPIError(w, err, name)
		return
	}
	// Block the delete while any agent references the provider — the agent
	// would silently break. Return the referencing agents so the UI can tell
	// the user exactly what to fix.
	agents, err := s.store.ListAgents(ctx, ListOpts{})
	if err != nil {
		s.writeAPIError(w, err, name)
		return
	}
	var referencing []string
	for _, a := range agents {
		if resolveProviderForAgent(a.Provider, a.Model) == name {
			referencing = append(referencing, a.ID)
		}
	}
	if len(referencing) > 0 {
		sort.Strings(referencing)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(apiErrorBody{Error: &APIError{
			Type:    "provider_in_use",
			Message: fmt.Sprintf("provider %q is referenced by %d agent(s): %s", name, len(referencing), strings.Join(referencing, ", ")),
			AgentID: name,
		}})
		return
	}
	if err := s.store.DeleteProvider(ctx, name); err != nil {
		s.writeAPIError(w, err, name)
		return
	}
	s.syncYAMLSnapshot(ctx)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteAgent(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	if err := s.store.DeleteAgent(req.Context(), id); err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	s.rearmSchedules(req.Context())
	s.syncYAMLSnapshot(req.Context())
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetAgent(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	a, err := s.store.GetAgent(req.Context(), id)
	if err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	if a.Deleted() {
		s.writeAPIError(w, ErrAgentNotFound, id)
		return
	}
	writeJSON(w, http.StatusOK, agentResponse(a))
}

// validateDelegateTargets checks a whitelist of delegate targets: each must exist,
// not be soft-deleted, and not be the agent itself (a self-invocation would recurse).
func (s *Server) validateDelegateTargets(ctx context.Context, id string, targets []string) error {
	for _, target := range targets {
		if target == "" {
			return errors.New("delegate_targets must not contain empty ids")
		}
		if target == id {
			return fmt.Errorf("agent %q cannot delegate to itself", id)
		}
		a, err := s.store.GetAgent(ctx, target)
		if err != nil {
			return fmt.Errorf("delegate target %q not found", target)
		}
		if a.Deleted() {
			return fmt.Errorf("delegate target %q has been deleted", target)
		}
	}
	return nil
}

// handleDelegateAgent enqueues a delegated run of the target agent (id from the
// URL) and records the run's trigger as "delegate" — the caller agent invokes this
// route to hand a piece of work to another agent. It is the server-side whitelist
// enforcement point (the extension caller is not trusted).
func (s *Server) handleDelegateAgent(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	var in invokeIn
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err, id)
		return
	}
	target, err := s.store.GetAgent(req.Context(), id)
	if err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	if target.Deleted() {
		s.writeAPIError(w, ErrAgentNotFound, id)
		return
	}
	r, err := s.Invoke(req.Context(), id, in.Input, "delegate")
	if err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"run_id": r.ID})
}

// invokeIn is the request body for POST /v1/agents/:id/invoke.
type invokeIn struct {
	Input string `json:"input,omitempty"`
}

// handleInvokeAgent enqueues an agent invocation (id from the URL) and
// returns the reserved run id as 202 {"run_id": "..."}.
func (s *Server) handleInvokeAgent(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	var in invokeIn
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err, id)
		return
	}
	r, err := s.Invoke(req.Context(), id, in.Input, "http")
	if err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"run_id": r.ID})
}

// handleWebhook triggers an agent from an external system. The request body
// is authenticated with an HMAC-SHA256 signature (hex) keyed on the agent's
// webhook_secret and computed over the raw request bytes, sent in the
// X-ATC-Signature header. A missing secret or a bad/absent signature is a
// generic 401 so we never reveal which agents accept webhooks.
func (s *Server) handleWebhook(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	body, err := io.ReadAll(req.Body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("read body: %w", err), id)
		return
	}
	a, err := s.store.GetAgent(req.Context(), id)
	if err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	if a.Deleted() {
		// Soft-deleted: the agent is invisible; no signature check, no enqueue.
		s.writeAPIError(w, ErrAgentNotFound, id)
		return
	}
	sig := req.Header.Get("X-ATC-Signature")
	if a.WebhookSecret == "" || !validWebhookSig(a.WebhookSecret, body, []byte(sig)) {
		writeErr(w, http.StatusUnauthorized, errors.New("invalid signature"), id)
		return
	}
	var in struct {
		Input string `json:"input"`
	}
	// Input is optional; tolerate an empty or absent body.
	_ = json.Unmarshal(body, &in)
	r, err := s.Invoke(req.Context(), id, in.Input, "webhook")
	if err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"run_id": r.ID})
}

// validWebhookSig reports whether sig (hex HMAC-SHA256 over body, keyed by
// secret) is valid, using a constant-time comparison.
func validWebhookSig(secret string, body, sig []byte) bool {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) == 1
}

func (s *Server) handleListAgentRuns(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	// A soft-deleted agent is invisible: its runs are too.
	if a, err := s.store.GetAgent(req.Context(), id); err == nil && a.Deleted() {
		s.writeAPIError(w, ErrAgentNotFound, id)
		return
	}
	q := RunQuery{AgentID: id}
	query := req.URL.Query()
	q.Status = query.Get("status")
	q.Since = query.Get("since")
	if v := query.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			q.Limit = n
		}
	}
	runs, err := s.store.ListRuns(req.Context(), q)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err, id)
		return
	}
	if runs == nil {
		runs = []*Run{}
	}
	writeJSON(w, http.StatusOK, runs)
}

// handleListRuns returns the newest runs across all agents (spec §4). It
// accepts the same filters as GET /v1/agents/:id/runs: limit, since, status,
// and agent (which narrows to one agent's runs).
func (s *Server) handleListRuns(w http.ResponseWriter, req *http.Request) {
	q := RunQuery{}
	query := req.URL.Query()
	q.AgentID = query.Get("agent")
	q.Status = query.Get("status")
	q.Since = query.Get("since")
	if v := query.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			q.Limit = n
		}
	}
	runs, err := s.store.ListRuns(req.Context(), q)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err, "")
		return
	}
	if runs == nil {
		runs = []*Run{}
	}
	writeJSON(w, http.StatusOK, runs)
}

// hiddenRun reports whether the run's agent is hidden — missing or soft-deleted.
// Such runs are invisible to the UI and the API, even if the run row survives.
func (s *Server) hiddenRun(ctx context.Context, r *Run) bool {
	a, err := s.store.GetAgent(ctx, r.AgentID)
	if err != nil {
		return true
	}
	return a.Deleted()
}

// writeRunNotFound writes the standard run-not-found envelope.
func (s *Server) writeRunNotFound(w http.ResponseWriter, id string) {
	apiErr := &APIError{Type: "run_not_found", Message: "run '" + id + "' does not exist"}
	writeJSON(w, http.StatusNotFound, apiErrorBody{Error: apiErr})
}

func (s *Server) handleGetRun(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	r, err := s.store.GetRun(req.Context(), id)
	if err != nil || r == nil || s.hiddenRun(req.Context(), r) {
		s.writeRunNotFound(w, id)
		return
	}
	writeJSON(w, http.StatusOK, r)
}

// handleStopRun stops an in-flight run. Responds 200 with the updated run;
// 404 if the run is unknown; 409 if the run is already terminal.
func (s *Server) handleStopRun(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	r, err := s.store.GetRun(req.Context(), id)
	if err != nil || r == nil || s.hiddenRun(req.Context(), r) {
		s.writeRunNotFound(w, id)
		return
	}
	if err := s.StopRun(req.Context(), id); err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	updated, err := s.store.GetRun(req.Context(), id)
	if err != nil || updated == nil {
		s.writeRunNotFound(w, id)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleListEvents(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	r, err := s.store.GetRun(req.Context(), id)
	if err != nil || r == nil || s.hiddenRun(req.Context(), r) {
		s.writeRunNotFound(w, id)
		return
	}
	after := 0
	if v := req.URL.Query().Get("after_seq"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			after = n
		}
	}
	events, err := s.store.ListEvents(req.Context(), id, after)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err, "")
		return
	}
	if events == nil {
		events = []*RunEvent{}
	}
	writeJSON(w, http.StatusOK, events)
}

// handleSessionJSONL exports the full pi session for a run as newline-delimited
// JSON (one record per line): the first line is a run summary, followed by one
// line per recorded event with its raw data embedded. The file is the raw
// record stream the UI's trace panel renders — `download` naming in the header.
func (s *Server) handleSessionJSONL(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	r, err := s.store.GetRun(req.Context(), id)
	if err != nil || r == nil || s.hiddenRun(req.Context(), r) {
		s.writeRunNotFound(w, id)
		return
	}
	events, err := s.store.ListEvents(req.Context(), id, 0)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err, "")
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", id+".session.jsonl"))
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	_ = enc.Encode(map[string]any{"type": "run", "data": r})
	for _, e := range events {
		var data any = e.Data
		if json.Unmarshal([]byte(e.Data), &data) == nil {
			// embed parsed data as an object, not a quoted string
		} else {
			data = e.Data
		}
		_ = enc.Encode(map[string]any{"seq": e.Seq, "type": e.Type, "data": data})
	}
}

// isTerminalStatus reports whether a run has reached a final state.
func isTerminalStatus(status string) bool {
	switch status {
	case StatusOK, StatusError, StatusTimeout, StatusMaxRounds, StatusCancelled:
		return true
	}
	return false
}

// writeSSEEvent writes one Server-Sent Event. The RunEvent carries its type,
// so EventSource clients can listen on the event name ("text", "tool_call",
// etc.). Per spec §14 the SSE stream carries events, not raw tokens.
func writeSSEEvent(ev *RunEvent) string {
	b, err := json.Marshal(ev)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("event: %s\ndata: %s\n\n", ev.Type, b)
}

// handleStreamRun streams a run's events over SSE. It catches up on events
// already recorded, then streams new ones as they arrive until the run ends
// or the client disconnects. Events are deduped by seq so nothing is lost or
// duplicated across the catch-up/subscribe boundary.
func (s *Server) handleStreamRun(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")

	fw, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, errors.New("streaming not supported"), id)
		return
	}

	r, err := s.store.GetRun(req.Context(), id)
	if err != nil || r == nil || s.hiddenRun(req.Context(), r) {
		s.writeRunNotFound(w, id)
		return
	}

	after := 0
	if v := req.URL.Query().Get("after_seq"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			after = n
		}
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fw.Flush()

	// Subscribe before catching up so no event is lost or duplicated; dedupe
	// by seq.
	ch := s.hub.subscribe(id)
	defer s.hub.unsubscribe(id, ch)

	var maxSeq int
	catchUp := func(events []*RunEvent) {
		for _, e := range events {
			if e.Seq <= maxSeq {
				continue
			}
			maxSeq = e.Seq
			w.Write([]byte(writeSSEEvent(e)))
		}
		fw.Flush()
	}

	if events, err := s.store.ListEvents(req.Context(), id, after); err == nil {
		catchUp(events)
	}

	// Everything is already recorded; close cleanly.
	if isTerminalStatus(r.Status) {
		return
	}

	ctx := req.Context()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-ch:
			if ev.Seq <= maxSeq {
				continue
			}
			maxSeq = ev.Seq
			w.Write([]byte(writeSSEEvent(&ev)))
			fw.Flush()
			if ev.Type == EventComplete || ev.Type == EventError {
				return
			}
		case <-ticker.C:
			w.Write([]byte(": heartbeat\n\n"))
			fw.Flush()
		}
	}
}
