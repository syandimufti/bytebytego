package friends

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

// ErrNotFound is returned when a user ID does not exist.
var ErrNotFound = errors.New("user not found")

// ErrExists is returned when adding a user whose ID is already taken.
var ErrExists = errors.New("user already exists")

// Repository is the read interface the Service needs. Users and friendships
// are owned by "existing services" in the book's design, so this system never
// mutates them — mutation lives only on MemRepository, for seeding and tests.
type Repository interface {
	Get(id string) (User, error)
	All() []User
	// Friends returns the IDs of id's friends, sorted, or ErrNotFound.
	Friends(id string) ([]string, error)
}

// MemRepository is an in-memory user store with a symmetric friendship graph,
// safe for concurrent use.
type MemRepository struct {
	mu      sync.RWMutex
	users   map[string]User
	friends map[string]map[string]struct{}
}

// NewMemRepository returns an empty in-memory repository.
func NewMemRepository() *MemRepository {
	return &MemRepository{
		users:   make(map[string]User),
		friends: make(map[string]map[string]struct{}),
	}
}

// Add registers a user, or returns ErrExists if the ID is taken.
func (r *MemRepository) Add(u User) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.users[u.ID]; ok {
		return ErrExists
	}
	r.users[u.ID] = u
	r.friends[u.ID] = make(map[string]struct{})
	return nil
}

// Befriend records a symmetric friendship between two existing users. It is
// idempotent; befriending yourself is an error.
func (r *MemRepository) Befriend(a, b string) error {
	if a == b {
		return fmt.Errorf("user %q cannot befriend themselves", a)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range []string{a, b} {
		if _, ok := r.users[id]; !ok {
			return fmt.Errorf("befriend %q: %w", id, ErrNotFound)
		}
	}
	r.friends[a][b] = struct{}{}
	r.friends[b][a] = struct{}{}
	return nil
}

func (r *MemRepository) Get(id string) (User, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	u, ok := r.users[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

func (r *MemRepository) All() []User {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]User, 0, len(r.users))
	for _, u := range r.users {
		out = append(out, u)
	}
	return out
}

func (r *MemRepository) Friends(id string) ([]string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	set, ok := r.friends[id]
	if !ok {
		return nil, ErrNotFound
	}
	out := make([]string, 0, len(set))
	for fid := range set {
		out = append(out, fid)
	}
	sort.Strings(out)
	return out, nil
}
