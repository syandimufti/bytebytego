# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

An in-memory Go implementation of the **Proximity Service** ("find nearby
businesses within a radius") from *System Design Interview Vol. 2*, Ch. 1. The
teaching focus is the **pluggable geospatial index**: geohash and quadtree
implementations behind one interface, selectable at runtime. Standard library
only, no external dependencies. Requires **Go 1.22+** (routing relies on the
1.22 `http.ServeMux` method+path patterns).

## Commands

```sh
make build                                        # -> bin/proximity
make run                                           # serve on :8080 (geohash)
make run ARGS="-index=quadtree -addr=:9090"        # flags via ARGS
make test                                          # all tests
make test-one PKG=./internal/proximity/spatial RUN=TestIndexParity   # a single test
make fmt vet                                        # gofmt + go vet
```

Run flags: `-addr` (default `:8080`), `-index` (`geohash` | `quadtree`, default
`geohash`). An unknown `-index` value is fatal. The server seeds 100 Jakarta
businesses on startup (see cmd/proximity/seed.go).

## Architecture

Layered, each `internal/` package depends only on the ones below it:

- **`internal/geo`** — stateless primitives: `Point`, `DistanceMeters`
  (haversine, the single source of truth for exact distance), and geohash
  `Encode`/`Neighbors`.
- **`internal/proximity/spatial`** — the `Index` interface (`Insert`/`Delete`/`Nearby`)
  plus `GeohashIndex` and `QuadtreeIndex`.
- **`internal/proximity/business`** — `Business` model, `Repository` (source of truth;
  `MemRepository` is the in-memory impl), and `Service` (CRUD + search).
- **`internal/proximity/httpapi`** — `Server` (an `http.Handler`), handlers, and JSON
  DTOs. Flat `latitude`/`longitude` in the wire format; the domain uses
  `geo.Point`. Also embeds the web UI (`internal/proximity/httpapi/web`, vanilla JS +
  Leaflet-from-CDN) via `embed.FS`, served at `/` behind a catch-all `GET /`
  route that never shadows the API patterns.
- **`cmd/proximity`** — flags, dependency wiring, seed data, graceful shutdown.

### The one idea that spans files: two-phase search

`Service.Search` (internal/proximity/business/service.go) is the crux and it's why the
`Index` interface is shaped the way it is:

1. **Broad phase** — `Index.Nearby(center, radius)` returns candidate IDs. The
   contract is that it may *over-return but must never omit* a point actually
   within the radius. So an index is only required to be a correct superset.
2. **Narrow phase** — the service loads each candidate from the repository and
   filters by exact `geo.DistanceMeters`, then sorts nearest-first.

Because the narrow phase (the exact distance check) lives only in the service,
the two index implementations are fully interchangeable — swapping them changes
performance, never results. The parity test (`TestIndexParity` in
internal/proximity/spatial) locks this in: both indexes, after refining, must equal a
brute-force scan.

### How each index upholds the "no false negatives" contract

- **GeohashIndex** buckets every ID by geohash prefix at *all* precisions 1–9.
  A query picks the precision whose cell is ≥ the radius (`precisionForRadius`),
  so the center cell + its 8 `Neighbors` are guaranteed to cover the query
  circle. Nearby is then a handful of map lookups.
- **QuadtreeIndex** returns everything inside the query circle's *bounding box*
  (`boundingBox`). The box fully contains the circle, so nothing in-radius is
  missed. Leaves split at capacity `defaultQuadCapacity`; `maxQuadDepth` bounds
  recursion so identical coordinates can't split forever.

## Conventions / gotchas

- **`Service.Create` ignores any client-supplied ID** and assigns a monotonic
  counter. Seed order is deterministic, so the seeded businesses get IDs
  `"1"`..`"100"` — that's why `GET /v1/businesses/1` returns Monas.
- **Writes must keep repo and index in sync.** Any new mutating path on the
  service has to update both (see how `Create`/`Update`/`Delete` do it);
  `Update` re-`Insert`s into the index to move a point.
- Domain errors are mapped to HTTP status in `writeServiceError`
  (internal/proximity/httpapi/businesses.go): `ErrNotFound`→404,
  `ErrInvalidLocation`/`ErrInvalidSearch`→400. Add new sentinels there.
- Index correctness tests assert against a brute-force baseline rather than
  hardcoded candidate sets — keep that pattern when adding index behavior, since
  candidate supersets are implementation-specific but the refined result is not.
