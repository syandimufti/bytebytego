package spatial

import (
	"math"
	"sync"

	"bytebytego/internal/geo"
)

const (
	// defaultQuadCapacity is how many entries a leaf holds before it splits.
	defaultQuadCapacity = 8
	// maxQuadDepth bounds recursion so co-located points can't split forever.
	maxQuadDepth    = 24
	metersPerDegLat = 111320.0
)

// rect is an axis-aligned lat/lng bounding box.
type rect struct {
	minLat, minLng, maxLat, maxLng float64
}

func (r rect) contains(p geo.Point) bool {
	return p.Lat >= r.minLat && p.Lat <= r.maxLat &&
		p.Lng >= r.minLng && p.Lng <= r.maxLng
}

func (r rect) intersects(o rect) bool {
	return !(o.minLat > r.maxLat || o.maxLat < r.minLat ||
		o.minLng > r.maxLng || o.maxLng < r.minLng)
}

type quadEntry struct {
	id string
	p  geo.Point
}

// quadNode is a node in the quadtree. A leaf holds entries; once it exceeds
// capacity (and is above the depth limit) it splits into four children and
// becomes internal.
type quadNode struct {
	bounds   rect
	depth    int
	entries  []quadEntry
	children [4]*quadNode // all nil => leaf
}

func (n *quadNode) isLeaf() bool { return n.children[0] == nil }

// child returns the quadrant of n that owns point p. Selection is by midpoint
// comparison, so it is total and never assigns a point to two quadrants.
func (n *quadNode) child(p geo.Point) *quadNode {
	midLat := (n.bounds.minLat + n.bounds.maxLat) / 2
	midLng := (n.bounds.minLng + n.bounds.maxLng) / 2
	north := p.Lat >= midLat
	east := p.Lng >= midLng
	switch {
	case north && !east:
		return n.children[0] // NW
	case north && east:
		return n.children[1] // NE
	case !north && !east:
		return n.children[2] // SW
	default:
		return n.children[3] // SE
	}
}

func (n *quadNode) insert(e quadEntry) {
	if !n.isLeaf() {
		n.child(e.p).insert(e)
		return
	}
	n.entries = append(n.entries, e)
	if len(n.entries) > defaultQuadCapacity && n.depth < maxQuadDepth {
		n.subdivide()
	}
}

func (n *quadNode) subdivide() {
	b := n.bounds
	midLat := (b.minLat + b.maxLat) / 2
	midLng := (b.minLng + b.maxLng) / 2
	d := n.depth + 1
	n.children[0] = &quadNode{bounds: rect{midLat, b.minLng, b.maxLat, midLng}, depth: d} // NW
	n.children[1] = &quadNode{bounds: rect{midLat, midLng, b.maxLat, b.maxLng}, depth: d} // NE
	n.children[2] = &quadNode{bounds: rect{b.minLat, b.minLng, midLat, midLng}, depth: d} // SW
	n.children[3] = &quadNode{bounds: rect{b.minLat, midLng, midLat, b.maxLng}, depth: d} // SE

	entries := n.entries
	n.entries = nil
	for _, e := range entries {
		n.child(e.p).insert(e)
	}
}

func (n *quadNode) remove(id string, p geo.Point) bool {
	if !n.isLeaf() {
		return n.child(p).remove(id, p)
	}
	for i, e := range n.entries {
		if e.id == id {
			n.entries = append(n.entries[:i], n.entries[i+1:]...)
			return true
		}
	}
	return false
}

// query appends the IDs of entries inside box to out, descending only into
// children whose bounds intersect box.
func (n *quadNode) query(box rect, out *[]string) {
	if !n.bounds.intersects(box) {
		return
	}
	if !n.isLeaf() {
		for _, c := range n.children {
			c.query(box, out)
		}
		return
	}
	for _, e := range n.entries {
		if box.contains(e.p) {
			*out = append(*out, e.id)
		}
	}
}

// QuadtreeIndex indexes IDs in a point-region quadtree over the whole globe.
// It satisfies Index by returning candidates inside the query circle's bounding
// box; since that box fully contains the circle, no in-radius point is missed.
type QuadtreeIndex struct {
	mu     sync.RWMutex
	root   *quadNode
	points map[string]geo.Point
}

// NewQuadtreeIndex returns an empty quadtree covering the entire globe.
func NewQuadtreeIndex() *QuadtreeIndex {
	return &QuadtreeIndex{
		root:   &quadNode{bounds: rect{-90, -180, 90, 180}},
		points: make(map[string]geo.Point),
	}
}

func (q *QuadtreeIndex) Insert(id string, p geo.Point) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if old, ok := q.points[id]; ok {
		q.root.remove(id, old)
	}
	q.points[id] = p
	q.root.insert(quadEntry{id: id, p: p})
}

func (q *QuadtreeIndex) Delete(id string, p geo.Point) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if stored, ok := q.points[id]; ok {
		p = stored
	}
	q.root.remove(id, p)
	delete(q.points, id)
}

func (q *QuadtreeIndex) Nearby(center geo.Point, radiusMeters float64) []string {
	q.mu.RLock()
	defer q.mu.RUnlock()
	var ids []string
	q.root.query(boundingBox(center, radiusMeters), &ids)
	return ids
}

// boundingBox returns the lat/lng rectangle that circumscribes a circle of
// radiusMeters around center. Longitude degrees shrink with latitude, hence the
// cosine term (clamped near the poles).
func boundingBox(center geo.Point, radiusMeters float64) rect {
	dLat := radiusMeters / metersPerDegLat
	cos := math.Cos(center.Lat * math.Pi / 180)
	if cos < 1e-12 {
		cos = 1e-12
	}
	dLng := radiusMeters / (metersPerDegLat * cos)
	return rect{
		minLat: center.Lat - dLat,
		minLng: center.Lng - dLng,
		maxLat: center.Lat + dLat,
		maxLng: center.Lng + dLng,
	}
}
