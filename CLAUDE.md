# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

In-memory Go implementations of the system designs from *System Design
Interview Vol. 2*, one service per chapter, each built around **one teaching
crux**. Standard library only, no external dependencies. Requires **Go 1.22+**
(routing relies on the 1.22 `http.ServeMux` method+path patterns).

Implemented so far:

- **Chapter 1 — Proximity Service** (`cmd/proximity`): "find nearby businesses
  within a radius". Crux: a pluggable geospatial index (geohash and quadtree
  behind one interface, selectable at runtime).
- **Chapter 2 — Nearby Friends** (`cmd/nearbyfriends`): live friend locations
  over SSE. Crux: fanout-on-write pub/sub plus a TTL presence cache.

ROADMAP.md specs the remaining chapters; docs/ has a build-it-yourself
tutorial per chapter.

## Commands

```sh
make build                                        # every cmd/* -> bin/
make run                                           # proximity on :8080
make run SVC=nearbyfriends                         # choose the service
make run SVC=proximity ARGS="-index=quadtree -addr=:9090"   # flags via ARGS
make test                                          # all tests
make test-race                                     # with the race detector
make test-one PKG=./internal/proximity/spatial RUN=TestIndexParity   # a single test
make fmt vet                                        # gofmt + go vet
make build-linux                                   # static linux binaries (GOARCH=amd64|arm64)
make deploy                                        # ship to a VPS (docs/deploy.md; needs deploy/config.env)
```

Proximity flags: `-addr` (default `:8080`), `-index` (`geohash` | `quadtree`,
default `geohash`; unknown value is fatal). Seeds 100 Jakarta businesses.

Nearbyfriends flags: `-addr` (default `:8080`), `-ttl` (presence TTL, default
`10m`), `-radius` (default snapshot radius in meters, default `8000`);
non-positive `-ttl`/`-radius` are fatal. Seeds 6 Jakarta users (`Andi`..`Fitri`,
IDs `"1"`..`"6"`) with a fixed friendship graph that includes stranger pairs;
Fitri's only friend Eko is ~9.3 km away, beyond the default radius.

## Architecture

`internal/geo` is shared by all chapters (stateless primitives: `Point`,
`DistanceMeters` — haversine, the single source of truth for exact distance —
and geohash `Encode`/`Neighbors`). Each chapter owns a subtree under
`internal/<name>/`, layered so each package depends only on the ones below it.

### Chapter 1 (`internal/proximity/`)

- **`spatial`** — the `Index` interface (`Insert`/`Delete`/`Nearby`) plus
  `GeohashIndex` and `QuadtreeIndex`.
- **`business`** — `Business` model, `Repository` (source of truth;
  `MemRepository` in-memory impl), and `Service` (CRUD + search).
- **`httpapi`** — `Server` (an `http.Handler`), handlers, JSON DTOs, embedded
  web UI.

The crux is two-phase search (`Service.Search`): the index's **broad phase**
may over-return but must *never omit* an in-radius point (candidate superset);
the service's **narrow phase** filters by exact `geo.DistanceMeters` and sorts
nearest-first. That contract is why the two indexes are interchangeable —
swapping them changes performance, never results — and `TestIndexParity`
(internal/proximity/spatial) locks it in against a brute-force scan.
GeohashIndex buckets IDs at all precisions 1–9 and unions the center cell + 8
`Neighbors` at a radius-chosen precision; QuadtreeIndex queries the circle's
bounding box.

### Chapter 2 (`internal/nearbyfriends/`)

- **`pubsub`** — generic `Hub[T]`: `Subscribe(topic) (<-chan T, cancel)`,
  `Publish(topic, T)`. The in-process stand-in for Redis pub/sub.
- **`presence`** — TTL location cache (`Set`/`Get`/`Online`); a user is online
  iff their last report is no older than the TTL. Time is always a parameter.
- **`friends`** — `User`/friendship models, read-only `Repository` interface
  (`MemRepository` adds `Add`/`Befriend` on the concrete type only, for
  seeding/tests), and `Service`.
- **`httpapi`** — REST handlers + the SSE stream endpoint + embedded web UI
  (user picker, draggable pin, client-side friend simulator).

The crux is fanout-on-write (`Service.UpdateLocation`): validate → stamp the
injectable clock → write presence → publish one `LocationUpdate` to **each
friend's topic**, where **topic = recipient's user ID** (an inbox). A client
only ever subscribes to its own ID (via `Service.Subscribe`, so the topic
scheme never leaks into httpapi). A stranger's update can never reach you
because no channel you watch carries it — privacy by topology, pinned by
`TestUpdateLocationFanout`. `NearbyFriends` snapshots mirror Chapter 1's
narrow phase (presence × friendship graph × exact distance, nearest first,
ties by user ID) and are pinned against a brute-force oracle.

## Conventions / gotchas

Shared:

- Wire format is flat JSON DTOs in each chapter's `httpapi`; domain types
  never carry tags (`geo.Point` is the one deliberate exception). Empty slices
  serialize as `[]`, never `null` (`make([]T, 0, n)`).
- Domain errors are sentinels mapped to HTTP status in one
  `writeServiceError` per chapter: `ErrNotFound`→404, validation
  (`ErrInvalidLocation`, `ErrInvalidSearch`, `ErrInvalidRadius`)→400.
- Correctness tests assert against **brute-force baselines and invariants**,
  never hardcoded candidate sets (`TestIndexParity`,
  `TestNearbyFriendsMatchesBruteForce`). Time-dependent code takes an
  injectable clock (unexported `now func() time.Time` field, overridden by
  same-package tests); concurrency claims run under `make test-race`.
- Each `httpapi` package embeds its own `web/` (`//go:embed all:web`) and
  mounts it at `GET /` — ServeMux prefers the more specific API patterns, and
  each chapter has a `TestStaticDoesNotShadowAPI` regression test.

Chapter 1:

- **`Service.Create` ignores any client-supplied ID** and assigns a monotonic
  counter; seed order is deterministic, so `GET /v1/businesses/1` is Monas.
- **Writes must keep repo and index in sync** (see `Create`/`Update`/`Delete`;
  `Update` re-`Insert`s to move a point).

Chapter 2:

- **Hub drop policy:** publishing never blocks; a subscriber whose 16-slot
  buffer is full is removed and its channel **closed** (Redis-style slow-client
  disconnect). Map-removal and `close` are one critical section and only the
  remover closes — preserve that when touching the hub. A closed channel is
  the "you were dropped" signal; the SSE handler returns, EventSource
  reconnects, and the UI re-fetches the snapshot in `onopen`.
- **The stream is deliberately not radius-filtered** — radius belongs to the
  snapshot endpoint; the UI computes display distance client-side. Don't "fix"
  this. The default radius (`-radius`) lives in `httpapi`, not the Service.
- **Presence uses lazy expiry** (expired entries stay in the map): safe only
  because the user set is fixed — revisit if a user-creation API ever lands.
- **`BaseContext` in cmd/nearbyfriends/main.go is load-bearing**: it ties
  request contexts to the signal context so live SSE streams end on SIGINT and
  `srv.Shutdown` finishes promptly. Don't remove it, and never add
  `WriteTimeout` to that server (it would kill streams).
- SSE tests that assert delivery need a real listener (`httptest.NewServer`) —
  a `ResponseRecorder` can't observe a response that never ends. Read the
  `: connected` comment before publishing, then rely on in-order delivery; no
  sleeps.
