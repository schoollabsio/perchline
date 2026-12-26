package perchline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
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

type secretsView struct {
	Secrets []SecretMeta `json:"secrets"`
}

// handleListSecrets returns the effective metadata for every known secret
// name — provider keys, operators' declared Permissions.Env, and the four
// standard built-in keys — with values excluded.
func (s *Server) handleListSecrets(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	known, err := s.knownSecretNames(ctx)
	if err != nil {
		s.writeAPIError(w, err, "")
		return
	}
	stored, err := s.store.ListSecrets(ctx)
	if err != nil {
		s.writeAPIError(w, err, "")
		return
	}
	byName := make(map[string]SecretMeta, len(stored))
	for _, m := range stored {
		byName[m.Name] = m
	}
	// Union of known names (provider keys, declared operator env, standard keys)
	// and stored names — a stored-but-unreferenced secret is still managed,
	// so it must appear (and be deletable) here.
	names := map[string]bool{}
	for _, n := range known {
		names[n] = true
	}
	for _, m := range stored {
		names[m.Name] = true
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	out := make([]SecretMeta, 0, len(sorted))
	for _, name := range sorted {
		if m, ok := byName[name]; ok {
			out = append(out, m)
			continue
		}
		out = append(out, SecretMeta{Name: name}) // known but unset
	}
	writeJSON(w, http.StatusOK, secretsView{Secrets: out})
}

type secretSetIn struct {
	Value string `json:"value"`
}

// requireSecretName enforces the one env-var-name rule on a name from the URL.
// It returns the message to surface, or "" when the name is acceptable.
func requireSecretName(name string) string {
	if validSecretName(name) {
		return ""
	}
	return envVarNameError("secret name", name)
}

// handlePutSecret sets (or overwrites) the manual override for one secret.
// The raw value is never written back — only presence metadata.
func (s *Server) handlePutSecret(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	name := strings.TrimSpace(chi.URLParam(req, "name"))
	if msg := requireSecretName(name); msg != "" {
		writeErr(w, http.StatusBadRequest, errors.New(msg), "")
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
	if err := s.store.SetSecret(ctx, name, value); err != nil {
		s.writeAPIError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, s.secretMetaFor(ctx, name))
}

// handleDeleteSecret clears the manual override for one secret. The
// environment-seeded value (if any) stays — the name still resolves to it —
// and the row is deleted only when nothing else remains.
func (s *Server) handleDeleteSecret(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	name := strings.TrimSpace(chi.URLParam(req, "name"))
	if msg := requireSecretName(name); msg != "" {
		writeErr(w, http.StatusBadRequest, errors.New(msg), "")
		return
	}
	if err := s.store.DeleteSecret(ctx, name); err != nil {
		s.writeAPIError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, s.secretMetaFor(ctx, name))
}

// secretMetaFor reads a name's current metadata back from the store. Errors
// yield an unset-looking view rather than failing the handler — a secret
// row that disappears mid-request should not crash the API.
func (s *Server) secretMetaFor(ctx context.Context, name string) SecretMeta {
	stored, err := s.store.ListSecrets(ctx)
	if err != nil {
		return SecretMeta{Name: name}
	}
	for _, m := range stored {
		if m.Name == name {
			return m
		}
	}
	return SecretMeta{Name: name}
}
