package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// keepaliveInterval is how often an idle stream emits a comment frame, so
// proxies don't kill the connection and dead clients are noticed by a failed
// write instead of lingering forever.
const keepaliveInterval = 25 * time.Second

// locationEvent is the SSE "location" event payload.
type locationEvent struct {
	UserID    string    `json:"user_id"`
	Name      string    `json:"name"`
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	UpdatedAt time.Time `json:"updated_at"`
}

// handleStream is the SSE endpoint: it subscribes to the user's topic and
// forwards every friend location update as an `event: location` frame. The
// stream is deliberately not radius-filtered — radius semantics belong to the
// snapshot endpoint; clients compute display distance themselves.
//
// The stream ends when the client disconnects, the server shuts down (both
// cancel the request context), or the hub drops this subscriber for falling
// behind (channel closed) — EventSource clients auto-reconnect and re-sync.
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	updates, cancel, err := s.svc.Subscribe(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err) // still plain JSON: no stream bytes sent yet
		return
	}
	defer cancel()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")

	// Every frame is flushed immediately; buffered SSE looks like a hang.
	rc := http.NewResponseController(w)
	if _, err := fmt.Fprint(w, ": connected\n\n"); err != nil {
		return
	}
	if err := rc.Flush(); err != nil {
		return
	}

	keepalive := time.NewTicker(keepaliveInterval)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case u, ok := <-updates:
			if !ok {
				return // dropped by the hub for falling behind
			}
			data, err := json.Marshal(locationEvent{
				UserID:    u.UserID,
				Name:      u.Name,
				Latitude:  u.Location.Lat,
				Longitude: u.Location.Lng,
				UpdatedAt: u.At,
			})
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "event: location\ndata: %s\n\n", data); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		case <-keepalive.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
	}
}
