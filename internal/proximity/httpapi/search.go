package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"bytebytego/internal/geo"
)

// searchItem is one hit in a nearby search: a business plus its distance.
type searchItem struct {
	businessResponse
	DistanceMeters float64 `json:"distance_meters"`
}

// searchResponse is the nearby-search payload.
type searchResponse struct {
	Total      int          `json:"total"`
	Businesses []searchItem `json:"businesses"`
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	lat, err := requiredFloat(q.Get("latitude"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "latitude: "+err.Error())
		return
	}
	lng, err := requiredFloat(q.Get("longitude"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "longitude: "+err.Error())
		return
	}
	radius, err := requiredFloat(q.Get("radius"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "radius: "+err.Error())
		return
	}

	// limit is optional; 0 means no cap.
	limit := 0
	if v := q.Get("limit"); v != "" {
		if limit, err = strconv.Atoi(v); err != nil || limit < 0 {
			writeError(w, http.StatusBadRequest, "limit: must be a non-negative integer")
			return
		}
	}

	results, err := s.svc.Search(geo.Point{Lat: lat, Lng: lng}, radius, limit)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	items := make([]searchItem, 0, len(results))
	for _, res := range results {
		items = append(items, searchItem{
			businessResponse: toResponse(res.Business),
			DistanceMeters:   res.DistanceMeters,
		})
	}
	writeJSON(w, http.StatusOK, searchResponse{Total: len(items), Businesses: items})
}

// requiredFloat parses a mandatory float query parameter.
func requiredFloat(raw string) (float64, error) {
	if raw == "" {
		return 0, errors.New("required parameter is missing")
	}
	return strconv.ParseFloat(raw, 64)
}
