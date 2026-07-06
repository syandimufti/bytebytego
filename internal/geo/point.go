// Package geo provides stateless geographic primitives shared by the spatial
// indexes: a lat/lng Point, great-circle distance, and geohash encoding.
package geo

import "math"

// earthRadiusMeters is the mean radius of the Earth, used by the haversine
// formula. Good enough for proximity search at city scale.
const earthRadiusMeters = 6371000.0

// Point is a location on the Earth's surface in decimal degrees.
type Point struct {
	Lat float64 `json:"latitude"`
	Lng float64 `json:"longitude"`
}

// Valid reports whether the point's coordinates are within the legal ranges of
// latitude [-90, 90] and longitude [-180, 180].
func (p Point) Valid() bool {
	return p.Lat >= -90 && p.Lat <= 90 && p.Lng >= -180 && p.Lng <= 180
}

// DistanceMeters returns the great-circle distance between a and b in meters
// using the haversine formula. It is the single source of truth for the exact
// distance refinement step performed after an index returns candidates.
func DistanceMeters(a, b Point) float64 {
	lat1 := radians(a.Lat)
	lat2 := radians(b.Lat)
	dLat := radians(b.Lat - a.Lat)
	dLng := radians(b.Lng - a.Lng)

	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLng/2)*math.Sin(dLng/2)

	return 2 * earthRadiusMeters * math.Asin(math.Sqrt(h))
}

func radians(deg float64) float64 {
	return deg * math.Pi / 180
}
