package business

import (
	"errors"
	"sort"
	"strconv"
	"sync/atomic"

	"bytebytego/internal/geo"
	"bytebytego/internal/proximity/spatial"
)

// ErrInvalidLocation is returned when a business location is out of range.
var ErrInvalidLocation = errors.New("invalid location")

// ErrInvalidSearch is returned for a malformed nearby query.
var ErrInvalidSearch = errors.New("invalid search parameters")

// Service coordinates the repository (source of truth) and the spatial index
// (derived) so that every write keeps both consistent, and search runs the
// broad phase (index) followed by the narrow phase (exact distance).
type Service struct {
	repo  Repository
	index spatial.Index
	seq   int64 // monotonic counter for generated IDs
}

// NewService wires a repository and spatial index together.
func NewService(repo Repository, index spatial.Index) *Service {
	return &Service{repo: repo, index: index}
}

// Create assigns a new ID, persists the business, and adds it to the index.
// The caller-supplied ID is ignored.
func (s *Service) Create(b Business) (Business, error) {
	if !b.Location.Valid() {
		return Business{}, ErrInvalidLocation
	}
	b.ID = strconv.FormatInt(atomic.AddInt64(&s.seq, 1), 10)
	if err := s.repo.Create(b); err != nil {
		return Business{}, err
	}
	s.index.Insert(b.ID, b.Location)
	return b, nil
}

// Get returns the business with the given ID, or ErrNotFound.
func (s *Service) Get(id string) (Business, error) {
	return s.repo.Get(id)
}

// Update replaces the mutable fields of an existing business and re-indexes it
// if its location changed.
func (s *Service) Update(id string, b Business) (Business, error) {
	if !b.Location.Valid() {
		return Business{}, ErrInvalidLocation
	}
	existing, err := s.repo.Get(id)
	if err != nil {
		return Business{}, err
	}

	b.ID = existing.ID
	if err := s.repo.Update(b); err != nil {
		return Business{}, err
	}
	// Re-inserting under the same ID moves it to the new location; harmless if
	// unchanged.
	s.index.Insert(b.ID, b.Location)
	return b, nil
}

// Delete removes a business from both the repository and the index.
func (s *Service) Delete(id string) error {
	existing, err := s.repo.Get(id)
	if err != nil {
		return err
	}
	if err := s.repo.Delete(id); err != nil {
		return err
	}
	s.index.Delete(id, existing.Location)
	return nil
}

// Search returns businesses within radiusMeters of center, nearest first. When
// limit > 0 the result is capped at that many entries. It runs the index broad
// phase then refines candidates with exact haversine distance.
func (s *Service) Search(center geo.Point, radiusMeters float64, limit int) ([]SearchResult, error) {
	if !center.Valid() || radiusMeters <= 0 {
		return nil, ErrInvalidSearch
	}

	var results []SearchResult
	for _, id := range s.index.Nearby(center, radiusMeters) {
		b, err := s.repo.Get(id)
		if err != nil {
			continue // concurrently deleted; skip
		}
		d := geo.DistanceMeters(center, b.Location)
		if d <= radiusMeters {
			results = append(results, SearchResult{Business: b, DistanceMeters: d})
		}
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].DistanceMeters < results[j].DistanceMeters
	})
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}
