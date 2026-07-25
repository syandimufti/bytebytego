package spatial

import (
	"testing"

	"bytebytego/internal/geo"
)

// sample points: a cluster around downtown San Francisco plus a far-away point.
var samplePoints = map[string]geo.Point{
	"ferry-building":  {Lat: 37.7955, Lng: -122.3937},
	"union-square":    {Lat: 37.7880, Lng: -122.4075},
	"coit-tower":      {Lat: 37.8024, Lng: -122.4058},
	"twin-peaks":      {Lat: 37.7544, Lng: -122.4477},
	"oakland-far":     {Lat: 37.8044, Lng: -122.2712},
	"los-angeles-far": {Lat: 34.0522, Lng: -118.2437},
}

// bruteForceWithin returns the IDs whose exact distance to center is within
// radiusMeters, computed by scanning every point.
func bruteForceWithin(center geo.Point, radiusMeters float64) map[string]bool {
	within := map[string]bool{}
	for id, p := range samplePoints {
		if geo.DistanceMeters(center, p) <= radiusMeters {
			within[id] = true
		}
	}
	return within
}

func buildSampleIndex() *GeohashIndex {
	idx := NewGeohashIndex()
	for id, p := range samplePoints {
		idx.Insert(id, p)
	}
	return idx
}

func TestGeohashNearbyNoFalseNegatives(t *testing.T) {
	idx := buildSampleIndex()
	center := geo.Point{Lat: 37.7900, Lng: -122.4000} // near union square

	for _, radius := range []float64{500, 2000, 5000, 20000, 100000} {
		want := bruteForceWithin(center, radius)
		got := map[string]bool{}
		for _, id := range idx.Nearby(center, radius) {
			got[id] = true
		}
		for id := range want {
			if !got[id] {
				t.Errorf("radius %.0fm: %q is within radius but missing from candidates", radius, id)
			}
		}
	}
}

func TestGeohashNearbyExcludesDistant(t *testing.T) {
	idx := buildSampleIndex()
	center := geo.Point{Lat: 37.7900, Lng: -122.4000}

	// A tight radius around SF must not surface the Los Angeles point.
	for _, id := range idx.Nearby(center, 3000) {
		if id == "los-angeles-far" {
			t.Fatal("los-angeles-far should be pruned at a 3km radius")
		}
	}
}

func TestGeohashInsertUpdatesLocation(t *testing.T) {
	idx := NewGeohashIndex()
	idx.Insert("mover", geo.Point{Lat: 34.0522, Lng: -118.2437}) // start in LA
	idx.Insert("mover", geo.Point{Lat: 37.7900, Lng: -122.4000}) // move to SF

	center := geo.Point{Lat: 37.7900, Lng: -122.4000}
	if !contains(idx.Nearby(center, 1000), "mover") {
		t.Error("moved point should be found at its new SF location")
	}
	// Old LA location must no longer match.
	la := geo.Point{Lat: 34.0522, Lng: -118.2437}
	if contains(idx.Nearby(la, 1000), "mover") {
		t.Error("moved point should not be found at its old LA location")
	}
}

func TestGeohashDelete(t *testing.T) {
	idx := buildSampleIndex()
	center := geo.Point{Lat: 37.7955, Lng: -122.3937}

	if !contains(idx.Nearby(center, 500), "ferry-building") {
		t.Fatal("precondition: ferry-building should be present")
	}
	idx.Delete("ferry-building", samplePoints["ferry-building"])
	if contains(idx.Nearby(center, 500), "ferry-building") {
		t.Error("ferry-building should be gone after delete")
	}
}

func TestPrecisionForRadius(t *testing.T) {
	tests := []struct {
		radius float64
		want   int
	}{
		{1, 9},          // tiny radius -> finest precision
		{2000, 5},       // ~2km -> precision 5 (4.89km cell)
		{100000, 3},     // 100km -> precision 3 (156km cell)
		{9999999999, 1}, // absurdly large -> coarsest precision
	}
	for _, tt := range tests {
		if got := precisionForRadius(tt.radius); got != tt.want {
			t.Errorf("precisionForRadius(%v) = %d, want %d", tt.radius, got, tt.want)
		}
	}
}

func contains(ids []string, target string) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}
