package perchline

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleCreateLine(w http.ResponseWriter, req *http.Request) {
	var in lineIn
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeLineErr(w, http.StatusBadRequest, err, "")
		return
	}
	if err := s.createLine(req.Context(), &in.Line); err != nil {
		var validation *ValidationError
		if errors.As(err, &validation) {
			writeLineErr(w, http.StatusBadRequest, err, in.ID)
			return
		}
		s.writeLineAPIError(w, err, in.ID)
		return
	}
	s.configSync.SyncSnapshot(req.Context())
	views, err := s.lineViews(req.Context(), []*Line{&in.Line})
	if err != nil {
		s.writeLineAPIError(w, err, in.ID)
		return
	}
	writeJSON(w, http.StatusCreated, views[0])
}

func (s *Server) handleListLines(w http.ResponseWriter, req *http.Request) {
	lines, err := s.store.ListLines(req.Context())
	if err != nil {
		s.writeLineAPIError(w, err, "")
		return
	}
	if lines == nil {
		lines = []*Line{}
	}
	views, err := s.lineViews(req.Context(), lines)
	if err != nil {
		s.writeLineAPIError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) handleGetLine(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	line, err := s.store.GetLine(req.Context(), id)
	if err != nil {
		s.writeLineAPIError(w, err, id)
		return
	}
	if line.Deleted() {
		s.writeLineAPIError(w, ErrLineNotFound, id)
		return
	}
	views, err := s.lineViews(req.Context(), []*Line{line})
	if err != nil {
		s.writeLineAPIError(w, err, id)
		return
	}
	writeJSON(w, http.StatusOK, views[0])
}

func (s *Server) handleUpdateLine(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	rawBody, err := io.ReadAll(req.Body)
	if err != nil {
		writeLineErr(w, http.StatusBadRequest, err, id)
		return
	}
	var in lineUpdate
	if err := json.Unmarshal(rawBody, &in); err != nil {
		writeLineErr(w, http.StatusBadRequest, err, id)
		return
	}
	line, err := s.updateLine(req.Context(), id, in, rawBody)
	if err != nil {
		var validation *ValidationError
		if errors.As(err, &validation) {
			writeLineErr(w, http.StatusBadRequest, err, id)
			return
		}
		s.writeLineAPIError(w, err, id)
		return
	}
	s.configSync.SyncSnapshot(req.Context())
	views, err := s.lineViews(req.Context(), []*Line{line})
	if err != nil {
		s.writeLineAPIError(w, err, id)
		return
	}
	writeJSON(w, http.StatusOK, views[0])
}

func (s *Server) handleDeleteLine(w http.ResponseWriter, req *http.Request) {
	id := chi.URLParam(req, "id")
	if err := s.deleteLine(req.Context(), id); err != nil {
		var validation *ValidationError
		if errors.As(err, &validation) {
			writeLineErr(w, http.StatusBadRequest, err, id)
			return
		}
		s.writeLineAPIError(w, err, id)
		return
	}
	s.configSync.SyncSnapshot(req.Context())
	w.WriteHeader(http.StatusNoContent)
}
