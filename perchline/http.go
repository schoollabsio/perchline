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
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

const (
	// APIVersion identifies this revision of the machine-readable HTTP contract.
	APIVersion = "v2"
	// APIPrefix is the sole public HTTP route prefix. Older prefixes are not aliases.
	APIPrefix = "/" + APIVersion
)

// Handler returns the HTTP API router for the server under /v2.
// All endpoints are JSON. Errors use the {"error": {...}} envelope (see errors.go)
// with a status code derived from the typed error.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(middleware.RealIP)
	r.Use(middleware.RequestID)

	r.Get(APIPrefix+"/health", s.handleHealth)
	r.Get(APIPrefix+"/stats", s.handleStats)

	r.Post(APIPrefix+"/reload", s.handleReload)

	r.Post(APIPrefix+"/operators", s.handleCreateOperator)
	r.Get(APIPrefix+"/operators", s.handleListOperators)
	r.Put(APIPrefix+"/operators/{id}", s.handleUpdateOperator)
	r.Delete(APIPrefix+"/operators/{id}", s.handleDeleteOperator)
	r.Get(APIPrefix+"/operators/{id}", s.handleGetOperator)
	r.Post(APIPrefix+"/operators/{id}/invoke", s.handleInvokeOperator)
	r.Post(APIPrefix+"/operators/{id}/delegate", s.handleDelegateOperator)
	r.Post(APIPrefix+"/webhooks/{id}", s.handleWebhook)

	r.Get(APIPrefix+"/providers", s.handleListProviders)
	r.Post(APIPrefix+"/providers", s.handleCreateProvider)
	r.Get(APIPrefix+"/providers/{name}", s.handleGetProvider)
	r.Put(APIPrefix+"/providers/{name}", s.handleUpdateProvider)
	r.Delete(APIPrefix+"/providers/{name}", s.handleDeleteProvider)

	r.Get(APIPrefix+"/secrets", s.handleListSecrets)
	r.Put(APIPrefix+"/secrets/{name}", s.handlePutSecret)
	r.Delete(APIPrefix+"/secrets/{name}", s.handleDeleteSecret)

	r.Get(APIPrefix+"/operators/{id}/runs", s.handleListOperatorRuns)
	r.Get(APIPrefix+"/runs/{id}", s.handleGetRun)
	r.Get(APIPrefix+"/runs/{id}/events", s.handleListEvents)
	r.Get(APIPrefix+"/runs/{id}/session.jsonl", s.handleSessionJSONL)
	r.Get(APIPrefix+"/runs/{id}/stream", s.handleStreamRun)
	r.Post(APIPrefix+"/runs/{id}/stop", s.handleStopRun)
	r.Get(APIPrefix+"/runs", s.handleListRuns)

	// AI chat panel: history, streaming message, reset, and proposal approve.
	r.Get(APIPrefix+"/chat", s.handleGetChat)
	r.Post(APIPrefix+"/chat/message", s.handleSendChat)
	r.Post(APIPrefix+"/chat/reset", s.handleResetChat)
	r.Post(APIPrefix+"/chat/approve", s.handleApproveProposal)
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

// apiErrorBody is the spec §5 error envelope: {"error": {type,message,operator_id}}.
type apiErrorBody struct {
	Error *APIError `json:"error"`
}

// writeErr writes the spec error envelope for a typed error.
func writeErr(w http.ResponseWriter, status int, err error, operatorID string) {
	writeJSON(w, status, apiErrorBody{Error: NewAPIError(err, status, operatorID)})
}

// queryInt reads the integer value of query parameter key and returns it; when
// the parameter is absent, non-numeric, or non-positive it returns def. The
// "positive integer only" rule for limit and the silent default for after_seq
// are therefore decided here, once, instead of per handler.
func queryInt(q url.Values, key string, def int) int {
	n, err := strconv.Atoi(q.Get(key))
	if err != nil || n <= 0 {
		return def
	}
	return n
}

// buildRunQuery assembles the shared listing filters — operator, status, since,
// before, and limit — from query parameters. Used by both run-listing
// endpoints.
func buildRunQuery(q url.Values) RunQuery {
	return RunQuery{
		OperatorID: q.Get("operator"),
		Status:     q.Get("status"),
		Since:      q.Get("since"),
		Before:     q.Get("before"),
		Limit:      queryInt(q, "limit", 0),
	}
}

// writeAPIError maps a typed error to an HTTP status and writes the error
// envelope.
func (s *Server) writeAPIError(w http.ResponseWriter, err error, operatorID string) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrOperatorNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrOperatorConflict), errors.Is(err, ErrOperatorDisabled):
		status = http.StatusConflict
	case errors.Is(err, ErrProviderNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrProviderConflict), errors.Is(err, ErrProviderInUse):
		status = http.StatusConflict
	case errors.Is(err, ErrQueueFull):
		status = http.StatusTooManyRequests
	case errors.Is(err, ErrRunNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrRunConflict):
		status = http.StatusConflict
	case errors.Is(err, ErrRunTerminal):
		status = http.StatusConflict
	}
	writeErr(w, status, err, operatorID)
}

// --- health / stats ---

func (s *Server) handleHealth(w http.ResponseWriter, req *http.Request) {
	operators, err := s.store.ListOperators(req.Context(), ListOpts{})
	operatorCount := 0
	if err == nil {
		operatorCount = len(operators)
	}
	execution := s.opts.Execution
	if execution == "" {
		execution = "in-process"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "ok",
		"api_version": APIVersion,
		"operators":   operatorCount,
		"running":     s.running.Load(),
		"execution":   execution,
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

// operatorIn is the request body for POST /v2/operators (create-or-update).
type operatorIn struct {
	Operator `json:",inline"`
}

// operatorUpdate is the request body for PUT /v2/operators/{id}: every field is a
// raw pointer so an absent key preserves the stored value (hot-patch) instead
// of zeroing it.
type operatorUpdate struct {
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

// handleCreateOperator creates an operator or, if the id already exists, updates
// it (create-or-update), mirroring the YAML reload reconcile.
func (s *Server) handleCreateOperator(w http.ResponseWriter, req *http.Request) {
	var in operatorIn
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err, "")
		return
	}
	a := in.Operator
	created, err := s.createOperator(req.Context(), &a)
	if err != nil {
		var ve *ValidationError
		if errors.As(err, &ve) {
			writeErr(w, http.StatusBadRequest, err, a.ID)
			return
		}
		s.writeAPIError(w, err, a.ID)
		return
	}
	s.configSync.AfterMutation(req.Context())
	if created {
		writeJSON(w, http.StatusCreated, operatorResponse(&a))
	} else {
		writeJSON(w, http.StatusOK, operatorResponse(&a))
	}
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

func (s *Server) handleListOperators(w http.ResponseWriter, req *http.Request) {
	opts := ListOpts{}
	if v := req.URL.Query().Get("enabled"); v != "" {
		enabled := v == "true" || v == "1"
		opts.Enabled = &enabled
	}
	if v := req.URL.Query().Get("scheduled"); v != "" {
		scheduled := v == "true" || v == "1"
		opts.Scheduled = &scheduled
	}
	operators, err := s.store.ListOperators(req.Context(), opts)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err, "")
		return
	}
	if operators == nil {
		operators = []*Operator{}
	}
	writeJSON(w, http.StatusOK, s.operatorViews(req.Context(), operators))
}

// handleUpdateOperator hot-patches an existing operator (spec: PUT — "hot-patch").
// Fields present in the body overwrite the stored value; absent fields are
// preserved. The id always comes from the URL and the source is always "api".
// 404 if the operator does not exist.
func (s *Server) handleUpdateOperator(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	rawBody, err := io.ReadAll(req.Body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err, id)
		return
	}
	var in operatorUpdate
	if err := json.Unmarshal(rawBody, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err, id)
		return
	}
	a, err := s.updateOperator(req.Context(), id, in, rawBody)
	if err != nil {
		var ve *ValidationError
		if errors.As(err, &ve) {
			writeErr(w, http.StatusBadRequest, err, id)
			return
		}
		s.writeAPIError(w, err, id)
		return
	}
	s.configSync.AfterMutation(req.Context())
	writeJSON(w, http.StatusOK, operatorResponse(a))
}

// --- providers ---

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

// providerViews is the single owner of "list all operators, then build the
// provider views": it reads the provider registry and the operator registry
// once, and returns the complete view list sorted by provider name, each entry
// annotated with the ids of the operators that reference it.
//
// Error policy: a store failure from either ListProviders or ListOperators is
// returned as-is. Callers map it to the API error envelope (the HTTP
// handlers) or to a tool failure result (the chat paths) — no caller renders
// a store failure as an empty provider view or a zero operator count.
func (s *Server) providerViews(ctx context.Context) ([]providerView, error) {
	providers, err := s.store.ListProviders(ctx)
	if err != nil {
		return nil, err
	}
	operators, err := s.store.ListOperators(ctx, ListOpts{})
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(providers))
	for name := range providers {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]providerView, 0, len(names))
	for _, name := range names {
		out = append(out, providerViewFor(name, providers[name], operators))
	}
	return out, nil
}

// providerViewNamed picks one entry out of a list built by providerViews, for
// the endpoints and proposals that serve a single provider. ok is false when
// the name is absent from the registry; callers treat that as a failure (the
// typed provider-not-found sentinel on the HTTP paths) rather than rendering
// an empty view, so a response shape never depends on which read saw the
// registry first.
func providerViewNamed(views []providerView, name string) (providerView, bool) {
	for _, v := range views {
		if v.Name == name {
			return v, true
		}
	}
	return providerView{}, false
}

// validProviderName enforces the name contract: a slug-like name (lowercase
// letters, digits, dot, underscore, dash) that is not a built-in provider.
// It becomes the key in models.json and the string operators reference.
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

// providerIn is the request body for POST /v2/providers: the name comes in the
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
	views, err := s.providerViews(req.Context())
	if err != nil {
		s.writeAPIError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Providers []providerView `json:"providers"`
	}{Providers: views})
}

func (s *Server) handleCreateProvider(w http.ResponseWriter, req *http.Request) {
	var in providerIn
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err, "")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	p := newCustomProvider(in)
	if err := s.createProvider(req.Context(), in.Name, p); err != nil {
		var ve *ValidationError
		if errors.As(err, &ve) {
			writeErr(w, http.StatusBadRequest, err, in.Name)
			return
		}
		s.writeAPIError(w, err, in.Name)
		return
	}
	s.configSync.SyncSnapshot(req.Context())
	views, err := s.providerViews(req.Context())
	if err != nil {
		s.writeAPIError(w, err, in.Name)
		return
	}
	view, ok := providerViewNamed(views, in.Name)
	if !ok {
		// A just-created provider is always in the registry; a miss here would
		// be a store fault, reported with the same envelope as a missing
		// provider rather than an empty view.
		s.writeAPIError(w, ErrProviderNotFound, in.Name)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}
func (s *Server) handleGetProvider(w http.ResponseWriter, req *http.Request) {
	name := strings.TrimSpace(chi.URLParam(req, "name"))
	ctx := req.Context()
	if _, err := s.store.GetProvider(ctx, name); err != nil {
		s.writeAPIError(w, err, name)
		return
	}
	views, err := s.providerViews(ctx)
	if err != nil {
		s.writeAPIError(w, err, name)
		return
	}
	view, ok := providerViewNamed(views, name)
	if !ok {
		// GetProvider just returned this entry; a miss here would be a store
		// fault, reported with the same envelope as a missing provider.
		s.writeAPIError(w, ErrProviderNotFound, name)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// providerUpdate is the request body for PUT /v2/providers/{name}: every field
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
	var in providerUpdate
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err, name)
		return
	}
	if _, err := s.updateProvider(ctx, name, in); err != nil {
		var ve *ValidationError
		if errors.As(err, &ve) {
			writeErr(w, http.StatusBadRequest, err, name)
			return
		}
		s.writeAPIError(w, err, name)
		return
	}
	s.configSync.SyncSnapshot(ctx)
	views, err := s.providerViews(ctx)
	if err != nil {
		s.writeAPIError(w, err, name)
		return
	}
	view, ok := providerViewNamed(views, name)
	if !ok {
		// The entry was just written; a miss here would be a store fault,
		// reported with the same envelope as a missing provider.
		s.writeAPIError(w, ErrProviderNotFound, name)
		return
	}
	writeJSON(w, http.StatusOK, view)
}
func (s *Server) handleDeleteProvider(w http.ResponseWriter, req *http.Request) {
	name := strings.TrimSpace(chi.URLParam(req, "name"))
	ctx := req.Context()
	if err := s.deleteProvider(ctx, name); err != nil {
		// The envelope contract applies to provider errors too: type
		// provider_in_use, message lists the referencing operator ids, and no
		// operator_id field (the error is tied to a provider, not an operator).
		s.writeAPIError(w, err, name)
		return
	}
	s.configSync.SyncSnapshot(ctx)
	w.WriteHeader(http.StatusNoContent)
}
func (s *Server) handleDeleteOperator(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	if err := s.deleteOperator(req.Context(), id); err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	s.configSync.AfterMutation(req.Context())
	w.WriteHeader(http.StatusNoContent)
}
func (s *Server) handleGetOperator(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	a, err := s.store.GetOperator(req.Context(), id)
	if err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	if a.Deleted() {
		s.writeAPIError(w, ErrOperatorNotFound, id)
		return
	}
	writeJSON(w, http.StatusOK, operatorResponse(a))
}

// validateDelegateTargets checks a whitelist of delegate targets: each must exist,
// not be soft-deleted, and not be the operator itself (a self-invocation would recurse).
func (s *Server) validateDelegateTargets(ctx context.Context, id string, targets []string) error {
	for _, target := range targets {
		if target == "" {
			return errors.New("delegate_targets must not contain empty ids")
		}
		if target == id {
			return fmt.Errorf("operator %q cannot delegate to itself", id)
		}
		a, err := s.store.GetOperator(ctx, target)
		if err != nil {
			return fmt.Errorf("delegate target %q not found", target)
		}
		if a.Deleted() {
			return fmt.Errorf("delegate target %q has been deleted", target)
		}
	}
	return nil
}

// handleDelegateOperator enqueues a delegated run of the target operator (id from the
// URL) and records the run's trigger as "delegate" — the caller operator invokes this
// route to hand a piece of work to another operator. It is the server-side whitelist
// enforcement point (the extension caller is not trusted).
func (s *Server) handleDelegateOperator(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	var in invokeIn
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err, id)
		return
	}
	target, err := s.store.GetOperator(req.Context(), id)
	if err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	if target.Deleted() {
		s.writeAPIError(w, ErrOperatorNotFound, id)
		return
	}
	r, err := s.Invoke(req.Context(), id, in.Input, "delegate")
	if err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"run_id": r.ID})
}

// invokeIn is the request body for POST /v2/operators/:id/invoke.
type invokeIn struct {
	Input string `json:"input,omitempty"`
}

// handleInvokeOperator enqueues an operator invocation (id from the URL) and
// returns the reserved run id as 202 {"run_id": "..."}.
func (s *Server) handleInvokeOperator(w http.ResponseWriter, req *http.Request) {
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

// handleWebhook triggers an operator from an external system. The request body
// is authenticated with an HMAC-SHA256 signature (hex) keyed on the operator's
// webhook_secret and computed over the raw request bytes, sent in the
// X-ATC-Signature header. A missing secret or a bad/absent signature is a
// generic 401 so we never reveal which operators accept webhooks.
func (s *Server) handleWebhook(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	body, err := io.ReadAll(req.Body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("read body: %w", err), id)
		return
	}
	a, err := s.store.GetOperator(req.Context(), id)
	if err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	if a.Deleted() {
		// Soft-deleted: the operator is invisible; no signature check, no enqueue.
		s.writeAPIError(w, ErrOperatorNotFound, id)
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

func (s *Server) handleListOperatorRuns(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	// A soft-deleted operator is invisible: its runs are too.
	if a, err := s.store.GetOperator(req.Context(), id); err == nil && a.Deleted() {
		s.writeAPIError(w, ErrOperatorNotFound, id)
		return
	}
	q := buildRunQuery(req.URL.Query())
	q.OperatorID = id // the URL scope wins over any "operator" query param
	s.writeRunList(w, req, q, id)
}

// handleListRuns returns the newest runs across all operators (spec §4). It
// accepts the same filters as GET /v2/operators/:id/runs: since, before, limit,
// status, and operator (which narrows to one operator's runs).
func (s *Server) handleListRuns(w http.ResponseWriter, req *http.Request) {
	s.writeRunList(w, req, buildRunQuery(req.URL.Query()), "")
}

// writeRunList runs the listing query and writes the 200 envelope, normalizing
// a nil slice to [] so clients always receive an array instead of null. The
// nil→empty normalization happens here, once, for every listing endpoint.
func (s *Server) writeRunList(w http.ResponseWriter, req *http.Request, q RunQuery, errID string) {
	runs, err := s.store.ListRuns(req.Context(), q)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err, errID)
		return
	}
	if runs == nil {
		runs = []*Run{}
	}
	writeJSON(w, http.StatusOK, runs)
}

// hiddenRun reports whether the run's operator is hidden — missing or soft-deleted.
// Such runs are invisible to the UI and the API, even if the run row survives.
func (s *Server) hiddenRun(ctx context.Context, r *Run) bool {
	a, err := s.store.GetOperator(ctx, r.OperatorID)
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

// visibleRun fetches the run identified by the "id" URL parameter and writes
// the run-not-found envelope when the run is missing, unknown, or hidden (its
// operator was deleted or missing). Run handlers gate on it, so the
// lookup/404/hidden guard exists once. ok is false once the response has been
// written.
func (s *Server) visibleRun(w http.ResponseWriter, req *http.Request) (*Run, bool) {
	id := chi.URLParam(req, "id")
	r, err := s.store.GetRun(req.Context(), id)
	if err != nil || r == nil || s.hiddenRun(req.Context(), r) {
		s.writeRunNotFound(w, id)
		return nil, false
	}
	return r, true
}

func (s *Server) handleGetRun(w http.ResponseWriter, req *http.Request) {
	r, ok := s.visibleRun(w, req)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, r)
}

// handleStopRun stops an in-flight run. Responds 200 with the updated run;
// 404 if the run is unknown; 409 if the run is already terminal.
func (s *Server) handleStopRun(w http.ResponseWriter, req *http.Request) {
	if _, ok := s.visibleRun(w, req); !ok {
		return
	}
	id := chi.URLParam(req, "id")
	if err := s.StopRun(req.Context(), id); err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	updated, ok := s.visibleRun(w, req)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleListEvents(w http.ResponseWriter, req *http.Request) {
	if _, ok := s.visibleRun(w, req); !ok {
		return
	}
	id := chi.URLParam(req, "id")
	after := queryInt(req.URL.Query(), "after_seq", 0)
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
	r, ok := s.visibleRun(w, req)
	if !ok {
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

// IsTerminalStatus reports whether a run has reached a final state: the
// terminal set is ok | error | timeout | max_rounds | cancelled, and everything
// else (pending, running, any unknown value) is live. This is the single
// enumeration of the terminal statuses; every component asks this package rather
// than re-listing the constants, so the set cannot drift.
func IsTerminalStatus(status string) bool {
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

// writeSSEHeaders sets the Server-Sent Events response headers and returns the
// ResponseWriter's flusher. When the ResponseWriter cannot flush, the helper
// has already written the 500 error envelope (with one message, shared by both
// streaming endpoints) and ok is false. The 200 status is deliberately left
// to the caller: it is committed only once the response is fully authorized
// (run lookup and parameter parsing have succeeded).
func writeSSEHeaders(w http.ResponseWriter, operatorID string) (http.Flusher, bool) {
	f, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, errors.New("streaming unsupported"), operatorID)
		return nil, false
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	return f, true
}

// handleStreamRun streams a run's events over SSE. It catches up on events
// already recorded, then streams new ones as they arrive until the run ends
// or the client disconnects. Events are deduped by seq so nothing is lost or
// duplicated across the catch-up/subscribe boundary.
func (s *Server) handleStreamRun(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")

	// Resolve the run before any response bytes or headers are committed, so
	// a missing or hidden run still answers with the plain 404 envelope.
	r, ok := s.visibleRun(w, req)
	if !ok {
		return
	}

	after := queryInt(req.URL.Query(), "after_seq", 0)

	fw, ok := writeSSEHeaders(w, id)
	if !ok {
		return
	}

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
	if IsTerminalStatus(r.Status) {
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
