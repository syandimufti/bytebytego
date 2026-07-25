package presence

import (
	"sync"
	"testing"
	"time"

	"bytebytego/internal/geo"
)

var t0 = time.Date(2026, 7, 25, 10, 0, 0, 0, time.UTC)

const ttl = 10 * time.Minute

func TestSetGet(t *testing.T) {
	c := NewCache(ttl)
	p := geo.Point{Lat: -6.1754, Lng: 106.8272}

	c.Set("1", p, t0)

	got, at, ok := c.Get("1", t0.Add(time.Minute))
	if !ok || got != p || !at.Equal(t0) {
		t.Fatalf("Get = (%v, %v, %v), want (%v, %v, true)", got, at, ok, p, t0)
	}
}

func TestGetMissing(t *testing.T) {
	c := NewCache(ttl)
	if _, _, ok := c.Get("ghost", t0); ok {
		t.Fatal("Get of a user that never reported returned ok")
	}
}

func TestTTLBoundary(t *testing.T) {
	c := NewCache(ttl)
	c.Set("1", geo.Point{Lat: 1, Lng: 2}, t0)

	if _, _, ok := c.Get("1", t0.Add(ttl)); !ok {
		t.Fatal("entry aged exactly ttl should still be live")
	}
	if _, _, ok := c.Get("1", t0.Add(ttl+time.Nanosecond)); ok {
		t.Fatal("entry aged ttl+1ns should be expired")
	}
}

func TestSetRefreshes(t *testing.T) {
	c := NewCache(ttl)
	c.Set("1", geo.Point{Lat: 1, Lng: 2}, t0)

	// Re-report just before expiry: both the point and the clock move.
	moved := geo.Point{Lat: 3, Lng: 4}
	c.Set("1", moved, t0.Add(9*time.Minute))

	got, at, ok := c.Get("1", t0.Add(15*time.Minute))
	if !ok || got != moved || !at.Equal(t0.Add(9*time.Minute)) {
		t.Fatalf("after refresh: Get = (%v, %v, %v), want (%v, %v, true)",
			got, at, ok, moved, t0.Add(9*time.Minute))
	}
}

func TestOnline(t *testing.T) {
	c := NewCache(ttl)
	c.Set("1", geo.Point{Lat: 1, Lng: 2}, t0)

	tests := []struct {
		name string
		id   string
		now  time.Time
		want bool
	}{
		{"fresh", "1", t0.Add(time.Second), true},
		{"expired", "1", t0.Add(ttl + time.Second), false},
		{"never reported", "2", t0, false},
	}
	for _, tt := range tests {
		if got := c.Online(tt.id, tt.now); got != tt.want {
			t.Errorf("%s: Online = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// TestConcurrentAccess exists for the race detector.
func TestConcurrentAccess(t *testing.T) {
	c := NewCache(ttl)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			id := string(rune('a' + g%3))
			for i := 0; i < 200; i++ {
				c.Set(id, geo.Point{Lat: float64(i)}, t0.Add(time.Duration(i)))
				c.Get(id, t0.Add(time.Duration(i)))
				c.Online(id, t0)
			}
		}(g)
	}
	wg.Wait()
}
