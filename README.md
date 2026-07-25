# System Design Interview Vol. 2 — in Go

Small, in-memory Go implementations of the system designs from
*System Design Interview — An Insider's Guide, Vol. 2* (Alex Xu), one chapter
at a time. Every service is a single binary, standard library only, built
around the **one teaching crux** of its chapter — see
[ROADMAP.md](ROADMAP.md) for the plan through Chapter 13.

| Chapter | Service | The crux | Tutorial |
|---|---|---|---|
| 1 — Proximity Service | `cmd/proximity` | pluggable geospatial index (geohash vs quadtree) | [step-by-step](docs/chapter-1-proximity-tutorial.md) |
| 2 — Nearby Friends | `cmd/nearbyfriends` | fanout-on-write pub/sub + TTL presence cache | [step-by-step](docs/chapter-2-nearbyfriends-tutorial.md) |

## Requirements

- Go 1.22+ (uses the `net/http.ServeMux` method+path routing added in 1.22).
- No external dependencies — everything is in-memory and standard library.

## Run

```sh
make run                                   # Chapter 1 (proximity) on :8080
make run SVC=nearbyfriends                 # Chapter 2 on :8080
make run SVC=proximity ARGS="-index=quadtree -addr=:9090"
```

Each binary embeds its own web UI at `http://localhost:8080/`. The UIs are
plain HTML/JS served via `embed.FS`; the only runtime browser dependency is
Leaflet + OpenStreetMap tiles from CDN, so the map needs internet access —
the Go servers themselves remain standard library only.

---

## Chapter 1 — Proximity Service

Answers "find businesses within a radius of a location" (Yelp-style search)
with business CRUD over HTTP/JSON. The geospatial index lives behind a small
interface with two interchangeable implementations — **geohash** and
**quadtree** — selectable at runtime with `-index`. Seeds 100 Jakarta
businesses (IDs `1`..`100`).

| Method   | Path                                                   | Description                    |
|----------|--------------------------------------------------------|--------------------------------|
| `GET`    | `/v1/search/nearby?latitude=&longitude=&radius=&limit=`| nearby search, nearest-first   |
| `GET`    | `/v1/businesses/{id}`                                   | get one business               |
| `POST`   | `/v1/businesses`                                        | create (server assigns the ID) |
| `PUT`    | `/v1/businesses/{id}`                                   | update                         |
| `DELETE` | `/v1/businesses/{id}`                                   | delete                         |
| `GET`    | `/health`                                               | health check                   |

`radius` is in meters. `limit` is optional (0 = no cap).

```sh
# Search near Monas within 2km
curl -s 'localhost:8080/v1/search/nearby?latitude=-6.1754&longitude=106.8272&radius=2000'

# Create a business
curl -s -XPOST localhost:8080/v1/businesses \
  -d '{"name":"New Cafe","latitude":-6.1760,"longitude":106.8260}'
```

**How search works:** the index runs a broad phase (candidate IDs whose cells
fall near the query point — the geohash index picks a precision from the
radius so the center cell plus its 8 neighbors always cover the query circle),
then the service refines with exact haversine distance and sorts
nearest-first. The index only needs to over-return (never omit) matches, so
swapping geohash for quadtree changes performance characteristics but not
results.

The web UI: click the map or drag the pin to move the search center, adjust
the radius slider, create/edit/delete businesses from marker popups.

## Chapter 2 — Nearby Friends

Live friend locations: users report their position, the service fans each
update out to that user's friends over an in-memory **pub/sub hub**
(publishing never blocks; slow subscribers are dropped, Redis-style), and
clients receive them over **SSE**. A **TTL presence cache** doubles as
online/offline status — stop reporting for the TTL and you vanish from
snapshots. Seeds 6 Jakarta users (`Andi`..`Fitri`, IDs `1`..`6`) with a
friendship graph that includes stranger pairs.

Flags: `-ttl=10m` (presence TTL), `-radius=8000` (default snapshot radius in
meters, ≈ the book's 5 miles), `-addr=:8080`.

| Method | Path | Description |
|--------|------|-------------|
| `PUT`  | `/v1/users/{id}/location` | report own location |
| `GET`  | `/v1/users/{id}/nearby-friends?radius=` | online friends in radius, nearest first |
| `GET`  | `/v1/users/{id}/stream` | SSE: live friend location updates |
| `GET`  | `/v1/users` | roster: users + friend IDs |
| `GET`  | `/health` | health check |

The stream is deliberately **not** radius-filtered — radius semantics belong
to the snapshot; clients compute display distance themselves.

```sh
# Terminal 1: hold Andi's stream open
curl -N localhost:8080/v1/users/1/stream

# Terminal 2: a stranger reports (T1 silent), then a friend (T1 prints)
curl -s -XPUT localhost:8080/v1/users/5/location -d '{"latitude":-6.14,"longitude":106.81}'
curl -s -XPUT localhost:8080/v1/users/2/location -d '{"latitude":-6.19,"longitude":106.825}'

# Snapshot: nearest first, with distance + last-updated
curl -s localhost:8080/v1/users/1/nearby-friends
```

The web UI: pick which seeded user you are, drag your pin to report movement,
watch friends move live. A "Simulate friends" toggle random-walks the other
users through the public API — non-friends never appear on your map, because
no channel carries their updates to you.

## Development

```sh
make test                                        # all tests
make test-race                                   # with the race detector
make test-one PKG=./internal/geo RUN=TestEncode  # a single test
make fmt vet                                     # format + static analysis
make build                                       # every service into bin/
```

## Deploy

`make deploy` cross-compiles both services and ships them to a VPS behind
Caddy with automatic HTTPS — see [docs/deploy.md](docs/deploy.md).

## Layout

```
cmd/proximity                 Chapter 1 entrypoint: flags, seed, HTTP server
cmd/nearbyfriends             Chapter 2 entrypoint: flags, seed, HTTP server
internal/geo                  shared: Point, haversine distance, geohash
internal/proximity/spatial    Index interface + GeohashIndex, QuadtreeIndex
internal/proximity/business   domain model, repository, service (CRUD + search)
internal/proximity/httpapi    HTTP handlers, JSON DTOs, embedded web UI
internal/nearbyfriends/pubsub    generic in-memory pub/sub hub
internal/nearbyfriends/presence  TTL location cache (online = fresh data)
internal/nearbyfriends/friends   users, friendship graph, fan-out service
internal/nearbyfriends/httpapi   HTTP + SSE handlers, embedded web UI
docs/                         tutorials per chapter + VPS deploy guide
deploy/                       deploy script, systemd units, Caddyfile
```
