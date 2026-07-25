# Building the Proximity Service, step by step

A build-from-scratch tutorial for Chapter 1 of *System Design Interview — An
Insider's Guide, Vol. 2* (Alex Xu): the **Proximity Service** — "find businesses
within a radius of a location", the core of Yelp-style nearby search.

The book designs the system at planet scale (load balancers, sharded databases,
Redis clusters). This tutorial builds a faithful **single-binary, in-memory**
version of that design in Go, standard library only. Every step tells you:

1. **Book concept** — which part of the chapter you are implementing, and what
   the real distributed design does vs. what this version deliberately
   simplifies.
2. **What you build** — the types and functions, with the key code.
3. **Checkpoint** — a command to run before moving on.

**How to use this guide.** The recommended way is to create a fresh directory
and type the code yourself, step by step — this repository is the answer key,
and every step names the reference file (e.g. `internal/geo/point.go`) you can
compare against or copy from when stuck. If you'd rather read along, follow the
file references in order; they are listed in dependency order.

**Prerequisite:** Go 1.22+ (the HTTP layer uses `ServeMux` method+path routing
added in 1.22).

How the tutorial maps to the book's four-step interview framework:

| Book step | Tutorial steps |
|---|---|
| Step 1 — Understand the problem, establish scope | Step 0 |
| Step 2 — High-level design (API, data model, algorithms) | Steps 1–7 |
| Step 3 — Design deep dive (scaling, caching, index choice) | Steps 8–12 |
| Step 4 — Wrap up | Step 13 |

---

## Step 0 — Understand the problem, set up the project

### Book concept

The chapter starts by scoping the system:

**Functional requirements**
- Return all businesses within a user-specified radius of a location.
- Business owners can add, update, and delete businesses; changes do **not**
  need to appear in search in real time.
- Customers can view business details.

**Non-functional requirements**
- Low latency for search, high availability, scalability.

**Back-of-envelope** (book numbers): ~100M daily users each doing ~5 searches
→ **~5,000 search QPS**, against ~200M businesses that change rarely. The
system is **overwhelmingly read-heavy**, and reads tolerate slightly stale
data. That asymmetry drives the whole design: it's why an eventually-consistent
derived index (geohash table, quadtree, cache) is acceptable, and why the read
path deserves its own data structure instead of hitting the business table.

### What you build

A Go module with the layered layout the rest of the tutorial fills in. Each
`internal/` package will depend only on the ones below it:

```
cmd/proximity      entrypoint: flags, wiring, seed data       (Step 11)
internal/proximity/httpapi   HTTP handlers, JSON DTOs, routing          (Step 10)
internal/proximity/business  domain model, repository, service          (Steps 8–9)
internal/proximity/spatial   Index interface + two implementations      (Steps 4–7)
internal/geo       Point, distance, geohash — pure functions  (Steps 1–3)
```

Set it up (the module name matters — the imports in every later step use it):

```sh
mkdir proximity && cd proximity
go mod init bytebytego
mkdir -p cmd/proximity internal/geo internal/proximity/spatial internal/proximity/business internal/proximity/httpapi
```

Copy the `Makefile` from the repo root — it's five one-line targets (`build`,
`run`, `test`, `test-one`, `fmt`/`vet`) you'll use as checkpoints throughout.

### Checkpoint

```sh
go build ./...   # compiles (nothing to build yet, but the module resolves)
```

---

## Step 1 — Geo primitives: `Point` and exact distance

**Reference:** `internal/geo/point.go`

### Book concept

Everything in the chapter is located by **latitude/longitude in decimal
degrees**. The final ranking step of nearby search needs the *exact*
great-circle distance between two coordinates — the book's design computes it
after candidate fetching, and so will ours. The standard formula is
**haversine** with a spherical-Earth approximation (mean radius 6,371 km),
accurate to ~0.5% — more than enough at city scale.

### What you build

`internal/geo/point.go` — a `Point`, coordinate validation, and haversine:

```go
// Package geo provides stateless geographic primitives shared by the spatial
// indexes: a lat/lng Point, great-circle distance, and geohash encoding.
package geo

import "math"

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
// using the haversine formula.
func DistanceMeters(a, b Point) float64 {
	lat1 := radians(a.Lat)
	lat2 := radians(b.Lat)
	dLat := radians(b.Lat - a.Lat)
	dLng := radians(b.Lng - a.Lng)

	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLng/2)*math.Sin(dLng/2)

	return 2 * earthRadiusMeters * math.Asin(math.Sqrt(h))
}

func radians(deg float64) float64 { return deg * math.Pi / 180 }
```

One design rule to hold onto for the whole project: **`DistanceMeters` is the
single source of truth for exact distance.** Indexes will approximate; only
this function decides whether a business is truly within the radius.

Write a test against known distances (see `internal/geo/point_test.go` —
SF→LA ≈ 559 km, NY→London ≈ 5,570 km, with a 1% tolerance) plus symmetry and
`Valid` edge cases.

### Checkpoint

```sh
go test ./internal/geo -run 'TestDistanceMeters|TestDistanceSymmetric|TestPointValid' -v
```

---

## Step 2 — The naive design: brute-force scan

**Reference:** `bruteForceWithinPoints` in `internal/proximity/spatial/quadtree_test.go`

### Book concept

Before any index, the book examines the obvious approach: a table of
businesses with `latitude` and `longitude` columns, queried with a 2D range
predicate (lat between X, lng between Y). Even with a B-tree index on each
column, each index alone returns a huge candidate set and intersecting them is
slow — **one-dimensional indexes can't answer a two-dimensional question
efficiently**. That's the motivation for everything in Steps 3–7: mapping 2D
locations into structures that cluster nearby points together (geohash,
quadtree, S2).

### What you build

The brute-force scan itself — about six lines:

```go
func bruteForceWithinPoints(points map[string]geo.Point, center geo.Point, radius float64) map[string]bool {
	out := map[string]bool{}
	for id, p := range points {
		if geo.DistanceMeters(center, p) <= radius {
			out[id] = true
		}
	}
	return out
}
```

Don't skip this step, and don't throw the code away. It goes in a test file,
because this repo's core testing pattern is: **the naive O(n) scan is the
oracle**. It is trivially correct, so every index you build later is tested by
comparing against it (Step 7) rather than against hand-computed candidate
lists. This mirrors how you'd validate a real geo index rollout: shadow-check
the fast path against a scan.

### Checkpoint

Nothing to run yet — this function becomes load-bearing in Step 7.

---

## Step 3 — Geohash: encode and neighbors

**Reference:** `internal/geo/geohash.go`

### Book concept

Geohash is the first real indexing option the book develops. The idea:
recursively bisect the world — longitude, then latitude, then longitude … —
emitting a `1` when the point is in the upper half and `0` otherwise, then pack
each 5 bits into a base32 character (alphabet omits `a`, `i`, `l`, `o`). Two
properties make it an index:

- **Prefix property:** a cell at precision *n* contains exactly the cells that
  share its first *n* characters. Truncating a hash zooms out.
- **Fixed grid per precision:** every added character divides the cell 32 ways,
  giving the book's precision table (level 4 ≈ 39.1 km × 19.5 km, level 5 ≈
  4.9 km × 4.9 km, level 6 ≈ 1.2 km × 0.61 km …). For radius search only
  levels ~4–6 matter.

**The boundary problem** (the part interviews probe): two adjacent cells are
*not* guaranteed to share a prefix — cells touching across the equator or
prime meridian can differ in every character. Worse, a query point near any
cell edge has true matches sitting in the bordering cell. So a geohash search
can never look at just one cell: it must also fetch the **8 neighbors**, which
requires an algorithm for "the cell to the north of this hash".

### What you build

`internal/geo/geohash.go`, two exported functions:

**`Encode(p Point, precision int) string`** — the bit-interleaving loop:

```go
const base32 = "0123456789bcdefghjkmnpqrstuvwxyz"

var bits = [5]int{16, 8, 4, 2, 1}

func Encode(p Point, precision int) string {
	latMin, latMax := -90.0, 90.0
	lngMin, lngMax := -180.0, 180.0

	var hash strings.Builder
	hash.Grow(precision)

	even := true // even bit position encodes longitude
	bit, ch := 0, 0

	for hash.Len() < precision {
		if even {
			mid := (lngMin + lngMax) / 2
			if p.Lng >= mid {
				ch |= bits[bit]
				lngMin = mid
			} else {
				lngMax = mid
			}
		} else {
			mid := (latMin + latMax) / 2
			if p.Lat >= mid {
				ch |= bits[bit]
				latMin = mid
			} else {
				latMax = mid
			}
		}

		even = !even
		if bit < 4 {
			bit++
		} else {
			hash.WriteByte(base32[ch])
			bit, ch = 0, 0
		}
	}
	return hash.String()
}
```

**`Neighbors(hash string) []string`** — the 8 surrounding cells, built from an
`adjacent(hash, direction)` helper that uses the classic lookup-table
algorithm: a table maps each final character to the character one cell over in
a given direction; if the character sits on the cell's border, recurse to step
the *parent* cell first. See `internal/geo/geohash.go:56` for the tables — they
are standard published constants, not something to derive by hand.

Tests to write (`internal/geo/geohash_test.go`): the canonical Wikipedia
example — `(57.64911, 10.40744)` at precision 11 is `"u4pruydqqvj"` — the
prefix property (`Encode(p, n) == Encode(p, 9)[:n]`), and adjacency round-trips
(one cell east then west lands back where you started).

### Checkpoint

```sh
go test ./internal/geo -run 'TestEncode|TestAdjacentRoundTrip|TestNeighbors' -v
```

---

## Step 4 — The `Index` interface: the contract that makes indexes pluggable

**Reference:** `internal/proximity/spatial/index.go`

### Book concept

The book presents geohash, quadtree, and Google S2 as *interchangeable options*
for the same job, and notes real systems run different ones (Bing/Uber on
geohash-style grids, Yext on quadtrees, Google on S2). They can be
interchangeable because nearby search is really **two phases**:

1. **Broad phase** — the index cheaply returns *candidates* near the query
   point (business IDs in matching cells).
2. **Narrow phase** — compute exact distance for each candidate, discard
   anything outside the radius, rank by distance.

The insight to encode in the type system: the broad phase is allowed to
**over-return but must never omit** a point actually within the radius. False
positives are fine (the narrow phase removes them); false negatives are bugs
(a missing restaurant no filter can recover). Any structure honoring that
contract is a valid index — which is exactly why they're swappable.

### What you build

`internal/proximity/spatial/index.go` — the whole file is one interface, and the doc
comments *are* the design:

```go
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
```

Notice what the interface does **not** contain: no distance filtering, no
sorting, no business data — just IDs. The narrow phase deliberately lives
elsewhere (Step 9), so index implementations stay small and cannot disagree on
results, only on performance.

### Checkpoint

`go build ./...` still compiles. The real verification is Step 7.

---

## Step 5 — `GeohashIndex`: proximity search as map lookups

**Reference:** `internal/proximity/spatial/geohash.go`

### Book concept

The book stores the geohash index as a database table with one row per
`(geohash, business_id)` pair — chosen over a JSON-array column because row
inserts/deletes are trivially concurrent-safe. A search becomes:
`SELECT business_id FROM geohash_index WHERE geohash IN (9 prefixes)` — the
query cell plus its 8 neighbors, at a precision chosen from the radius.

Two decisions to translate:

- **Which precision to query at?** Pick the precision whose cell is at least
  as large as the radius. Then the center cell plus its 8 neighbors form a 3×3
  block whose every interior point is within one cell-size of the center —
  guaranteed to cover the whole query circle. No false negatives, by geometry.
- **How to support any radius?** Index each business at *all* precisions 1–9
  up front (the book's table does the equivalent with `LIKE 'prefix%'` on a
  longer stored hash; explicit buckets per precision make it O(1) lookups).

### What you build

`internal/proximity/spatial/geohash.go`. The in-memory analog of the book's table is a
map per precision: `grid[precision][prefix] = set of ids`.

```go
const maxPrecision = 9

// cellMinMeters maps a geohash precision to the smaller (latitude) dimension of
// its cell in meters.
var cellMinMeters = [maxPrecision + 1]float64{
	1: 5000000, 2: 625000, 3: 156000, 4: 19500, 5: 4890,
	6: 610, 7: 152, 8: 19, 9: 4.7,
}

// precisionForRadius returns the finest geohash precision whose cell is still
// at least as large as radiusMeters.
func precisionForRadius(radiusMeters float64) int {
	prec := 1
	for p := 1; p <= maxPrecision; p++ {
		if cellMinMeters[p] >= radiusMeters {
			prec = p
		}
	}
	return prec
}

type GeohashIndex struct {
	mu     sync.RWMutex
	grid   [maxPrecision + 1]map[string]map[string]struct{} // grid[p][prefix] = set of ids
	points map[string]geo.Point                             // id -> last known point
}
```

(That table is the book's precision table, using each cell's *smaller*
dimension to stay conservative. For a 20 km radius the book picks precision 4;
this rule picks 3, because a level-4 cell is 19.5 km on its short side —
fractionally too small to guarantee coverage. Over-returning slightly is the
safe direction under the Step 4 contract.)

The three methods:

- **`Insert`** — remove any old entry for the ID (using the `points` map, so
  moves work), then add the ID to its bucket at every precision 1–9. See
  `internal/proximity/spatial/geohash.go:60`.
- **`Delete`** — look up the stored point (don't trust caller coordinates —
  they may be stale) and delete the ID from all 9 buckets.
- **`Nearby`** — the payoff, a handful of map reads:

```go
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
```

An `RWMutex` (many concurrent readers, exclusive writers) matches the
workload from Step 0: thousands of reads per second, rare writes.

Tests (`internal/proximity/spatial/geohash_test.go`): no-false-negatives against the
brute force from Step 2, distant points excluded after refinement, re-`Insert`
moves an ID, and `precisionForRadius` spot checks.

### Checkpoint

```sh
go test ./internal/proximity/spatial -run 'TestGeohash|TestPrecisionForRadius' -v
```

---

## Step 6 — `QuadtreeIndex`: the tree-based alternative

**Reference:** `internal/proximity/spatial/quadtree.go`

### Book concept

The quadtree is the book's second option: an **in-memory** tree (built per
server at startup, not persisted) that recursively splits the world into four
quadrants until each leaf holds no more than ~100 businesses. Where geohash
subdivides the world *uniformly*, a quadtree subdivides *adaptively* — dense
Jakarta gets deep, fine leaves; the ocean stays one giant empty leaf. The book
estimates all 200M businesses fit in ~1.7 GB, so a single server holds the
whole tree, and notes the operational costs geohash doesn't have: a rebuild
takes minutes, and incremental updates of a live tree are trickier than a row
insert.

### What you build

`internal/proximity/spatial/quadtree.go`, in two halves.

**The tree itself** — plain single-threaded structure:

```go
type rect struct{ minLat, minLng, maxLat, maxLng float64 }

type quadNode struct {
	bounds   rect
	depth    int
	entries  []quadEntry
	children [4]*quadNode // all nil => leaf
}
```

- `insert` descends to the owning leaf and appends; past capacity
  (`defaultQuadCapacity = 8` here — the book's 100, scaled to a toy dataset)
  the leaf `subdivide`s into NW/NE/SW/SE and redistributes.
- `maxQuadDepth = 24` stops subdivision: without it, two businesses at the
  *same coordinates* would split forever, since no split can separate them.
- `query(box)` collects entries inside a rectangle, descending only into
  children whose bounds intersect it — that pruning is the whole point of the
  tree.

**The `Index` adapter** — where the Step 4 contract is honored:

```go
func (q *QuadtreeIndex) Nearby(center geo.Point, radiusMeters float64) []string {
	q.mu.RLock()
	defer q.mu.RUnlock()
	var ids []string
	q.root.query(boundingBox(center, radiusMeters), &ids)
	return ids
}

// boundingBox returns the lat/lng rectangle that circumscribes a circle of
// radiusMeters around center.
func boundingBox(center geo.Point, radiusMeters float64) rect {
	dLat := radiusMeters / metersPerDegLat
	cos := math.Cos(center.Lat * math.Pi / 180)
	if cos < 1e-12 {
		cos = 1e-12
	}
	dLng := radiusMeters / (metersPerDegLat * cos)
	return rect{
		minLat: center.Lat - dLat, minLng: center.Lng - dLng,
		maxLat: center.Lat + dLat, maxLng: center.Lng + dLng,
	}
}
```

The tree answers rectangle queries, the contract asks about a circle — so
query the circle's **circumscribing bounding box**. The box fully contains the
circle, so nothing in-radius is missed (no false negatives); the corners
over-return, and Step 9's narrow phase trims them. The `cos(lat)` term is
because a degree of longitude shrinks toward the poles (~111 km at the
equator, 0 at the pole).

The book's third option, **Google S2** (space-filling Hilbert curve over the
sphere), is worth reading but not implemented here — after this step you'll
recognize it as just another `Index`.

Tests (`internal/proximity/spatial/quadtree_test.go`): subdivision actually happens under
load yet queries stay correct, moves and deletes work, and the bounding box
contains the circle's extreme points at high latitude.

### Checkpoint

```sh
go test ./internal/proximity/spatial -run 'TestQuadtree|TestBoundingBox' -v
```

---

## Step 7 — The parity test: proving the indexes are interchangeable

**Reference:** `TestIndexParity` in `internal/proximity/spatial/quadtree_test.go`

### Book concept

The chapter's implicit claim — geohash and quadtree are alternative answers to
the same question — becomes an executable test. This is the teaching crux of
the whole project: **swapping the index changes performance, never results.**

### What you build

Combine Step 2's brute force (the oracle) with a `refineWith` helper that
mimics the narrow phase, and assert both indexes agree with the oracle across
a grid of centers and radii:

```go
// refineWith applies the exact-distance narrow phase to an index's candidates,
// mirroring what business.Service does.
func refineWith(idx Index, points map[string]geo.Point, center geo.Point, radius float64) map[string]bool {
	out := map[string]bool{}
	for _, id := range idx.Nearby(center, radius) {
		if p, ok := points[id]; ok && geo.DistanceMeters(center, p) <= radius {
			out[id] = true
		}
	}
	return out
}

func TestIndexParity(t *testing.T) {
	gh := buildSampleIndex()    // GeohashIndex over shared sample points
	qt := buildSampleQuadtree() // QuadtreeIndex over the same points

	centers := []geo.Point{ /* ... */ }
	radii := []float64{500, 2000, 5000, 20000, 100000, 1000000}

	for _, c := range centers {
		for _, r := range radii {
			want := bruteForceWithinPoints(samplePoints, c, r)
			if got := refineWith(gh, samplePoints, c, r); !equalSets(got, want) {
				t.Errorf("geohash mismatch at center %v r=%.0f", c, r)
			}
			if got := refineWith(qt, samplePoints, c, r); !equalSets(got, want) {
				t.Errorf("quadtree mismatch at center %v r=%.0f", c, r)
			}
		}
	}
}
```

Note what is *not* asserted: the raw candidate sets. Those legitimately differ
(geohash over-returns a 3×3 cell block, quadtree a bounding box) and asserting
them would weld the test to one implementation. Only the **refined** result is
contractual. Keep that pattern for any index you add later.

### Checkpoint

```sh
make test-one PKG=./internal/proximity/spatial RUN=TestIndexParity
```

---

## Step 8 — The business domain: model and repository

**Reference:** `internal/proximity/business/model.go`, `internal/proximity/business/repository.go`

### Book concept

The book's data model has two stores with different jobs:

- The **business table** — full business details, the *source of truth*. At
  200M rows it must be sharded by ID.
- The **geospatial index** — tiny rows (hash + ID), *derived* from the truth,
  rebuildable, replicated rather than sharded.

Searches hit the index first and then hydrate details by ID. Keep that
truth-vs-derived distinction — it decides who wins when they disagree, and
it's why index staleness is tolerable but repository loss is not.

### What you build

**`internal/proximity/business/model.go`** — the entity, deliberately free of JSON tags
(the wire format is the HTTP layer's job, Step 10):

```go
// Business is a place that can be found by proximity search.
type Business struct {
	ID       string
	Name     string
	Address  string
	City     string
	State    string
	Country  string
	Location geo.Point
}

// SearchResult pairs a business with its exact distance from the query center.
type SearchResult struct {
	Business       Business
	DistanceMeters float64
}
```

**`internal/proximity/business/repository.go`** — the source of truth behind an
interface, with sentinel errors the HTTP layer will map to status codes:

```go
var ErrNotFound = errors.New("business not found")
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
```

`MemRepository` implements it with a mutex-guarded map — the stand-in for the
book's sharded database cluster. Because callers only see the interface, a
Postgres-backed repository later would touch no other package.

### Checkpoint

```sh
go build ./internal/proximity/business
```

---

## Step 9 — The service: CRUD + two-phase search

**Reference:** `internal/proximity/business/service.go`

### Book concept

The book's high-level architecture splits traffic at the load balancer: the
stateless, horizontally-scaled **Location-Based Service** handles the heavy
read path (nearby search), and the small **Business Service** handles CRUD. In
a single binary they collapse into one `Service` — but its two halves keep
those two jobs recognizable, and it owns the invariant the book distributes
across systems: **the derived index must follow every write to the source of
truth** (what the book achieves with nightly index rebuilds or write-through
updates, we do inline).

### What you build

`internal/proximity/business/service.go`:

```go
// Service coordinates the repository (source of truth) and the spatial index
// (derived) so that every write keeps both consistent, and search runs the
// broad phase (index) followed by the narrow phase (exact distance).
type Service struct {
	repo  Repository
	index spatial.Index
	seq   int64 // monotonic counter for generated IDs
}
```

**The write half** — every mutation touches repo *then* index:

- `Create` validates the location, **ignores any client-supplied ID** and
  assigns `seq+1` (the book uses distributed ID generation — Vol. 1 territory;
  a counter is the single-process version, and it makes seeding deterministic:
  Step 11's businesses get IDs `"1"`–`"100"`), persists, then `index.Insert`s.
- `Update` re-`Insert`s under the same ID — Step 5/6 built `Insert` to replace
  the old location, which is what makes this line sufficient to *move* a pin.
- `Delete` removes from the repo, then the index.

Any new mutating method must follow the same pattern, or search drifts from
reality.

**The read half** — the two phases from Step 4, finally joined:

```go
func (s *Service) Search(center geo.Point, radiusMeters float64, limit int) ([]SearchResult, error) {
	if !center.Valid() || radiusMeters <= 0 {
		return nil, ErrInvalidSearch
	}

	var results []SearchResult
	for _, id := range s.index.Nearby(center, radiusMeters) { // broad phase
		b, err := s.repo.Get(id)
		if err != nil {
			continue // concurrently deleted; skip
		}
		d := geo.DistanceMeters(center, b.Location) // narrow phase
		if d <= radiusMeters {
			results = append(results, SearchResult{Business: b, DistanceMeters: d})
		}
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].DistanceMeters < results[j].DistanceMeters
	})
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}
```

Broad phase → hydrate by ID → exact filter → rank nearest-first → cap. This
one function is the book's entire read path in miniature; because the exact
check lives *only* here, the two indexes cannot produce different results.

Tests (`internal/proximity/business/service_test.go`): ID assignment, update moves the
pin in the index, delete removes from both stores, search ordering/filtering
against known distances, limit, and validation errors.

### Checkpoint

```sh
go test ./internal/proximity/business -v
```

---

## Step 10 — The HTTP API

**Reference:** `internal/proximity/httpapi/` (`server.go`, `search.go`, `businesses.go`)

### Book concept

The chapter's API design section, almost verbatim. Search:

```
GET /v1/search/nearby?latitude=&longitude=&radius=
```

returning an object with a business array (the book adds a `total` field and
pagination; we implement `total` plus a `limit` parameter), and conventional
REST CRUD on `/v1/businesses`. Coordinates travel **flat** in the JSON
(`latitude`/`longitude` at the top level), matching the book's examples.

### What you build

Three files in `internal/proximity/httpapi`:

**`server.go`** — a `Server` wrapping the service and a `ServeMux`, using Go
1.22 method+path patterns (no third-party router):

```go
func (s *Server) routes() {
	s.mux.HandleFunc("GET /v1/search/nearby", s.handleSearch)
	s.mux.HandleFunc("POST /v1/businesses", s.handleCreate)
	s.mux.HandleFunc("GET /v1/businesses/{id}", s.handleGet)
	s.mux.HandleFunc("PUT /v1/businesses/{id}", s.handleUpdate)
	s.mux.HandleFunc("DELETE /v1/businesses/{id}", s.handleDelete)
	s.mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
}
```

**`businesses.go`** — DTOs and CRUD handlers. The DTOs re-introduce the JSON
tags the domain model refused to carry, translating flat `latitude`/`longitude`
to and from `geo.Point`. At the bottom, the single place domain errors become
status codes:

```go
// writeServiceError maps domain errors to HTTP status codes.
func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, business.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, business.ErrInvalidLocation), errors.Is(err, business.ErrInvalidSearch):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}
```

Every future sentinel error gets its mapping here and nowhere else.

**`search.go`** — parse `latitude`/`longitude`/`radius` (required) and `limit`
(optional, `0` = uncapped), call `svc.Search`, shape the response:

```json
{"total": 2, "businesses": [{"id": "1", "name": "Monas", "latitude": -6.1754,
 "longitude": 106.8272, "distance_meters": 0}, ...]}
```

Tests (`internal/proximity/httpapi/server_test.go`) drive the full stack in-process with
`httptest` — create-then-get round trip, 404/400 mappings, search ordering over
HTTP.

### Checkpoint

```sh
go test ./internal/proximity/httpapi -run 'TestCreateAndGet|TestSearchNearby|TestGetNotFound' -v
```

---

## Step 11 — `main`: wiring, flags, seed data, graceful shutdown

**Reference:** `cmd/proximity/main.go`, `cmd/proximity/seed.go`

### Book concept

This is where the book's diagram becomes a process. The `-index` flag is the
tutorial's punchline made operational: the deployment choice the book frames
as an architecture decision (geohash table vs quadtree servers) is here a
runtime switch, safe because of the Step 4 contract and proven by the Step 7
parity test.

### What you build

**`cmd/proximity/main.go`**: parse `-addr` (default `:8080`) and `-index`
(default `geohash`), construct the chosen index — an unknown name is fatal at
startup, not a silent fallback:

```go
func newIndex(name string) (spatial.Index, error) {
	switch name {
	case "geohash":
		return spatial.NewGeohashIndex(), nil
	case "quadtree":
		return spatial.NewQuadtreeIndex(), nil
	default:
		return nil, fmt.Errorf("unknown index %q (want: geohash or quadtree)", name)
	}
}
```

then wire `business.NewService(business.NewMemRepository(), index)`, seed,
and serve with graceful shutdown (`signal.NotifyContext` on SIGINT/SIGTERM,
`srv.Shutdown` with a 5 s timeout — see `cmd/proximity/main.go:41`).

**`cmd/proximity/seed.go`**: 100 real Jakarta landmarks inserted through
`svc.Create` — through the service, not the repo directly, so the index is
populated by the same code path as production writes. Creation order is
deterministic, so Monas is always business `"1"`.

### Checkpoint

The payoff run. Start both indexes side by side and diff their answers:

```sh
go run ./cmd/proximity &                                # geohash on :8080
go run ./cmd/proximity -addr=:9090 -index=quadtree &    # quadtree on :9090

diff <(curl -s 'localhost:8080/v1/search/nearby?latitude=-6.1754&longitude=106.8272&radius=2000') \
     <(curl -s 'localhost:9090/v1/search/nearby?latitude=-6.1754&longitude=106.8272&radius=2000') \
  && echo "identical results"

kill %1 %2
```

Identical JSON from two entirely different data structures — the chapter's
thesis, observable with `curl`.

---

## Step 12 — (Optional) the embedded web UI

**Reference:** `internal/proximity/httpapi/static.go`, `internal/proximity/httpapi/web/`

Not part of the book's design, but it makes the system tangible: a Leaflet map
where you drag a pin and watch the nearby set change. Two Go techniques worth
having:

- **`embed.FS`** (`static.go`): `//go:embed all:web` compiles the HTML/JS/CSS
  into the binary, so deployment stays a single file.
- **Route precedence**: the UI is served by `s.mux.Handle("GET /", staticHandler())`
  registered *alongside* the API routes. Go 1.22's mux prefers more specific
  patterns, so `GET /` catches only what no API pattern matched —
  `TestStaticDoesNotShadowAPI` in `internal/proximity/httpapi/static_test.go` pins that
  behavior down.

The UI itself (`web/app.js`) is vanilla JS calling the Step 10 endpoints;
Leaflet and map tiles come from CDN, so the map needs internet access even
though the server does not.

**Checkpoint:** `make run`, open <http://localhost:8080/>, drag the pin.

---

## Step 13 — From this toy to the book's production architecture

The algorithms you built are the ones the book ships. What changes at scale is
everything around them:

| This project | The book's design at scale |
|---|---|
| One process serving reads and writes | Load balancer splitting traffic: stateless Location-Based Service fleet (reads) + Business Service (writes) |
| `MemRepository` map | Business table on a primary DB with read replicas; sharded by business ID at 200M rows |
| `GeohashIndex` maps | Geohash index table — small enough to *replicate*, not shard — plus a Redis cache layer (`geohash → business IDs`, `business ID → details`) |
| `QuadtreeIndex` in-process | A fleet of quadtree servers, each holding the full ~1.7 GB tree in memory, rebuilt on a schedule |
| Writes update the index inline | Index refreshed by nightly rebuild or targeted invalidation — acceptable *because* Step 0 established stale reads are fine |
| `seq` counter for IDs | A distributed ID generator |
| `Search` sorts all matches | Pagination, and result filtering (rating, category) applied after hydration |

And what does **not** change: the two-phase search, the no-false-negatives
contract, the precision-from-radius rule, the 8-neighbor scan, the bounding-box
containment argument, truth-vs-derived-store discipline. Those are the
chapter's actual content — the rest is capacity planning.

**Where to go next:** re-read the chapter's deep-dive section with this code
open — every diagram now has a function you wrote. Then continue with the
[Chapter 2 (Nearby Friends) tutorial](chapter-2-nearbyfriends-tutorial.md) —
it reuses `internal/geo` directly and turns "within a radius" from a query
into a live stream. [ROADMAP.md](../ROADMAP.md) plans the chapters after that.

---

## Appendix — full verification

```sh
make fmt vet     # gofmt + go vet, clean
make test        # every test in the repo
make build       # every service into bin/ (bin/proximity among them)
```
