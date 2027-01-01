package perchline

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Shared API token auth for the /v2 API.
//
// The API is a single shared credential with no identity, no scopes, and no
// audit trail — the right shape for a single-user local tool, and the same model
// the per-operator webhook secrets already use. It does not support multi-tenant
// deployments (see docs/api.md, "Authentication").
//
// Three rules hold, and each is a deliberate choice:
//
//   - The middleware is installed on the whole router, so a route added later
//     inherits authentication instead of silently opting out. The only exemptions
//     are the two routes documented in docs/api.md (health and webhooks).
//   - The credential travels in one header, "Authorization: Bearer <token>", and
//     is compared in constant time — the same rule validWebhookSig follows.
//   - The value is never written to the log output, the SQLite store, or the
//     canonical agents.yaml snapshot, and it is never read from the config file.
//
// Rotating the token means replacing the configured value and restarting; there
// is deliberately no in-band rotation route.

const (
	// apiTokenFileName is the on-disk token file, relative to the data dir.
	apiTokenFileName = "api.token"
	// apiTokenFileMode is the mode the token file is written with: the value is a
	// credential, so only its owner may read it.
	apiTokenFileMode os.FileMode = 0o600
	// apiTokenBytes is the entropy in a generated token (32 random bytes, 64 hex
	// characters once encoded).
	apiTokenBytes = 32
	// bearerScheme prefixes the Authorization header value.
	bearerScheme = "Bearer "
)

// apiTokenPath returns the path of the on-disk API token inside the data dir.
func apiTokenPath(dataDir string) string {
	return filepath.Join(dataDir, apiTokenFileName)
}

// newAPIToken returns a fresh random token, hex-encoded.
func newAPIToken() (string, error) {
	b := make([]byte, apiTokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate api token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// resolveAPIToken returns the shared API token the server accepts, in this order:
//
//  1. an explicit value handed to the server (the --api-token flag or
//     PERCHLINE_API_TOKEN), and
//  2. the token file in the data dir, created with mode 0600 on first start when
//     it is missing.
//
// The file is written atomically (temp file + rename) so a crash mid-write can
// never leave a half-written credential behind, and an existing file whose mode
// is more permissive than 0600 is tightened on read: a credential should not sit
// group- or world-readable in the data dir.
//
// The value is never logged, and no route returns it.
func resolveAPIToken(override, dataDir string) (string, error) {
	if v := strings.TrimSpace(override); v != "" {
		return v, nil
	}

	path := apiTokenPath(dataDir)
	if existing, err := os.ReadFile(path); err == nil {
		if v := strings.TrimSpace(string(existing)); v != "" {
			if err := os.Chmod(path, apiTokenFileMode); err != nil {
				return "", fmt.Errorf("tighten %s: %w", apiTokenFileName, err)
			}
			return v, nil
		}
		// An existing but empty file is treated as no token at all, so a truncated
		// or wiped file produces a new token instead of an unusable empty one.
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read %s: %w", apiTokenFileName, err)
	}

	token, err := newAPIToken()
	if err != nil {
		return "", err
	}
	if err := writeAPITokenFile(path, token); err != nil {
		return "", err
	}
	return token, nil
}

// writeAPITokenFile writes the token file with mode 0600, atomically: the value
// lands in a temp file that is fsync'd and renamed over the target, so a
// concurrent reader sees either the old value or the new one, never a partial one.
func writeAPITokenFile(path, token string) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, apiTokenFileName+".*")
	if err != nil {
		return fmt.Errorf("create %s: %w", apiTokenFileName, err)
	}
	tmpName := tmp.Name()
	// On any failure below the temp file is removed, so a failed write never
	// leaves a stray credential file in the data dir.
	defer func() {
		if tmp != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.WriteString(token); err != nil {
		return fmt.Errorf("write %s: %w", apiTokenFileName, err)
	}
	// CreateTemp creates with 0600 already; the explicit chmod makes the mode a
	// stated guarantee rather than a consequence of the default umask.
	if err := tmp.Chmod(apiTokenFileMode); err != nil {
		return fmt.Errorf("chmod %s: %w", apiTokenFileName, err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("fsync %s: %w", apiTokenFileName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", apiTokenFileName, err)
	}
	tmp = nil
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename %s: %w", apiTokenFileName, err)
	}
	return nil
}

// authExempt reports whether the request is one of the two routes that do not
// carry the shared API token. Both exemptions are documented in docs/api.md and
// are the ONLY ones:
//
//   - GET /v2/health: the deployment health check and the rollback gate in
//     scripts/deploy-mac.sh and deploy/enceladus/run.sh poll it with no
//     credential, and a failing health check triggers a rollback. Requiring a token
//     here would break both.
//   - POST /v2/webhooks/{id}: authenticated by its per-operator HMAC-SHA256
//     signature, because an external system that posts a webhook never holds the
//     shared token.
//
// Everything else under the API prefix requires it, and the method is matched
// too, so a future GET /v2/webhooks/... would inherit authentication rather than
// inherit the exemption.
func authExempt(method, path string) bool {
	switch {
	case method == http.MethodGet && path == APIPrefix+"/health":
		return true
	case method == http.MethodPost && strings.HasPrefix(path, APIPrefix+"/webhooks/"):
		return true
	}
	return false
}

// bearerToken reads the shared token out of the Authorization header, using the
// "Authorization: Bearer <token>" scheme. The scheme match is case-insensitive,
// per RFC 9110; an empty or malformed header yields "".
func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if h == "" {
		return ""
	}
	if len(h) <= len(bearerScheme) || !strings.EqualFold(h[:len(bearerScheme)], bearerScheme) {
		return ""
	}
	return strings.TrimSpace(h[len(bearerScheme):])
}

// validAPIToken reports whether the request carries the configured token,
// compared in constant time so a wrong guess cannot be narrowed down by
// comparing response times. An empty configured token (a server that was never
// given one) accepts nothing, rather than accepting everything.
func (s *Server) validAPIToken(r *http.Request) bool {
	got := bearerToken(r)
	if got == "" || s.apiToken == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.apiToken)) == 1
}

// requireAPIToken is the authentication middleware for the whole router: every
// request carries one credential check, and no route can be added without
// inheriting it.
//
// The check is only applied to the /v2 API. The SPA shell and its assets sit
// outside that prefix on purpose: they are static files with no secret in them,
// and a browser that has to be given a token in the first place would otherwise
// be locked out of the page that asks for it.
func (s *Server) requireAPIToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, APIPrefix) || authExempt(r.Method, r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if !s.validAPIToken(r) {
			// The message is generic on purpose: it does not confirm whether a
			// given operator, provider, or secret name exists. The same rule
			// validWebhookSig follows.
			writeErr(w, http.StatusUnauthorized, ErrUnauthorized, "")
			return
		}
		next.ServeHTTP(w, r)
	})
}
