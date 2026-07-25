package httpapi

import (
	"net/http"
	"strconv"
	"time"
)

// selfLocation is the requester's own presence, or null when offline. It is a
// pointer field so "offline" serializes as null rather than a fake (0,0).
type selfLocation struct {
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	UpdatedAt time.Time `json:"updated_at"`
}

// nearbyFriendItem is one online friend within the radius.
type nearbyFriendItem struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Latitude       float64   `json:"latitude"`
	Longitude      float64   `json:"longitude"`
	DistanceMeters float64   `json:"distance_meters"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// nearbyResponse is the snapshot payload, nearest friend first.
type nearbyResponse struct {
	Self         *selfLocation      `json:"self"`
	RadiusMeters float64            `json:"radius_meters"`
	Total        int                `json:"total"`
	Friends      []nearbyFriendItem `json:"friends"`
}

func (s *Server) handleNearbyFriends(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	// radius is optional; the -radius flag provides the default.
	radius := s.defaultRadius
	if v := r.URL.Query().Get("radius"); v != "" {
		var err error
		if radius, err = strconv.ParseFloat(v, 64); err != nil {
			writeError(w, http.StatusBadRequest, "radius: "+err.Error())
			return
		}
	}

	results, err := s.svc.NearbyFriends(id, radius)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	var self *selfLocation
	if p, at, online, err := s.svc.Location(id); err == nil && online {
		self = &selfLocation{Latitude: p.Lat, Longitude: p.Lng, UpdatedAt: at}
	}

	items := make([]nearbyFriendItem, 0, len(results))
	for _, res := range results {
		items = append(items, nearbyFriendItem{
			ID:             res.User.ID,
			Name:           res.User.Name,
			Latitude:       res.Location.Lat,
			Longitude:      res.Location.Lng,
			DistanceMeters: res.DistanceMeters,
			UpdatedAt:      res.UpdatedAt,
		})
	}
	writeJSON(w, http.StatusOK, nearbyResponse{
		Self:         self,
		RadiusMeters: radius,
		Total:        len(items),
		Friends:      items,
	})
}
