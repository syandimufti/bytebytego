package business

import (
	"errors"
	"sync"
)

// ErrNotFound is returned when a business ID does not exist.
var ErrNotFound = errors.New("business not found")

// ErrExists is returned when creating a business whose ID is already taken.
var ErrExists = errors.New("business already exists")

// Repository persists businesses. It is the source of truth; the spatial index
// is a derived structure kept in sync by the Service.
type Repository interface {
	Get(id string) (Business, error)
	All() []Business
	Create(b Business) error
	Update(b Business) error
	Delete(id string) error
}

// MemRepository is an in-memory Repository backed by a map, safe for concurrent
// use. Suitable for a single-binary deployment; swap in a database-backed
// implementation without touching the Service.
type MemRepository struct {
	mu    sync.RWMutex
	items map[string]Business
}

// NewMemRepository returns an empty in-memory repository.
func NewMemRepository() *MemRepository {
	return &MemRepository{items: make(map[string]Business)}
}

func (r *MemRepository) Get(id string) (Business, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	b, ok := r.items[id]
	if !ok {
		return Business{}, ErrNotFound
	}
	return b, nil
}

func (r *MemRepository) All() []Business {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Business, 0, len(r.items))
	for _, b := range r.items {
		out = append(out, b)
	}
	return out
}

func (r *MemRepository) Create(b Business) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.items[b.ID]; ok {
		return ErrExists
	}
	r.items[b.ID] = b
	return nil
}

func (r *MemRepository) Update(b Business) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.items[b.ID]; !ok {
		return ErrNotFound
	}
	r.items[b.ID] = b
	return nil
}

func (r *MemRepository) Delete(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.items[id]; !ok {
		return ErrNotFound
	}
	delete(r.items, id)
	return nil
}
