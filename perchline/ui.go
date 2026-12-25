package perchline

import (
	"io/fs"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/schoollabsio/perchline/frontend"
)

// registerUI mounts the SPA and its assets on the router. The SPA is served
// at /; any non-API path that does not match an API route falls back to the
// SPA (client-side routing). The component library route (/components) is
// gated by dev mode — it answers 404 unless the server was started with
// Dev enabled, so it is never served from a production binary.
func (s *Server) registerUI(r *chi.Mux) {
	r.Get("/", s.handleSPA)
	r.Get("/components", s.handleComponents)
	r.Get("/components/*", s.handleComponents)
	r.Get("/assets/*", s.handleAsset)
	r.Get("/favicon.ico", func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	})
	r.NotFound(s.handleNotFound)
}

// handleComponents serves the SPA index.html only in dev mode; otherwise 404.
func (s *Server) handleComponents(w http.ResponseWriter, r *http.Request) {
	if !s.opts.Dev {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	s.serveIndex(w, r)
}

// handleSPA serves the SPA at the root.
func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	s.serveIndex(w, r)
}

// serveIndex serves the committed/built index.html with no-cache.
func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request) {
	b, err := fs.ReadFile(frontend.Dist, "dist/index.html")
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(b)
}

// handleAsset serves a built frontend asset (hashed JS/CSS/fonts).
func (s *Server) handleAsset(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/assets/")
	if strings.Contains(path, "..") {
		http.NotFound(w, r)
		return
	}
	b, err := fs.ReadFile(frontend.Dist, "dist/assets/"+path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ct := mime.TypeByExtension(filepath.Ext(path))
	if ct == "" {
		ct = http.DetectContentType(b)
	}
	w.Header().Set("Content-Type", ct)
	// Hashed assets are immutable; content changes only with a new hash.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Write(b)
}

// handleNotFound is the SPA fallback: unknown non-API paths serve the SPA
// (the client router renders the appropriate view, including 404). Unknown
// /v2 paths keep the API's plain 404.
func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, APIPrefix+"/") || strings.HasPrefix(r.URL.Path, "/v1/") {
		http.NotFound(w, r)
		return
	}
	s.serveIndex(w, r)
}
