package perchline

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

// --- Secrets ---
//
// Secrets are managed globally by name. Values are NEVER returned by any
// route: the client sees only presence + last-touch metadata (SecretMeta).
// The environment is read once at boot and stored; a manual value set here
// overrides it. DELETE clears the manual override (falling back to the
// environment-seeded value, or to unset when there is no environment value).
// The policy itself lives on SecretsManager; the handlers below only decode,
// validate, and write the metadata back.

type secretsView struct {
	Secrets []SecretMeta `json:"secrets"`
}

// handleListSecrets returns the effective metadata for every known secret
// name — provider keys, operators' declared Permissions.Env, and the four
// standard built-in keys — with values excluded.
func (s *Server) handleListSecrets(w http.ResponseWriter, req *http.Request) {
	out, err := s.secrets.List(req.Context())
	if err != nil {
		s.writeAPIError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, secretsView{Secrets: out})
}

type secretSetIn struct {
	Value string `json:"value"`
}

// handlePutSecret sets (or overwrites) the manual override for one secret.
// The raw value is never written back — only presence metadata.
func (s *Server) handlePutSecret(w http.ResponseWriter, req *http.Request) {
	name := strings.TrimSpace(chi.URLParam(req, "name"))
	if !validSecretName(name) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid secret name %q", name), "")
		return
	}
	var in secretSetIn
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err, "")
		return
	}
	value := strings.TrimSpace(in.Value)
	if value == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("value is required (the secret value to store)"), "")
		return
	}
	if err := s.secrets.Set(req.Context(), name, value); err != nil {
		s.writeAPIError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, s.secrets.Meta(req.Context(), name))
}

// handleDeleteSecret clears the manual override for one secret. The
// environment-seeded value (if any) stays — the name still resolves to it —
// and the row is deleted only when nothing else remains.
func (s *Server) handleDeleteSecret(w http.ResponseWriter, req *http.Request) {
	name := strings.TrimSpace(chi.URLParam(req, "name"))
	if !validSecretName(name) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid secret name %q", name), "")
		return
	}
	if err := s.secrets.Delete(req.Context(), name); err != nil {
		s.writeAPIError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, s.secrets.Meta(req.Context(), name))
}
