// Package spatial provides pluggable spatial indexes over business IDs. An
// index answers the broad phase of proximity search: given a center and a
// radius it returns candidate IDs whose cells may fall inside the query
// circle. Callers refine those candidates with an exact distance check
// (geo.DistanceMeters), so an index is free to over-return but must never
// omit a point that truly lies within the radius.
package spatial

import "bytebytego/internal/geo"

// Index is the broad-phase spatial index. Implementations must be safe for
// concurrent use.
type Index interface {
	// Insert adds id at point p, replacing any previous location for id.
	Insert(id string, p geo.Point)
	// Delete removes id from the index.
	Delete(id string, p geo.Point)
	// Nearby returns candidate IDs near center within radiusMeters. The result
	// is a superset of the true matches; callers must refine by exact distance.
	Nearby(center geo.Point, radiusMeters float64) []string
}
