# Proximity Service

A small, in-memory implementation of the **Proximity Service** from
*System Design Interview — An Insider's Guide, Vol. 2* (Alex Xu), Chapter 1.
It answers "find businesses within a radius of a location" (Yelp-style search)
and exposes business CRUD over an HTTP/JSON API.

The focus of the chapter — and of this project — is the **geospatial index**.
It lives behind a small interface with two interchangeable implementations
(geohash and quadtree) selectable at runtime, so you can compare approaches.

This is Chapter 1 of a planned series covering the whole book — see
[ROADMAP.md](ROADMAP.md) for the plan for Chapters 2–13.

Want to learn by rebuilding it yourself? Follow the step-by-step tutorial in
[docs/chapter-1-proximity-tutorial.md](docs/chapter-1-proximity-tutorial.md),
which maps every build step back to the book's Chapter 1 concepts.

## Requirements

- Go 1.22+ (uses the `net/http.ServeMux` method+path routing added in 1.22).
- No external dependencies — everything is in-memory and standard library.

## Run

```sh
make run                          # geohash index, listens on :8080
make run ARGS="-index=quadtree"   # quadtree index
make run ARGS="-addr=:9090"       # custom port
```

The server seeds 100 Jakarta businesses on startup (IDs `1`..`100`).

## Web UI

The binary embeds a small web UI, served at the root:

```
http://localhost:8080/
```

Click the map (or drag the pin) to move the search center, adjust the radius
slider, and see nearby businesses nearest-first. Businesses can also be
created ("Add business", then click the map), edited, and deleted from marker
popups. The UI is plain HTML/JS embedded via `embed.FS`; the only runtime
browser dependency is Leaflet + OpenStreetMap tiles loaded from CDN, so a map
needs internet access — the Go server itself remains standard library only.

## API

| Method   | Path                                                   | Description                    |
|----------|--------------------------------------------------------|--------------------------------|
| `GET`    | `/v1/search/nearby?latitude=&longitude=&radius=&limit=`| nearby search, nearest-first   |
| `GET`    | `/v1/businesses/{id}`                                   | get one business               |
| `POST`   | `/v1/businesses`                                        | create (server assigns the ID) |
| `PUT`    | `/v1/businesses/{id}`                                   | update                         |
| `DELETE` | `/v1/businesses/{id}`                                   | delete                         |
| `GET`    | `/health`                                               | health check                   |

`radius` is in meters. `limit` is optional (0 = no cap).

### Examples

```sh
# Search near Monas within 2km
curl -s 'localhost:8080/v1/search/nearby?latitude=-6.1754&longitude=106.8272&radius=2000'

# Fetch a seeded business
curl -s localhost:8080/v1/businesses/1

# Create a business
curl -s -XPOST localhost:8080/v1/businesses \
  -d '{"name":"New Cafe","latitude":-6.1760,"longitude":106.8260}'
```

## How search works

1. **Broad phase** — the spatial index returns candidate IDs whose cells fall
   near the query point. The geohash index picks a precision from the radius so
   the center cell plus its 8 neighbors always cover the query circle.
2. **Narrow phase** — the service computes exact haversine distance for each
   candidate, drops anything beyond the radius, and sorts nearest-first.

Because the index only needs to over-return (never omit) matches, swapping
geohash for quadtree changes performance characteristics but not results.

## Development

```sh
make test                                        # all tests
make test-one PKG=./internal/geo RUN=TestEncode  # a single test
make fmt vet                                      # format + static analysis
```

## Layout

```
cmd/proximity      entrypoint: flags, seed, HTTP server
internal/geo       Point, haversine distance, geohash encode/neighbors
internal/proximity/spatial   Index interface + GeohashIndex, QuadtreeIndex
internal/proximity/business  domain model, repository, service (CRUD + search)
internal/proximity/httpapi   HTTP handlers, JSON DTOs, routing
```
