package atc

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// Handler returns the HTTP API router for the server. All endpoints are
// JSON. Errors use the APIError envelope (see errors.go) with a status
// code derived from the typed error.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(middleware.RealIP)
	r.Use(middleware.RequestID)

	r.Get("/healthz", s.handleHealth)

	r.Post("/agents", s.handleCreateAgent)
	r.Get("/agents", s.handleListAgents)
	r.Get("/agents/{id}", s.handleGetAgent)
	r.Post("/agents/{id}/enable", s.handleEnableAgent)
	r.Post("/agents/{id}/disable", s.handleDisableAgent)

	r.Post("/runs", s.handleCreateRun)
	r.Get("/runs", s.handleListRuns)
	r.Get("/runs/{id}", s.handleGetRun)
	r.Get("/runs/{id}/events", s.handleListEvents)

	return r
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeAPIError maps a typed error to an HTTP status and writes the
// APIError envelope.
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
	writeJSON(w, status, NewAPIError(err, status, agentID))
}

// --- health ---

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// agentIn is the request body for POST /agents.
type agentIn struct {
	Agent `json:",inline"`
}

// handleCreateAgent creates an agent or, if the id already exists, updates
// it (create-or-update), mirroring the YAML reload reconcile.
func (s *Server) handleCreateAgent(w http.ResponseWriter, req *http.Request) {
	var in agentIn
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, NewAPIError(err, http.StatusBadRequest, ""))
		return
	}
	a := in.Agent
	if a.ID == "" {
		err := errors.New("agent id is required")
		writeJSON(w, http.StatusBadRequest, NewAPIError(err, http.StatusBadRequest, ""))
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
	if created {
		writeJSON(w, http.StatusCreated, a)
	} else {
		writeJSON(w, http.StatusOK, a)
	}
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
		writeJSON(w, http.StatusInternalServerError, NewAPIError(err, http.StatusInternalServerError, ""))
		return
	}
	if agents == nil {
		agents = []*Agent{}
	}
	writeJSON(w, http.StatusOK, agents)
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

func (s *Server) toggleAgent(w http.ResponseWriter, req *http.Request, enable bool) {
	id := chi.URLParam(req, "id")
	a, err := s.store.GetAgent(req.Context(), id)
	if err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	a.Enabled = enable
	a.UpdatedAt = time.Now().UTC()
	if err := s.store.UpdateAgent(req.Context(), a); err != nil {
		s.writeAPIError(w, err, id)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) handleEnableAgent(w http.ResponseWriter, req *http.Request) {
	s.toggleAgent(w, req, true)
}

func (s *Server) handleDisableAgent(w http.ResponseWriter, req *http.Request) {
	s.toggleAgent(w, req, false)
}

// runIn is the request body for POST /runs.
type runIn struct {
	AgentID string `json:"agent_id"`
	Input   string `json:"input,omitempty"`
}

// handleCreateRun enqueues an agent invocation and returns the reserved run.
func (s *Server) handleCreateRun(w http.ResponseWriter, req *http.Request) {
	var in runIn
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, NewAPIError(err, http.StatusBadRequest, ""))
		return
	}
	if in.AgentID == "" {
		err := errors.New("agent_id is required")
		writeJSON(w, http.StatusBadRequest, NewAPIError(err, http.StatusBadRequest, ""))
		return
	}
	r, err := s.Invoke(req.Context(), in.AgentID, in.Input, "http")
	if err != nil {
		s.writeAPIError(w, err, in.AgentID)
		return
	}
	writeJSON(w, http.StatusAccepted, r)
}

func (s *Server) handleListRuns(w http.ResponseWriter, req *http.Request) {
	q := RunQuery{}
	query := req.URL.Query()
	q.AgentID = query.Get("agent_id")
	q.Status = query.Get("status")
	q.Since = query.Get("since")
	if v := query.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			q.Limit = n
		}
	}
	runs, err := s.store.ListRuns(req.Context(), q)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, NewAPIError(err, http.StatusInternalServerError, ""))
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
		err := NewAPIError(err, http.StatusNotFound, id)
		err.Type = "run_not_found"
		err.Message = "run '" + id + "' does not exist"
		writeJSON(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, r)
}

func (s *Server) handleListEvents(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	r, err := s.store.GetRun(req.Context(), id)
	if err != nil || r == nil {
		err := NewAPIError(err, http.StatusNotFound, id)
		err.Type = "run_not_found"
		err.Message = "run '" + id + "' does not exist"
		writeJSON(w, http.StatusNotFound, err)
		return
	}
	after := 0
	if v := req.URL.Query().Get("after"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			after = n
		}
	}
	events, err := s.store.ListEvents(req.Context(), id, after)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, NewAPIError(err, http.StatusInternalServerError, ""))
		return
	}
	if events == nil {
		events = []*RunEvent{}
	}
	writeJSON(w, http.StatusOK, events)
}
