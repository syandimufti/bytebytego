// Package httpapi exposes the nearby-friends service over HTTP/JSON, plus a
// Server-Sent Events stream for live friend location updates. Routing uses
// the Go 1.22 ServeMux method+path patterns. Server implements http.Handler.
package httpapi

import (
	"encoding/json"
	"net/http"

	"bytebytego/internal/nearbyfriends/friends"
)

// Server adapts a friends.Service to HTTP handlers.
type Server struct {
	svc *friends.Service
	// defaultRadius (meters) applies when a snapshot request omits ?radius=.
	// It is a request-parsing default, so it lives here, not in the Service.
	defaultRadius float64
	mux           *http.ServeMux
}

// NewServer builds a Server with all routes registered.
func NewServer(svc *friends.Service, defaultRadius float64) *Server {
	s := &Server{svc: svc, defaultRadius: defaultRadius, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /v1/users", s.handleUsers)
	s.mux.HandleFunc("PUT /v1/users/{id}/location", s.handleUpdateLocation)
	s.mux.HandleFunc("GET /v1/users/{id}/nearby-friends", s.handleNearbyFriends)
	s.mux.HandleFunc("GET /v1/users/{id}/stream", s.handleStream)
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
