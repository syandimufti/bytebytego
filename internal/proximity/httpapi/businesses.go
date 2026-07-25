package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"bytebytego/internal/geo"
	"bytebytego/internal/proximity/business"
)

// businessRequest is the JSON body for create/update. Coordinates are flat to
// match the book's API (latitude/longitude at the top level).
type businessRequest struct {
	Name      string  `json:"name"`
	Address   string  `json:"address"`
	City      string  `json:"city"`
	State     string  `json:"state"`
	Country   string  `json:"country"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

func (r businessRequest) toDomain() business.Business {
	return business.Business{
		Name:     r.Name,
		Address:  r.Address,
		City:     r.City,
		State:    r.State,
		Country:  r.Country,
		Location: geo.Point{Lat: r.Latitude, Lng: r.Longitude},
	}
}

// businessResponse is the JSON representation of a business.
type businessResponse struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Address   string  `json:"address,omitempty"`
	City      string  `json:"city,omitempty"`
	State     string  `json:"state,omitempty"`
	Country   string  `json:"country,omitempty"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

func toResponse(b business.Business) businessResponse {
	return businessResponse{
		ID:        b.ID,
		Name:      b.Name,
		Address:   b.Address,
		City:      b.City,
		State:     b.State,
		Country:   b.Country,
		Latitude:  b.Location.Lat,
		Longitude: b.Location.Lng,
	}
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req businessRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	b, err := s.svc.Create(req.toDomain())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toResponse(b))
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	b, err := s.svc.Get(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toResponse(b))
}

func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var req businessRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	b, err := s.svc.Update(r.PathValue("id"), req.toDomain())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toResponse(b))
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.Delete(r.PathValue("id")); err != nil {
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
	case errors.Is(err, business.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, business.ErrInvalidLocation), errors.Is(err, business.ErrInvalidSearch):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}
