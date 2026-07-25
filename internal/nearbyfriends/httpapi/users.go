package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"bytebytego/internal/geo"
	"bytebytego/internal/nearbyfriends/friends"
)

// locationRequest is the JSON body for a location report. Coordinates are
// flat to match the book's API (latitude/longitude at the top level).
type locationRequest struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// userResponse is one roster entry.
type userResponse struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	FriendIDs []string `json:"friend_ids"`
}

// usersResponse is the roster payload. In the book, users and friendships
// come from existing services; this endpoint stands in for them.
type usersResponse struct {
	Total int            `json:"total"`
	Users []userResponse `json:"users"`
}

func (s *Server) handleUsers(w http.ResponseWriter, _ *http.Request) {
	rosters := s.svc.Users()
	users := make([]userResponse, 0, len(rosters))
	for _, ro := range rosters {
		friendIDs := ro.FriendIDs
		if friendIDs == nil {
			friendIDs = []string{} // serialize as [], not null
		}
		users = append(users, userResponse{ID: ro.User.ID, Name: ro.User.Name, FriendIDs: friendIDs})
	}
	writeJSON(w, http.StatusOK, usersResponse{Total: len(users), Users: users})
}

func (s *Server) handleUpdateLocation(w http.ResponseWriter, r *http.Request) {
	var req locationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p := geo.Point{Lat: req.Latitude, Lng: req.Longitude}
	if err := s.svc.UpdateLocation(r.PathValue("id"), p); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// writeServiceError maps domain errors to HTTP status codes.
func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, friends.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, friends.ErrInvalidLocation), errors.Is(err, friends.ErrInvalidRadius):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}
