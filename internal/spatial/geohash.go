package spatial

import (
	"sync"

	"bytebytego/internal/geo"
)

// maxPrecision is the finest geohash length the index buckets at (~4.7m cells).
const maxPrecision = 9

// cellMinMeters maps a geohash precision to the smaller (latitude) dimension of
// its cell in meters. Used to pick a query precision whose 3x3 neighbor block
// is guaranteed to cover a circle of the requested radius.
var cellMinMeters = [maxPrecision + 1]float64{
	0: 0,
	1: 5000000,
	2: 625000,
	3: 156000,
	4: 19500,
	5: 4890,
	6: 610,
	7: 152,
	8: 19,
	9: 4.7,
}

// precisionForRadius returns the finest geohash precision whose cell is still at
// least as large as radiusMeters. At that precision the center cell plus its 8
// neighbors always cover the query circle, so search yields no false negatives.
func precisionForRadius(radiusMeters float64) int {
	prec := 1
	for p := 1; p <= maxPrecision; p++ {
		if cellMinMeters[p] >= radiusMeters {
			prec = p
		}
	}
	return prec
}

// GeohashIndex buckets IDs by geohash prefix at every precision level. Querying
// at the precision chosen for the radius turns proximity search into a handful
// of map lookups (the center cell and its 8 neighbors).
type GeohashIndex struct {
	mu     sync.RWMutex
	grid   [maxPrecision + 1]map[string]map[string]struct{} // grid[p][prefix] = set of ids
	points map[string]geo.Point                             // id -> last known point
}

// NewGeohashIndex returns an empty geohash index.
func NewGeohashIndex() *GeohashIndex {
	g := &GeohashIndex{points: make(map[string]geo.Point)}
	for p := 1; p <= maxPrecision; p++ {
		g.grid[p] = make(map[string]map[string]struct{})
	}
	return g
}

// Insert adds id at point p, replacing any previous location.
func (g *GeohashIndex) Insert(id string, p geo.Point) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if old, ok := g.points[id]; ok {
		g.removeLocked(id, old)
	}
	g.points[id] = p
	for prec := 1; prec <= maxPrecision; prec++ {
		h := geo.Encode(p, prec)
		set := g.grid[prec][h]
		if set == nil {
			set = make(map[string]struct{})
			g.grid[prec][h] = set
		}
		set[id] = struct{}{}
	}
}

// Delete removes id from the index. The stored point is used when known so the
// removal stays correct even if the caller passes stale coordinates.
func (g *GeohashIndex) Delete(id string, p geo.Point) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if stored, ok := g.points[id]; ok {
		p = stored
	}
	g.removeLocked(id, p)
}

// removeLocked deletes id's entries for point p across all precisions. Callers
// must hold g.mu.
func (g *GeohashIndex) removeLocked(id string, p geo.Point) {
	for prec := 1; prec <= maxPrecision; prec++ {
		h := geo.Encode(p, prec)
		if set := g.grid[prec][h]; set != nil {
			delete(set, id)
			if len(set) == 0 {
				delete(g.grid[prec], h)
			}
		}
	}
	delete(g.points, id)
}

// Nearby returns candidate IDs whose cell (at the radius-appropriate precision)
// is the center cell or one of its 8 neighbors.
func (g *GeohashIndex) Nearby(center geo.Point, radiusMeters float64) []string {
	g.mu.RLock()
	defer g.mu.RUnlock()

	prec := precisionForRadius(radiusMeters)
	hash := geo.Encode(center, prec)
	prefixes := append([]string{hash}, geo.Neighbors(hash)...)

	seen := make(map[string]struct{})
	var ids []string
	for _, prefix := range prefixes {
		for id := range g.grid[prec][prefix] {
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	return ids
}
