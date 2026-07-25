# Building Nearby Friends, step by step

A build-from-scratch tutorial for Chapter 2 of *System Design Interview — An
Insider's Guide, Vol. 2* (Alex Xu): **Nearby Friends** — "see which of your
friends are close by, live", the feature where a map fills with moving dots
and every dot is someone you know.

Chapter 1's businesses sat still; an index built once answered queries forever.
Chapter 2's data — friends' locations — is a *stream*. The book's design is a
fleet of stateful WebSocket servers, a Redis pub/sub cluster fanning updates
between them, and a Redis location cache whose TTL doubles as online/offline
status. This tutorial builds a faithful **single-binary, in-memory** version of
that design in Go, standard library only. Every step tells you:

1. **Book concept** — which part of the chapter you are implementing, and what
   the real distributed design does vs. what this version deliberately
   simplifies.
2. **What you build** — the types and functions, with the key code.
3. **Checkpoint** — a command to run before moving on.

**How to use this guide.** The recommended way is to create a fresh directory
and type the code yourself, step by step — this repository is the answer key,
and every step names the reference file (e.g.
`internal/nearbyfriends/pubsub/hub.go`) you can compare against or copy from
when stuck. If you'd rather read along, follow the file references in order;
they are listed in dependency order.

**Prerequisites:** Go 1.22+ (the HTTP layer uses `ServeMux` method+path routing
added in 1.22), and Chapter 1's shared `internal/geo` package — this chapter
reuses `geo.Point`, `geo.Point.Valid`, and `geo.DistanceMeters` unchanged. If
you built Chapter 1, you already have them; if not, Step 1 of [the Chapter 1
tutorial](chapter-1-proximity-tutorial.md) is the only prerequisite step.

How the tutorial maps to the book's four-step interview framework:

| Book step | Tutorial steps |
|---|---|
| Step 1 — Understand the problem, establish scope | Step 0 |
| Step 2 — High-level design (WebSocket, pub/sub, caches) | Steps 1–5 |
| Step 3 — Design deep dive (transport, delivery, lifecycle) | Steps 6–9 |
| Step 4 — Wrap up | Step 10 |

---

## Step 0 — Understand the problem, set up the project

### Book concept

The chapter scopes the feature:

**Functional requirements**
- Users who opt in see a list of nearby friends on a map, each with a distance
  and a "last updated" timestamp.
- "Nearby" means within a configurable radius — the book uses **5 miles
  (~8 km)**.
- The list updates every few seconds as friends move; a friend who stops
  reporting disappears (goes offline) rather than lingering forever.

**Non-functional requirements**
- Low latency: a friend's movement should reach your screen in seconds.
- Reliability with tolerable loss: dropping an occasional location update is
  fine — the next one arrives in ~30 seconds anyway.
- Eventual consistency: replicas of the location data may briefly disagree.

**Back-of-envelope** (book numbers): 100M daily users of the feature, ~10%
concurrent at any moment → **10M concurrent users**, each reporting location
every 30 seconds → **~334,000 location updates/second** hitting the write
path. With ~400 friends each (say 10% of them online), every update fans out
to ~40 receivers → **~14M messages/second pushed to clients**. Two things
follow and drive the whole chapter:

1. The write path must be cheap and the fan-out must be asynchronous —
   hence **pub/sub**, not database queries per update.
2. Locations are ephemeral. Only the latest position matters, and stale data
   is worse than no data — hence a **cache with a TTL**, not a table, as the
   primary location store. (The book keeps an optional location-history
   database too; this build skips it.)

The contrast with Chapter 1 is the teaching point: same `geo.DistanceMeters`,
same "within radius" question, but static data wants an *index* you query,
while live data wants a *stream* you subscribe to.

### What you build

New packages under `internal/nearbyfriends/`, layered like Chapter 1 (each
package depends only on ones below it), plus a new entrypoint:

```
cmd/nearbyfriends                 entrypoint: flags, wiring, seed     (Step 8)
internal/nearbyfriends/httpapi    HTTP + SSE handlers, JSON DTOs      (Steps 6–7)
internal/nearbyfriends/friends    users, friendships, the Service     (Steps 3–5)
internal/nearbyfriends/presence   TTL location cache                  (Step 2)
internal/nearbyfriends/pubsub     generic in-memory pub/sub hub       (Step 1)
internal/geo                      shared with Chapter 1 — reused as-is
```

> **Repo note:** when this chapter landed, Chapter 1's packages moved from
> `internal/{spatial,business,httpapi}` to `internal/proximity/…` so each
> chapter owns a subtree and only `internal/geo` is shared. If you're building
> in this repo's layout, that move is already done.

Set up the directories:

```sh
mkdir -p cmd/nearbyfriends internal/nearbyfriends/{pubsub,presence,friends,httpapi}
```

### Checkpoint

```sh
go build ./...   # compiles (nothing new yet, but the layout resolves)
```

---

## Step 1 — The pub/sub hub: Redis pub/sub as one Go type

**Reference:** `internal/nearbyfriends/pubsub/hub.go`

### Book concept

The heart of the chapter. In the book, every user gets a **pub/sub channel**
on a Redis cluster. Location updates are published into channels; WebSocket
connection handlers subscribe to the channels they care about; Redis delivers
each published message to every current subscriber, fire-and-forget. Pub/sub
is a good fit precisely because of the requirements above: delivery is
best-effort (lost update? the next one is 30s away), there is no persistence,
and fan-out happens at publish time.

Two behaviors of real Redis pub/sub matter enough to reproduce:

1. **Publishing never blocks on a slow consumer.** A publisher must not care
   who is listening or how fast they read.
2. **A subscriber that can't keep up is disconnected.** Redis enforces
   `client-output-buffer-limit` on pub/sub clients: fall too far behind and
   the server drops your connection rather than buffering forever. The client
   is expected to reconnect and re-sync.

### What you build

A generic hub — topics are strings, payloads are any `T` — where a
subscription is a buffered channel plus a cancel func:

```go
const subscriberBuffer = 16

type Hub[T any] struct {
	mu     sync.Mutex
	nextID int
	topics map[string]map[int]chan T
}

func (h *Hub[T]) Subscribe(topic string) (<-chan T, func()) { ... }

func (h *Hub[T]) Publish(topic string, msg T) {
	h.mu.Lock()
	defer h.mu.Unlock()

	for id, ch := range h.topics[topic] {
		select {
		case ch <- msg:
		default: // full buffer: drop the subscriber
			h.removeLocked(topic, id)
		}
	}
}
```

The `select`/`default` is the whole trick: a buffered send that cannot
complete means the subscriber is `subscriberBuffer` messages behind, and the
hub **closes and removes its channel** — the in-process version of Redis
disconnecting a slow client. The closed channel is the signal a subscriber
receives; recovery is its problem (Step 7 shows how SSE clients heal).

Two invariants keep the concurrency honest, both worth writing down as
comments in your code:

- **Removal and `close(ch)` happen in one critical section, and only the
  goroutine that removes the map entry closes the channel.** A racing
  `cancel()` and `Publish`-drop can therefore never double-close or send on a
  closed channel.
- `cancel` is idempotent: it removes-if-present, so calling it after a drop
  (or twice) is a no-op.

Tests to write (`hub_test.go`): delivery to a subscriber; nothing delivered
across topics; multiple subscribers each receive; cancel closes the channel
and is idempotent; **a slow subscriber is dropped while a fast co-subscriber
keeps receiving**; and a goroutine hammer over Subscribe/Publish/cancel whose
only assertion is "no panic, no deadlock" — that one exists for `-race`. Note
the determinism lever used everywhere in this chapter's tests: `Publish`
completes its buffered sends *before returning*, so "the stranger received
nothing" is a plain non-blocking receive after the fact — no sleeps anywhere.

### Checkpoint

```sh
go test ./internal/nearbyfriends/pubsub -v
go test -race ./internal/nearbyfriends/pubsub
```

---

## Step 2 — Presence: "online" is a property of data age

**Reference:** `internal/nearbyfriends/presence/cache.go`

### Book concept

The book stores each user's latest location in a **Redis cache with a TTL**
(and only the latest — each write overwrites the previous). The elegant move
is what it *doesn't* build: there is no online/offline flag to maintain, no
presence service to call. A user is online **iff their cache entry hasn't
expired**. Stop reporting for the TTL (the book discusses ~10 minutes) and
you simply stop existing in the read path. Expiry *is* the offline mechanism.

### What you build

A map with a TTL check on read — and one design rule copied from the roadmap:
**time is a parameter**. No `time.Now()` inside the package; callers pass
`now`. Tests then need no clock injection at all — they pass literal instants:

```go
type Cache struct {
	ttl time.Duration

	mu      sync.RWMutex
	entries map[string]entry // entry{point geo.Point; at time.Time}
}

func (c *Cache) Set(id string, p geo.Point, now time.Time)

// Get returns id's last location and report time. ok is false if id has
// never reported or the report is older than the TTL (now.Sub(at) > ttl).
func (c *Cache) Get(id string, now time.Time) (geo.Point, time.Time, bool)

func (c *Cache) Online(id string, now time.Time) bool
```

Expired entries are **left in place, not deleted** (lazy expiry). That would
be a leak in a real system — Redis actively evicts — but here the user set is
fixed and tiny (there is no user-creation API), so the map is bounded and a
janitor goroutine would be dead code. Say so in a doc comment; knowing *why* a
simplification is safe is the difference between a toy and a model.

Pin the boundary in a test: an entry aged exactly `ttl` is still live; aged
`ttl + 1ns` it is gone. Also test that a re-`Set` refreshes both the point and
the clock.

### Checkpoint

```sh
go test ./internal/nearbyfriends/presence -v
```

---

## Step 3 — Users and the friendship graph

**Reference:** `internal/nearbyfriends/friends/model.go`, `repository.go`

### Book concept

Where do friendships come from? The book's answer: **somewhere else.** Nearby
Friends is a feature bolted onto an existing social product; user profiles and
the friend graph are served by existing services, and this system only *reads*
them. That boundary is worth reproducing exactly, because it shapes the API:
there is no "create user" or "add friend" endpoint in this chapter.

### What you build

The domain types —

```go
type User struct {
	ID   string
	Name string
}

// LocationUpdate is published to each friend's topic when a user reports a
// location; it is what the SSE stream carries.
type LocationUpdate struct {
	UserID   string
	Name     string
	Location geo.Point
	At       time.Time
}

// NearbyFriend is one row of the snapshot: an online friend within radius.
type NearbyFriend struct {
	User           User
	Location       geo.Point
	DistanceMeters float64
	UpdatedAt      time.Time
}
```

— and a repository whose **interface is read-only**:

```go
type Repository interface {
	Get(id string) (User, error)
	All() []User
	Friends(id string) ([]string, error) // sorted copy; ErrNotFound if unknown
}
```

`MemRepository` implements it with `map[string]User` plus a symmetric
adjacency `map[string]map[string]struct{}` under a `sync.RWMutex`, exactly
like Chapter 1's repository. The mutating methods — `Add(User)` and
`Befriend(a, b)` (symmetric, idempotent, self-befriending rejected) — exist
**only on the concrete type**, for `main`'s seed and for tests. The Service
never sees them, which is the "friendships come from existing services"
boundary expressed in the type system.

Sentinels follow the Chapter 1 pattern: `ErrNotFound` ("user not found") and
`ErrExists` live next to the repository; the HTTP layer will map them in one
place later. Note `Friends` returns a **sorted copy** — never the internal
map — so callers can't corrupt the graph and output order is deterministic.

### Checkpoint

```sh
go test ./internal/nearbyfriends/friends -run 'TestAdd|TestBefriend|TestFriends' -v
```

---

## Step 4 — The crux: fanout-on-write

**Reference:** `UpdateLocation` in `internal/nearbyfriends/friends/service.go`

### Book concept

What happens when a location update arrives? In the book: the WebSocket server
writes it to the location cache (and history DB), then **publishes it once to
the sender's own channel**; every online friend's connection handler holds a
subscription to that channel, so Redis delivers a copy to each. Note where the
friend graph gets consulted: at *connection setup*, when a user's handler
subscribes to each of their friends' channels.

This build flips the topology while keeping the semantics: the topic is the
**recipient's** user ID — an inbox — and the *publisher* loops over their
friend list, publishing one copy per friend. A subscriber only ever watches
its own inbox. Why flip it? In Go, one subscriber watching N dynamic channels
means N goroutines or reflect-based select; one inbox channel keeps the SSE
handler in Step 7 to a single `select`. The cost profile is the same one the
book discusses — a user with 400 friends costs 400 deliveries per report —
it's just paid explicitly in a loop you can point at. Either way, this is
**fanout-on-write**: work happens when data is produced so that reads (and
read latency) stay trivial. The alternative — fanout-on-read, where each
refresh queries every friend's position — would re-do that work on every
poll, for every viewer.

### What you build

The Service and its write path. Dependencies: the repository, the presence
cache, the hub — and the repo-wide idiom for time-dependent code, an
injectable clock:

```go
type Service struct {
	repo     Repository
	presence *presence.Cache
	hub      *pubsub.Hub[LocationUpdate]
	now      func() time.Time // injectable clock for tests
}

func (s *Service) UpdateLocation(userID string, p geo.Point) error {
	if !p.Valid() {
		return ErrInvalidLocation
	}
	u, err := s.repo.Get(userID)
	if err != nil {
		return err
	}
	friendIDs, err := s.repo.Friends(userID)
	if err != nil {
		return err
	}

	now := s.now()
	s.presence.Set(userID, p, now)

	update := LocationUpdate{UserID: u.ID, Name: u.Name, Location: p, At: now}
	for _, fid := range friendIDs {
		s.hub.Publish(fid, update)
	}
	return nil
}
```

Three properties to notice, because the tests pin all three:

- **A friend's subscriber channel receives the update.**
- **A stranger's does not** — there is no channel a stranger could watch that
  ever carries your update. Privacy here isn't a filter; it's topology.
- **No self-echo**: the publisher's own inbox stays quiet (you are not in
  your own friend list).

Also add `Subscribe(userID)` — validate the user exists, then delegate to
`hub.Subscribe(userID)` — so the topic scheme never leaks out of this
package, and unknown users get a clean 404 later.

The fan-out test (`TestUpdateLocationFanout` in `service_test.go`) subscribes
as a friend, a stranger, and the publisher, calls `UpdateLocation` once, and
does non-blocking receives on all three channels. Publish's synchronous
buffered delivery (Step 1) is what makes the two negative assertions valid
without sleeping.

### Checkpoint

```sh
make test-one PKG=./internal/nearbyfriends/friends RUN=TestUpdateLocationFanout
```

---

## Step 5 — The snapshot: NearbyFriends, nearest first

**Reference:** `NearbyFriends` in `internal/nearbyfriends/friends/service.go`

### Book concept

The stream (Steps 4, 7) answers "what changed"; the client still needs "what
is true right now" — when the app opens, when it reconnects, when the radius
changes. The book serves this from the location cache: read each friend's
entry, drop the expired, compute distances, sort. Chapter 1 veterans will
recognize the shape: this is the **narrow phase** of two-phase search, with
the friendship graph playing the role of the broad phase. No spatial index is
needed — nobody has enough friends to index.

### What you build

```go
func (s *Service) NearbyFriends(userID string, radiusMeters float64) ([]NearbyFriend, error) {
	if radiusMeters <= 0 {
		return nil, ErrInvalidRadius
	}
	friendIDs, err := s.repo.Friends(userID)
	if err != nil {
		return nil, err
	}

	now := s.now()
	center, _, ok := s.presence.Get(userID, now)
	if !ok {
		return nil, nil // offline yourself: no reference point, empty result
	}

	var results []NearbyFriend
	for _, fid := range friendIDs {
		p, at, ok := s.presence.Get(fid, now)
		if !ok {
			continue // offline: never reported or TTL expired
		}
		d := geo.DistanceMeters(center, p)
		if d > radiusMeters {
			continue
		}
		...
	}
	// sort by (distance, then user ID) — deterministic ties
}
```

Decisions worth making deliberately:

- **The center is your own cached location**, so an offline requester gets an
  empty list, not an error — there's nothing wrong with asking, there's just
  no "here" to measure from.
- **Ties sort by user ID.** Distance ties are unlikely with real floats but
  the determinism costs one line and makes test failures readable.
- `geo.DistanceMeters` remains the single source of truth for distance,
  exactly as in Chapter 1.

Now the two tests the roadmap demands, both in the Chapter 1 tradition of
*brute-force oracles, never hand-computed expectations*:

1. **Parity** (`TestNearbyFriendsMatchesBruteForce`): build ~8 users with a
   dense-ish graph and mixed presence — fresh, expired (advance the fake
   clock, then re-report only some), and never-reported. For several radii,
   assert `NearbyFriends` equals an in-test scan of friendship graph ×
   presence cache × exact distance. The oracle is ten lines and trivially
   correct; the production path must match it exactly.
2. **TTL drop** (`TestTTLDropsUser`): B reports at t₀, A at t₀+9m; at
   t₀+10m30s (A fresh, B expired) A's snapshot is empty; B re-reports and
   reappears. This is the "expiry is the offline mechanism" behavior from
   Step 2, observed end-to-end through the Service.

The fake clock is just `svc.now = func() time.Time { return clock }` from a
same-package test — the reason `now` is an unexported field and not a
constructor parameter.

### Checkpoint

```sh
go test ./internal/nearbyfriends/friends -v
```

---

## Step 6 — The HTTP API: roster, report, snapshot

**Reference:** `internal/nearbyfriends/httpapi/server.go`, `users.go`, `nearby.go`

### Book concept

The book's API surface for this feature is small: periodic location updates
flow *up* the WebSocket, friend updates flow *down* it, and everything else —
who am I, who are my friends, what's true right now — is ordinary
request/response against the API servers. This build keeps that split, with
plain HTTP for the request/response half:

| Method | Path | Description |
|--------|------|-------------|
| `PUT`  | `/v1/users/{id}/location` | report own location |
| `GET`  | `/v1/users/{id}/nearby-friends?radius=` | snapshot, nearest first |
| `GET`  | `/v1/users/{id}/stream` | live friend updates (Step 7) |
| `GET`  | `/v1/users` | roster: users + friend IDs |
| `GET`  | `/health` | health check |

`GET /v1/users` has no counterpart in the book chapter — it stands in for the
"existing services" that own users and friendships (Step 3), and the web UI
needs it to offer a user picker. A real deployment would call the social
graph's API instead.

### What you build

A `Server` that is a copy of Chapter 1's skeleton — constructor takes the
service, `routes()` registers Go 1.22 method+path patterns, `writeJSON` /
`writeError` / `decodeJSON` (with `DisallowUnknownFields`) carried over
verbatim — plus one new wrinkle: the **default radius**. The `-radius` flag
(8000 m ≈ the book's 5 miles) applies when `?radius=` is omitted. That
default is a *request-parsing* concern, so it lives in `httpapi.NewServer(svc,
defaultRadius)`, not in the Service, which treats radius as required input and
returns `ErrInvalidRadius` for anything non-positive.

Wire formats, flat JSON like Chapter 1 (`latitude`/`longitude` top-level):

```jsonc
// PUT /v1/users/1/location  →  204 No Content
{"latitude": -6.1754, "longitude": 106.8272}

// GET /v1/users/1/nearby-friends
{
  "self": {"latitude": -6.1754, "longitude": 106.8272, "updated_at": "..."},
  "radius_meters": 8000,
  "total": 1,
  "friends": [
    {"id": "2", "name": "Budi", "latitude": -6.1702, "longitude": 106.8311,
     "distance_meters": 724.1, "updated_at": "..."}
  ]
}
```

`self` is `null` when the requester is offline (a pointer field in Go — a
nullable object beats fake `0,0` coordinates), and `friends` serializes as
`[]`, never `null` (`make([]T, 0, n)`, the Chapter 1 idiom). The error mapping
is one `writeServiceError` switch: `ErrNotFound`→404,
`ErrInvalidLocation`/`ErrInvalidRadius`→400, default 500.

Tests are Chapter 1-style `httptest.ResponseRecorder` tests: the PUT→snapshot
flow (friend present with sane distance, **stranger absent no matter how
physically close**, offline friend absent), the radius filter and default-
radius echo, `"self":null` + `"friends":[]` raw-body checks, and a validation
table (unknown user 404s, bad coordinates / malformed JSON / unknown fields /
bad radius 400).

### Checkpoint

```sh
go test ./internal/nearbyfriends/httpapi -run 'TestUsers|TestUpdateLocation|TestSnapshot|TestValidation' -v
```

---

## Step 7 — The live stream: SSE, flushing, and dropped subscribers

**Reference:** `internal/nearbyfriends/httpapi/stream.go`, `stream_test.go`

### Book concept

The book pushes updates over **WebSocket** — bidirectional, stateful
connections terminated by a dedicated server fleet, with real operational
teeth (draining connections on deploy, sticky routing). The standard library
has no WebSocket server, and this repo's ground rule is that one-directional
**Server-Sent Events** (`text/event-stream`) covers every chapter that needs
push: updates go *up* via the PUT from Step 6, and *down* via SSE. What SSE
gives up (one connection instead of half of one) it repays in the browser:
`EventSource` reconnects automatically, which Step 1's drop policy is about
to rely on.

One deliberate divergence: in the book, the WebSocket handler receiving a
friend's update **computes the distance and only forwards it if within the
search radius**. This build's stream is *unfiltered* — radius belongs to the
snapshot endpoint, and the client computes display distance itself. In a
single process, server-side filtering would buy nothing and would entangle
the fan-out path with the recipient's presence; at the book's scale it's a
bandwidth optimization worth its complexity. Knowing which is which is the
point of building both chapters.

### What you build

The SSE wire format is almost embarrassingly simple — named events, one JSON
line each, blank-line delimited, comments start with `:`

```
: connected

event: location
data: {"user_id":"2","name":"Budi","latitude":-6.1702,"longitude":106.8311,"updated_at":"..."}

: keepalive
```

and the handler is a subscription plus a three-way `select`:

```go
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	updates, cancel, err := s.svc.Subscribe(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err) // still plain JSON: no stream bytes sent yet
		return
	}
	defer cancel()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")

	rc := http.NewResponseController(w)
	// write ": connected", flush, start a keepalive ticker …

	for {
		select {
		case <-r.Context().Done():
			return
		case u, ok := <-updates:
			if !ok {
				return // dropped by the hub for falling behind
			}
			// write "event: location\ndata: {json}\n\n", flush
		case <-keepalive.C:
			// write ": keepalive\n\n", flush
		}
	}
}
```

The details that matter:

- **Flush after every frame** — including the `: connected` comment — via
  `http.NewResponseController(w).Flush()`. Unflushed SSE sits in a buffer and
  the client sees a hung connection. Any write or flush error means the
  client is gone: just return.
- **The `!ok` arm is the drop policy landing.** When the hub closed this
  subscriber's channel (Step 1), the handler ends the response mid-stream.
  The browser's `EventSource` reconnects ~3s later and the UI re-fetches the
  snapshot on `onopen` — a full state re-sync. Drop, reconnect, re-sync: the
  same recovery loop a Redis pub/sub consumer performs at scale.
- **The keepalive comment** (every 25s) keeps idle streams alive through
  proxies and turns a vanished client into a prompt write error instead of a
  goroutine leaked until the next friend moves.
- The 404 for an unknown user happens **before** any stream bytes, so errors
  are still ordinary JSON.

Testing SSE has one trap: a `ResponseRecorder` can't observe a response that
never ends. Delivery tests run against a **real listener** —
`httptest.NewServer` and a plain `http.Client` with a 5s timeout as the test
deadline — reading frames with a small `bufio` helper. The key sequencing
trick: **read the `: connected` comment first** (written after `Subscribe`,
so it proves the subscription is registered), *then* PUT as a stranger, then
PUT as a friend. The first event read must be the friend's: since publishes
deliver in call order, that single assertion also proves the stranger's
update was never sent. The recorder is still fine for the 404 test and for
`TestStreamEndsOnContextCancel` — run the handler in a goroutine, cancel the
request context, assert it returns within a second. That last test is the
unit-level proof of Step 8's shutdown story.

### Checkpoint

```sh
go test ./internal/nearbyfriends/httpapi -run TestStream -v
```

---

## Step 8 — main: flags, seed, and shutting down with live streams

**Reference:** `cmd/nearbyfriends/main.go`, `seed.go`

### Book concept

The book spends real ink on the *statefulness* of this system — WebSocket
servers hold long-lived connections, so deploys must drain, autoscaling must
respect connection counts, and clients must expect reconnects. A single Go
binary meets a miniature of the same problem the moment you hit Ctrl-C with a
stream open: `http.Server.Shutdown` waits for active handlers, and an SSE
handler never finishes on its own. Naive graceful shutdown hangs for its full
timeout, then aborts.

### What you build

`main.go` mirrors `cmd/proximity/main.go` — flags, wiring, seed, serve
goroutine, `signal.NotifyContext`, `Shutdown` with a 5s budget — with flags
`-addr :8080`, `-ttl 10m` (the presence TTL), `-radius 8000` (the snapshot
default), non-positive values fatal at startup. The wiring reads like the
architecture diagram:

```go
repo := friends.NewMemRepository()
cache := presence.NewCache(*ttl)
hub := pubsub.NewHub[friends.LocationUpdate]()
svc := friends.NewService(repo, cache, hub)
seed(repo, svc)
```

The shutdown fix is one field:

```go
srv := &http.Server{
	Addr:              *addr,
	Handler:           httpapi.NewServer(svc, *radius),
	ReadHeaderTimeout: 5 * time.Second,
	// Request contexts derive from BaseContext, so canceling the signal
	// context ends every live SSE loop and lets Shutdown finish promptly.
	// Do not add WriteTimeout: it would kill long-lived streams.
	BaseContext: func(net.Listener) context.Context { return ctx },
}
```

Every request context derives from `BaseContext`. Wiring the signal context in
means SIGINT cancels every in-flight request context → every stream handler's
`<-r.Context().Done()` fires → handlers return → `Shutdown` completes in
milliseconds instead of timing out. And per the comment: this server must
never set `WriteTimeout` — Chapter 1 only sets `ReadHeaderTimeout`, and now
you know the reason that's load-bearing.

`seed.go` loads six users around central Jakarta (the same map Chapter 1's
businesses live on), IDs `"1"`–`"6"` — users and friendships straight into the
`MemRepository` (they belong to "existing services", Step 3), initial
locations through `svc.UpdateLocation`, the production write path:

| ID | Name | Landmark |
|---|---|---|
| 1 | Andi | Monas |
| 2 | Budi | Istiqlal Mosque |
| 3 | Citra | Bundaran HI |
| 4 | Dewi | Sarinah |
| 5 | Eko | Kota Tua |
| 6 | Fitri | Gelora Bung Karno |

Friendships: `1–2, 1–3, 2–3` (a downtown triangle), then a chain `3–4, 4–5,
5–6`. The graph is engineered for demos: Andi–Eko and Andi–Fitri are
*strangers* (updates provably don't cross), and Fitri's only friend Eko is
**~9.3 km away — beyond the 8 km default** — so her snapshot is empty while
her stream still carries his every move. That pair makes the snapshot-radius
vs. unfiltered-stream distinction (Step 7) visible in one `curl`.

### Checkpoint

Two terminals:

```sh
make run SVC=nearbyfriends

# T1 — hold Andi's stream open:
curl -N localhost:8080/v1/users/1/stream

# T2 — a stranger reports (T1 stays silent), then a friend (T1 prints):
curl -s -XPUT localhost:8080/v1/users/5/location -d '{"latitude":-6.14,"longitude":106.81}'
curl -s -XPUT localhost:8080/v1/users/2/location -d '{"latitude":-6.19,"longitude":106.825}'

# T2 — snapshot, nearest first; then a radius that filters everyone out:
curl -s localhost:8080/v1/users/1/nearby-friends
curl -s 'localhost:8080/v1/users/1/nearby-friends?radius=800'
```

Finally, Ctrl-C the server *while T1's stream is open*: it must exit almost
instantly, with no "graceful shutdown failed" log line.

---

## Step 9 — (Optional) the live map UI

**Reference:** `internal/nearbyfriends/httpapi/web/` (`index.html`, `app.js`, `style.css`), `static.go`

Chapter 1's embedded-UI pattern returns unchanged (`//go:embed all:web`,
`fs.Sub`, `http.FileServerFS`, mounted at `GET /` where ServeMux's
precedence rules keep it from shadowing the API — same regression test too).
The interesting part is that this UI is an **SSE client and a simulator**:

- **You are somebody.** A picker chooses which seeded user you are; your pin
  is draggable, and every drag or map click PUTs your new location — going
  through the exact API a phone would use.
- **Friends move live.** An `EventSource` on your stream moves friend markers
  as `location` events arrive. Distance and the radius cut-off are computed
  *client-side* (a 10-line haversine mirroring `geo.DistanceMeters`) — the
  UI is where the unfiltered stream (Step 7) gets its radius semantics, with
  out-of-range friends dimmed rather than hidden.
- **`onopen` re-syncs.** Every (re)connect re-fetches the snapshot. This is
  the client half of the drop-subscriber contract from Steps 1 and 7: drop →
  auto-reconnect → snapshot → consistent again.
- **The simulator is just another API client.** The "Simulate friends" toggle
  random-walks every *other* user via public `PUT`s, one step every 2s.
  Nothing server-side knows the simulator exists — and non-friends' simulated
  updates never reach your map, because there is no channel that could carry
  them (Step 4's topology, demonstrated).

Try it as Fitri with the simulator on: her friends list shows Eko beyond the
8 km circle (dimmed, distance live-updating) while her snapshot stays empty —
both behaviors correct, from the same data.

### Checkpoint

```sh
make run SVC=nearbyfriends    # then open http://localhost:8080/
```

Pick Andi; toggle **Simulate friends**; watch Budi and Citra drift while Eko
and Fitri never appear. Open a second tab as Budi and drag Andi around in the
first — the marker glides in the second.

---

## Step 10 — From this toy to the book's production architecture

Each component you built is the single-process seed of one box in the book's
final diagram:

| This build | The book's production design |
|---|---|
| `pubsub.Hub[T]`, one mutex | Redis pub/sub **cluster**: channels sharded across servers by hashing the channel name; service discovery (ZooKeeper/etcd) tells WebSocket servers which shard holds a channel |
| Topic = recipient's inbox, publisher loops over friends | Channel = publisher's own; each friend's WebSocket handler subscribes at connect time — same per-update fan-out cost, bookkeeping moved from write path to connection setup |
| Slow subscriber → channel closed | Redis `client-output-buffer-limit` disconnects lagging pub/sub clients; consumers reconnect and re-sync |
| `presence.Cache`, TTL on read, lazy expiry | Redis location cache, sharded by user ID, TTL-evicted; a replica per shard for availability |
| — (skipped) | Location **history** DB (Cassandra-style, write-heavy) for ML/debugging |
| `MemRepository`, read-only interface | Existing user and friendship services, fronted by their own caches |
| SSE + `PUT` | WebSocket fleet: stateful servers, sticky load balancing, connection draining on deploy; periodic client heartbeats |
| `BaseContext` shutdown trick | Draining: mark server unschedulable, let connections migrate, then terminate |
| `-radius` + client-side filtering | Per-connection distance check in the WebSocket handler before forwarding |
| Six seeded users | 10M concurrent users, ~334K updates/s, ~14M pushes/s |

**The "nearby random person" epilogue.** The book closes with a variant —
seeing nearby *strangers* who opted in — solved with pub/sub channels **per
geohash cell**: publish your location to the channel of the cell you're in
(plus its 8 neighbors on the read side), and anyone subscribed to that cell
sees you. Every piece is already on your shelf: `geo.Encode` and
`geo.Neighbors` from Chapter 1, `pubsub.Hub` from this chapter. Topic strings
just change from user IDs to geohash prefixes — a good exercise if you want
one.

**Where to go next:** re-read the chapter's deep-dive section with this code
open — the pub/sub box, the TTL cache, the "how do we scale WebSocket
servers" discussion all now have running counterparts. Then see
[ROADMAP.md](../ROADMAP.md): Chapter 3 (Google Maps) is next, and its routing
graph reuses `internal/geo` just like this chapter did.

---

## Appendix — full verification

```sh
make fmt vet      # gofmt + go vet, whole repo
make test         # every package, both chapters
make test-race    # the hub hammer and stream tests under the race detector
make build        # bin/proximity and bin/nearbyfriends
```

Then the two-terminal demo from Step 8, the UI walk from Step 9, and one TTL
demo for the presence story end-to-end:

```sh
make run SVC=nearbyfriends ARGS="-ttl=15s"
# report as Budi, snapshot as Andi (Budi appears), wait ~16s,
# re-report as Andi only (your own entry must be fresh), snapshot again:
# Budi is gone. One more PUT from Budi and he's back.
```
