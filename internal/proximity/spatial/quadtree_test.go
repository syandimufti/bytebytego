package spatial

import (
	"fmt"
	"testing"

	"bytebytego/internal/geo"
)

// refineWith applies the exact-distance narrow phase to an index's candidates,
// mirroring what business.Service does. For a correct index this equals the
// brute-force answer exactly.
func refineWith(idx Index, points map[string]geo.Point, center geo.Point, radius float64) map[string]bool {
	out := map[string]bool{}
	for _, id := range idx.Nearby(center, radius) {
		if p, ok := points[id]; ok && geo.DistanceMeters(center, p) <= radius {
			out[id] = true
		}
	}
	return out
}

func bruteForceWithinPoints(points map[string]geo.Point, center geo.Point, radius float64) map[string]bool {
	out := map[string]bool{}
	for id, p := range points {
		if geo.DistanceMeters(center, p) <= radius {
			out[id] = true
		}
	}
	return out
}

func equalSets(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

func buildSampleQuadtree() *QuadtreeIndex {
	idx := NewQuadtreeIndex()
	for id, p := range samplePoints {
		idx.Insert(id, p)
	}
	return idx
}

// TestIndexParity is the core guarantee: geohash and quadtree, after refining,
// return the same result as a brute-force scan — for a range of centers and
// radii. This is what makes the index pluggable.
func TestIndexParity(t *testing.T) {
	gh := buildSampleIndex()
	qt := buildSampleQuadtree()

	centers := []geo.Point{
		{Lat: 37.79, Lng: -122.40},
		{Lat: 37.80, Lng: -122.41},
		{Lat: 34.05, Lng: -118.24}, // near LA
	}
	radii := []float64{500, 2000, 5000, 20000, 100000, 1000000}

	for _, c := range centers {
		for _, r := range radii {
			want := bruteForceWithinPoints(samplePoints, c, r)
			if got := refineWith(gh, samplePoints, c, r); !equalSets(got, want) {
				t.Errorf("geohash mismatch at center %v r=%.0f: got %v want %v", c, r, got, want)
			}
			if got := refineWith(qt, samplePoints, c, r); !equalSets(got, want) {
				t.Errorf("quadtree mismatch at center %v r=%.0f: got %v want %v", c, r, got, want)
			}
		}
	}
}

// TestQuadtreeSubdivision inserts far more points than a leaf's capacity,
// forcing many splits, and verifies queries stay exact.
func TestQuadtreeSubdivision(t *testing.T) {
	points := map[string]geo.Point{}
	i := 0
	for lat := 37.70; lat <= 37.81; lat += 0.01 {
		for lng := -122.52; lng <= -122.36; lng += 0.01 {
			points[fmt.Sprintf("g%d", i)] = geo.Point{Lat: lat, Lng: lng}
			i++
		}
	}
	if len(points) <= defaultQuadCapacity {
		t.Fatalf("test needs > %d points to force subdivision, has %d", defaultQuadCapacity, len(points))
	}

	qt := NewQuadtreeIndex()
	for id, p := range points {
		qt.Insert(id, p)
	}

	for _, r := range []float64{300, 1000, 3000} {
		center := geo.Point{Lat: 37.77, Lng: -122.44}
		want := bruteForceWithinPoints(points, center, r)
		got := refineWith(qt, points, center, r)
		if !equalSets(got, want) {
			t.Errorf("subdivided quadtree wrong at r=%.0f: got %d results, want %d", r, len(got), len(want))
		}
	}
}

func TestQuadtreeInsertUpdatesLocation(t *testing.T) {
	qt := NewQuadtreeIndex()
	qt.Insert("mover", geo.Point{Lat: 34.0522, Lng: -118.2437}) // LA
	qt.Insert("mover", geo.Point{Lat: 37.7900, Lng: -122.4000}) // move to SF

	if !contains(qt.Nearby(geo.Point{Lat: 37.7900, Lng: -122.4000}, 1000), "mover") {
		t.Error("moved point should be found at new SF location")
	}
	if contains(qt.Nearby(geo.Point{Lat: 34.0522, Lng: -118.2437}, 1000), "mover") {
		t.Error("moved point should not remain at old LA location")
	}
}

func TestQuadtreeDelete(t *testing.T) {
	qt := buildSampleQuadtree()
	center := geo.Point{Lat: 37.7955, Lng: -122.3937}

	if !contains(qt.Nearby(center, 500), "ferry-building") {
		t.Fatal("precondition: ferry-building present")
	}
	qt.Delete("ferry-building", samplePoints["ferry-building"])
	if contains(qt.Nearby(center, 500), "ferry-building") {
		t.Error("ferry-building should be gone after delete")
	}
}

func TestBoundingBoxContainsCircleExtremes(t *testing.T) {
	center := geo.Point{Lat: 37.79, Lng: -122.40}
	radius := 1000.0
	box := boundingBox(center, radius)

	// The due-north point at exactly the radius must fall inside the box.
	north := geo.Point{Lat: center.Lat + radius/metersPerDegLat, Lng: center.Lng}
	if !box.contains(north) {
		t.Error("bounding box should contain the northern extreme of the circle")
	}
}
