package atc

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
	"strconv"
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
	r.Post("/v1/webhooks/{id}", s.handleWebhook)

	r.Get("/v1/agents/{id}/runs", s.handleListAgentRuns)
	r.Get("/v1/runs/{id}", s.handleGetRun)
	r.Get("/v1/runs/{id}/events", s.handleListEvents)
	r.Get("/v1/runs/{id}/stream", s.handleStreamRun)

	return r
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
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
	case errors.Is(err, ErrQueueFull):
		status = http.StatusTooManyRequests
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
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"agents":  agentCount,
		"running": s.running.Load(),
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

// agentIn is the request body for POST/PUT /v1/agents.
type agentIn struct {
	Agent `json:",inline"`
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
	a.Source = SourceAPI
	now := time.Now().UTC()

	created := false
	existing, err := s.store.GetAgent(req.Context(), a.ID)
	if err != nil && !errors.Is(err, ErrAgentNotFound) {
		s.writeAPIError(w, err, a.ID)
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
	if created {
		writeJSON(w, http.StatusCreated, a)
	} else {
		writeJSON(w, http.StatusOK, a)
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
		v := &agentView{Agent: *a}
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

// handleUpdateAgent hot-patches an existing agent (spec: PUT). 404 if the
// agent does not exist.
func (s *Server) handleUpdateAgent(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	var in agentIn
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err, id)
		return
	}
	a := in.Agent
	a.ID = id
	a.Source = SourceAPI
	existing, err := s.store.GetAgent(req.Context(), id)
	if err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	a.CreatedAt = existing.CreatedAt
	a.UpdatedAt = time.Now().UTC()
	if err := s.store.UpdateAgent(req.Context(), &a); err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	s.rearmSchedules(req.Context())
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) handleDeleteAgent(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	if err := s.store.DeleteAgent(req.Context(), id); err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	s.rearmSchedules(req.Context())
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetAgent(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	a, err := s.store.GetAgent(req.Context(), id)
	if err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	writeJSON(w, http.StatusOK, a)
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

func (s *Server) handleGetRun(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	r, err := s.store.GetRun(req.Context(), id)
	if err != nil || r == nil {
		apiErr := NewAPIError(err, http.StatusNotFound, id)
		apiErr.Type = "run_not_found"
		apiErr.Message = "run '" + id + "' does not exist"
		writeJSON(w, http.StatusNotFound, apiErrorBody{Error: apiErr})
		return
	}
	writeJSON(w, http.StatusOK, r)
}

func (s *Server) handleListEvents(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	r, err := s.store.GetRun(req.Context(), id)
	if err != nil || r == nil {
		apiErr := NewAPIError(err, http.StatusNotFound, id)
		apiErr.Type = "run_not_found"
		apiErr.Message = "run '" + id + "' does not exist"
		writeJSON(w, http.StatusNotFound, apiErrorBody{Error: apiErr})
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

// isTerminalStatus reports whether a run has reached a final state.
func isTerminalStatus(status string) bool {
	switch status {
	case StatusOK, StatusError, StatusTimeout, StatusMaxRounds:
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
	if err != nil || r == nil {
		apiErr := NewAPIError(err, http.StatusNotFound, id)
		apiErr.Type = "run_not_found"
		apiErr.Message = "run '" + id + "' does not exist"
		writeJSON(w, http.StatusNotFound, apiErrorBody{Error: apiErr})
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
