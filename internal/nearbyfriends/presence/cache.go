// Package presence keeps each user's last reported location with a TTL: a
// user is online iff their last report is no older than the TTL. It is the
// in-memory analog of the book's Redis location cache with expiring keys.
//
// Time is always a parameter, never read from a wall clock, so callers own
// the clock and tests pass literal instants.
package presence

import (
	"sync"
	"time"

	"bytebytego/internal/geo"
)

// Cache is a TTL location cache, safe for concurrent use.
type Cache struct {
	ttl time.Duration

	mu      sync.RWMutex
	entries map[string]entry
}

type entry struct {
	point geo.Point
	at    time.Time
}

// NewCache returns a cache whose entries expire ttl after their last Set.
// ttl must be positive (the caller validates its flag).
func NewCache(ttl time.Duration) *Cache {
	return &Cache{ttl: ttl, entries: make(map[string]entry)}
}

// Set records p as id's location reported at now, replacing any prior report.
func (c *Cache) Set(id string, p geo.Point, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[id] = entry{point: p, at: now}
}

// Get returns id's last location and report time. ok is false if id has
// never reported or the report is older than the TTL (now.Sub(at) > ttl).
//
// Expired entries are left in place rather than deleted: the user set is
// fixed and small (there is no user-creation API), so the map is bounded and
// a janitor would be dead code. Production would use Redis key expiry here.
func (c *Cache) Get(id string, now time.Time) (geo.Point, time.Time, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e, ok := c.entries[id]
	if !ok || now.Sub(e.at) > c.ttl {
		return geo.Point{}, time.Time{}, false
	}
	return e.point, e.at, true
}

// Online reports whether id has a live (unexpired) location.
func (c *Cache) Online(id string, now time.Time) bool {
	_, _, ok := c.Get(id, now)
	return ok
}
