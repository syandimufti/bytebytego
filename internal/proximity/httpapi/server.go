// Package httpapi exposes the proximity service over HTTP/JSON. Routing uses
// the Go 1.22 ServeMux method+path patterns, so no third-party router is
// needed. Server implements http.Handler.
package httpapi

import (
	"encoding/json"
	"net/http"

	"bytebytego/internal/proximity/business"
)

// Server adapts a business.Service to HTTP handlers.
type Server struct {
	svc *business.Service
	mux *http.ServeMux
}

// NewServer builds a Server with all routes registered.
func NewServer(svc *business.Service) *Server {
	s := &Server{svc: svc, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /v1/search/nearby", s.handleSearch)
	s.mux.HandleFunc("POST /v1/businesses", s.handleCreate)
	s.mux.HandleFunc("GET /v1/businesses/{id}", s.handleGet)
	s.mux.HandleFunc("PUT /v1/businesses/{id}", s.handleUpdate)
	s.mux.HandleFunc("DELETE /v1/businesses/{id}", s.handleDelete)
	s.mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	// Subtree match: ServeMux prefers the more specific patterns above, so
	// this only catches paths that aren't API routes.
	s.mux.Handle("GET /", staticHandler())
}

// ServeHTTP satisfies http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
