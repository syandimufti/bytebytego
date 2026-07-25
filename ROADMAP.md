# Roadmap: Chapters 2–13

Chapters 1 (Proximity Service) and 2 (Nearby Friends) are implemented. This
document plans the remaining chapters of *System Design Interview — An
Insider's Guide, Vol. 2* in the same style: small, in-memory, standard-library-only Go services, each built around
**one teaching crux** the way Chapter 1 is built around the pluggable geospatial
index. Chapters are implemented one at a time, in book order.

## Ground rules (the chapter template)

Every chapter must follow the Chapter 1 conventions:

- **Standard library only, everything in-memory, single process.** Where a
  chapter is inherently distributed (message queue, object storage, email),
  the "nodes" are simulated as in-process components/goroutines.
- **Layout:** `cmd/<name>/main.go` — flags, dependency wiring, seed data,
  graceful shutdown, mirroring `cmd/proximity/main.go` — plus layered
  `internal/<name>/` packages (domain primitives → service → `httpapi`).
  `internal/geo` stays top-level and shared (Chapters 2 and 3 reuse it).
- **One teaching crux per chapter.** Where the chapter contrasts two
  approaches, put them behind a small interface selectable with a flag, like
  `-index=geohash|quadtree`.
- **Tests assert against brute-force baselines and invariants**, not hardcoded
  outputs (the `TestIndexParity` pattern). Time-dependent behavior takes an
  injectable clock (`now func() time.Time`); concurrency claims run under
  `go test -race`.
- **Real-time push uses SSE** (`text/event-stream`) — the stdlib has no
  WebSocket, and one-directional server push covers every chapter that needs it.
- **Domain errors are sentinels** mapped to HTTP status in one
  `writeServiceError`-style function per chapter (`ErrNotFound`→404, validation
  →400, conflict/insufficient-X→409 or 422).
- Wire format is flat JSON DTOs in `httpapi`; domain types never leak tags.

## Step 0 — restructure (start of Chapter 2 work) — done

One-time change before any new chapter lands:

1. Move `internal/spatial`, `internal/business`, `internal/httpapi` under
   `internal/proximity/` (→ `internal/proximity/spatial`, etc.). `internal/geo`
   stays shared. Update imports; no behavior change; `make test` must pass.
2. Generalize the Makefile: `make build` builds every `cmd/*` into `bin/`;
   `make run SVC=proximity ARGS="-index=quadtree"` runs one service.
3. Update `CLAUDE.md` and `README.md` for the multi-service layout.

---

## Chapter 2 — Nearby Friends (`cmd/nearbyfriends`) — implemented

> Implementation deltas: the seed is Jakarta, not SF (consistent with
> Chapter 1's demo geography), and a `GET /v1/users` roster endpoint was added
> for the web UI's user picker — it stands in for the book's existing
> user/friendship services. Tutorial: docs/chapter-2-nearbyfriends-tutorial.md.

**Crux:** fanout-on-write pub/sub for live location updates, plus an ephemeral
location cache with TTL for presence. A location update is published to each
friend's channel; subscribers receive it over SSE; entries that outlive the TTL
mean the user is offline. (Book uses WebSocket + Redis pub/sub; here it's SSE +
an in-memory hub.)

**Packages** (`internal/nearbyfriends/`):
- `pubsub` — generic hub: `Subscribe(topic) (<-chan T, cancel)`, `Publish(topic, T)`.
  Slow subscribers are dropped, never block publishers.
- `presence` — TTL location cache: `Set(userID, geo.Point, now)`, `Get`,
  `Online(userID, now) bool`. Injectable clock.
- `friends` — user + friendship models, `MemRepository`, and `Service`:
  `UpdateLocation` (cache write + publish to every friend's topic),
  `NearbyFriends` snapshot (friends online within radius, nearest first —
  reuses `geo.DistanceMeters`).
- `httpapi` — handlers + SSE streaming endpoint.

**API:**

| Method | Path | Description |
|--------|------|-------------|
| `PUT`  | `/v1/users/{id}/location` | publish own location |
| `GET`  | `/v1/users/{id}/nearby-friends?radius=` | snapshot, nearest first |
| `GET`  | `/v1/users/{id}/stream` | SSE: friend location updates |

**Flags:** `-ttl=10m` (presence TTL), `-radius=8000` (default meters).
**Seed:** ~6 users with a small friendship graph, SF locations.

**Tests:** a friend's subscriber channel receives the update and a stranger's
does not; snapshot equals a brute-force scan of cache × friendship graph;
advancing the fake clock past TTL drops a user from the snapshot.

---

## Chapter 3 — Google Maps (`cmd/maps`)

**Crux:** shortest-path routing on a weighted road graph behind a `Router`
interface with two interchangeable implementations — Dijkstra and A* (haversine
heuristic) — selectable with `-router`. Edge weights are haversine distances, so
the A* heuristic is admissible and both routers must find equal-cost paths: the
direct analog of Chapter 1's index parity.

**Packages** (`internal/maps/`):
- `roadgraph` — `NodeID`, nodes carrying `geo.Point`, weighted undirected
  edges, adjacency lists, `NearestNode(geo.Point)` for snapping queries.
- `routing` — `type Router interface { Route(g, from, to) (Path, error) }`;
  `dijkstra.go`, `astar.go`; `Path` = node sequence + total meters;
  `ErrNoRoute` sentinel.
- `httpapi` — snap origin/destination to nearest nodes, return the polyline.

**API:** `GET /v1/routes?fromLat=&fromLng=&toLat=&toLng=` → ordered points,
distance in meters, node count. `GET /health`.

**Flags:** `-router=dijkstra|astar`.
**Seed:** synthetic SF lattice (~20×20 nodes) with a fraction of edges removed
so routes are non-trivial.

**Tests:** parity — for many random node pairs, both routers return equal-cost
paths (costs compared, not node sequences, since ties may differ); disconnected
pair → `ErrNoRoute` → 404; A* expands no more nodes than Dijkstra on average
(sanity, not strict per-query).

---

## Chapter 4 — Distributed Message Queue (`cmd/mq`)

**Crux:** the partitioned append-only commit log. Offsets, not deletion:
consuming never mutates the log; a consumer group is just a committed offset
per partition, which is what makes at-least-once delivery and replay trivial.

**Packages** (`internal/mq/`):
- `commitlog` — one partition: append-only record slice, `Append(Record) offset`,
  `Read(from offset, max)`. Records are immutable.
- `broker` — topics (N partitions each), producer routing (hash(key) →
  partition; round-robin when keyless), consumer groups with per-partition
  committed offsets, poll + explicit commit. Uncommitted → redelivered.
- `httpapi`.

**API:**

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/v1/topics` | create topic (name, partitions) |
| `POST` | `/v1/topics/{t}/messages` | produce (optional key) |
| `POST` | `/v1/topics/{t}/poll?group=&max=` | fetch next uncommitted batch |
| `POST` | `/v1/topics/{t}/offsets` | commit `{partition, offset}` for group |

**Flags:** `-partitions=3` (default for new topics).
**Seed:** one demo topic with a handful of messages.

**Tests:** every produced message is consumed at least once by a group of
concurrent consumers (`-race`); per-key ordering holds (same key → same
partition → offset order); poll-without-commit is redelivered; committed
offsets are monotonic; two groups consume independently.

---

## Chapter 5 — Metrics Monitoring & Alerting (`cmd/metrics`)

**Crux:** a bucketed time-series store (write path: cheap appends; read path:
aggregate over step-aligned windows) plus an alert evaluator running the
pending → firing → resolved state machine on a tick.

**Packages** (`internal/metrics/`):
- `tsdb` — series keyed by name + canonicalized labels; samples `(ts, value)`;
  `Query(metric, labels, start, end, step, agg)` with `avg|sum|min|max|count`.
- `alerting` — rule = query + threshold + `for` duration; evaluator with
  injectable clock/ticker; alert state transitions recorded to an in-memory
  alert log ("notification" = log entry).
- `httpapi`.

**API:** `POST /v1/metrics` (ingest batch), `GET /v1/query?...`,
`POST /v1/rules`, `GET /v1/alerts` (current states + history).

**Flags:** `-eval-interval=10s`.
**Seed:** a few series (cpu, requests) plus one demo rule.

**Tests:** every aggregator over every bucket equals a brute-force computation
from raw samples (parity); with a fake clock, a rule breaching the threshold
goes pending, fires only after `for` is sustained, and resolves when the value
recovers; out-of-order sample ingestion still queries correctly.

---

## Chapter 6 — Ad Click Event Aggregation (`cmd/adclick`)

**Crux:** event-time tumbling windows with a watermark and dedup — and the
book's reconciliation idea: the streamed aggregate must be re-derivable from
the raw event log, and a batch recount verifies it.

**Packages** (`internal/adclick/`):
- `rawlog` — append-only store of every accepted click event (id, adID,
  event-time); the reconciliation source of truth.
- `stream` — per-minute tumbling windows keyed by adID; watermark =
  max event time seen − allowed lateness; windows finalize when the watermark
  passes; duplicate event IDs within scope are dropped; events later than the
  watermark go to a late-event log instead of a closed window.
- `httpapi`.

**API:** `POST /v1/clicks` (single or batch), `GET /v1/ads/{id}/clicks?minute=`
(finalized count for that window), `GET /v1/ads/top?minutes=&n=` (top-N ads in
the last M minutes), `GET /v1/reconciliation` (streamed vs recount report).

**Flags:** `-window=1m -lateness=15s`.
**Seed:** none; tests and demo scripts drive it.

**Tests:** with shuffled, duplicated, and late events, every finalized window
count equals a brute-force recount from `rawlog` (parity); events beyond the
lateness bound never mutate a finalized window and appear in the late log;
top-N agrees with brute force.

---

## Chapter 7 — Hotel Reservation (`cmd/hotel`)

**Crux:** concurrency control for inventory behind a `Reserver` interface with
two implementations — pessimistic (per room-type lock) and optimistic (version
+ CAS retry) — selectable with `-locking`. Either way the invariant is the
same: never oversell. Idempotency keys make duplicate submissions safe.

**Packages** (`internal/hotel/`):
- `inventory` — per (hotel, roomType, date): `total`, `reserved`, `version`.
- `reserve` — `type Reserver interface { Reserve(hotelID, roomType, dates, n) error }`
  decrementing atomically across the whole date range or failing with
  `ErrNoAvailability`; `pessimistic.go` (locks acquired in canonical order),
  `optimistic.go` (read–check–CAS loop with a retry cap).
- `booking` — service: idempotency key → existing reservation (dedup), create/
  cancel (cancel restores inventory), overbooking multiplier applied to
  capacity.
- `httpapi`.

**API:** `GET /v1/hotels/{id}/availability?roomType=&from=&to=`,
`POST /v1/reservations` (idempotency key required), `GET /v1/reservations/{id}`,
`DELETE /v1/reservations/{id}`.

**Flags:** `-locking=pessimistic|optimistic`, `-overbook=1.0` (book: ~1.1).
**Seed:** 2 hotels × 2 room types × 30 days of inventory.

**Tests:** stress under `-race`: N goroutines racing for limited rooms — final
`reserved ≤ total × overbook` for **both** Reservers, and both end in an
equivalent consistent state (parity); duplicate idempotency key returns the
same reservation and books once; cancel restores availability; partial date
ranges never half-book.

---

## Chapter 8 — Distributed Email Service (`cmd/email`)

**Crux:** the queue-backed delivery pipeline — accept → outbox queue → delivery
worker → recipient mailbox — with retry/backoff and **idempotent delivery by
message ID**, so injected transient failures still deliver exactly once.

**Packages** (`internal/email/`):
- `message` — message model, mailboxes, folders (Inbox, Sent, Undeliverable).
- `queue` — in-memory outgoing queue with per-item attempt counts.
- `delivery` — worker pool consuming the queue; routes to each recipient's
  Inbox (the simulated cross-server hop); injectable failure hook for tests;
  delivery is a no-op if the mailbox already holds the message ID; after
  `-max-attempts`, an error report lands in the sender's Undeliverable folder.
- `search` — inverted index over subject/body tokens, updated on delivery.
- `httpapi`.

**API:** `POST /v1/messages` (send), `GET /v1/mailboxes/{user}/folders/{folder}`
(list, newest first), `GET /v1/messages/{id}`, `GET /v1/search?user=&q=`.

**Flags:** `-workers=4 -max-attempts=3`.
**Seed:** a few users with a short conversation pre-delivered.

**Tests:** with a hook failing the first two attempts, the message is delivered
exactly once (idempotency) and attempts are counted; permanent failure produces
an Undeliverable report and no partial recipient state; search results equal a
brute-force token scan over the mailbox (parity).

---

## Chapter 9 — S3-like Object Storage (`cmd/objectstore`)

**Crux:** strict separation of the metadata service from the data store, with
**content-addressed immutable data** (chunk key = SHA-256 of bytes): dedup
falls out for free, and versioning is purely a metadata concern — data is never
mutated.

**Packages** (`internal/objectstore/`):
- `datastore` — chunk store: `Put(bytes) (sha256Key, error)` (no-op if
  present), `Get(key)`, refcounts so `Delete` of the last referencing version
  garbage-collects the chunk.
- `metadata` — buckets; object name → ordered version list; version → chunk
  key + size + created-at; delete markers when versioning is on.
- `service` — put/get/list/delete, multipart upload sessions
  (initiate → upload parts → complete concatenates and stores).
- `httpapi` — raw bytes in bodies, S3-flavored paths.

**API:** `PUT /v1/buckets/{b}`; `PUT|GET|DELETE /v1/buckets/{b}/objects/{key}`
(`GET` takes `?versionId=`); `GET /v1/buckets/{b}/objects?prefix=` (list);
multipart: `POST …/objects/{key}?uploads`, `PUT …?uploadId=&part=`,
`POST …?uploadId=` (complete).

**Seed:** none.

**Tests:** put/get roundtrip is byte-identical including binary payloads; two
objects with identical content share one stored chunk (dedup); version list is
ordered and get-by-version returns historical bytes; multipart result equals a
single-shot put of the concatenation; delete with versioning adds a marker,
without versioning drops the refcount and GCs.

---

## Chapter 10 — Real-time Gaming Leaderboard (`cmd/leaderboard`)

**Crux:** a `Ranker` interface with two implementations — a Redis-style
**skip-list sorted set** and a **bucketed score counter** (valid because scores
are small bounded integers, rank = suffix sum) — selectable with `-ranker`.
The purest re-run of the Chapter 1 pattern: same contract, different
data-structure trade-offs, one parity test.

**Packages** (`internal/leaderboard/`):
- `rank` — `type Ranker interface { IncrBy(member, delta); Score(member);
  Rank(member) (int, bool); Top(n); Around(member, k) }`. Rank is 1-based,
  highest score first; ties break lexicographically by member so all
  implementations are deterministic. `skiplist.go`, `buckets.go`.
- `game` — service: one Ranker per month key (`2026-07`), validation.
- `httpapi`.

**API:** `POST /v1/scores` (userID, points), `GET /v1/leaderboard/top?n=10`,
`GET /v1/leaderboard/rank/{user}`, `GET /v1/leaderboard/around/{user}?k=2`.

**Flags:** `-ranker=skiplist|buckets`.
**Seed:** ~20 players with random scores.

**Tests:** randomized op sequence applied to both Rankers and a brute-force
sorted slice — `Rank`, `Top`, and `Around` agree at every step (parity);
concurrent `IncrBy` under `-race` loses no increments.

---

## Chapter 11 — Payment System (`cmd/payment`)

**Crux:** correctness under retries against an unreliable external PSP:
idempotency keys make retries safe, a **double-entry ledger** makes money
movements auditable (debits always equal credits), and a reconciliation pass
catches divergence between our ledger and the PSP's records.

**Packages** (`internal/payment/`):
- `ledger` — accounts, journal entries with ≥2 balanced legs; `Post(entry)`
  rejects unbalanced entries; `Balanced()` global invariant check.
- `psp` — `type PSP interface { Charge(idemKey, amount) (ChargeResult, error) }`
  with an in-memory simulated PSP: injectable failure/timeout rate, dedups by
  idempotency key on its side (as real PSPs do), keeps its own charge records
  for reconciliation.
- `checkout` — payment order state machine (pending → executing →
  succeeded|failed), idempotency-key dedup at our edge, bounded retry with
  backoff, ledger posting on success.
- `reconcile` — compares PSP charge records against ledger entries; reports
  mismatches.
- `httpapi`.

**API:** `POST /v1/payments` (idempotency key required), `GET /v1/payments/{id}`,
`GET /v1/accounts/{id}/balance`, `POST /v1/reconciliation` → report.

**Flags:** `-psp-fail-rate=0.2` (demo).
**Seed:** buyer/merchant accounts with opening balances.

**Tests:** with the PSP timing out randomly, driving a payment to completion via
retries yields exactly one PSP charge and one ledger entry (no double-charge);
`Balanced()` holds after every randomized sequence (invariant); reconciliation
flags an artificially injected orphan PSP charge.

---

## Chapter 12 — Digital Wallet (`cmd/wallet`)

**Crux:** **event sourcing** — the append-only event log is the source of
truth; balances are a projection; replaying the log reproduces the exact state.
Cross-wallet transfers run as a two-phase saga (debit event, then credit event)
with a compensating refund event on failure — no event is ever deleted.

**Packages** (`internal/wallet/`):
- `eventlog` — globally ordered append-only log (sequence numbers); event
  types: `Deposited`, `Debited`, `Credited`, `Compensated`.
- `state` — balance projection: incremental `Apply(event)` and full
  `Replay(log)` from scratch.
- `transfer` — saga coordinator: validate + debit → credit → complete; on
  failure after debit (injectable), append a compensating credit back to the
  source; idempotency-key dedup for transfer submission.
- `httpapi`.

**API:** `POST /v1/wallets` (initial deposit), `GET /v1/wallets/{id}`,
`GET /v1/wallets/{id}/events`, `POST /v1/transfers` (idempotency key),
`GET /v1/transfers/{id}`.

**Flags:** `-fail-rate=0` (inject transfer failures for demos).
**Seed:** 3 wallets with deposits.

**Tests:** after randomized concurrent transfers, `Replay(log)` equals the live
projection exactly (parity — the event-sourcing promise); total money is
conserved across transfers (invariant); a failed transfer ends with both
balances unchanged and a compensation event in the log; duplicate idempotency
key does not transfer twice.

---

## Chapter 13 — Stock Exchange (`cmd/exchange`)

**Crux:** a **limit order book with price-time priority** driven by a
**deterministic single-goroutine sequencer**: every command (new order, cancel)
flows through one channel, gets a sequence number, and mutates the book in
order — so replaying the same command sequence always produces identical
trades. Determinism *is* the design.

**Packages** (`internal/exchange/`):
- `orderbook` — bid/ask sides, sorted price levels, FIFO queue per level,
  matching with partial fills; trade price is the resting order's price;
  cancel by order ID. Pure single-threaded data structure, no locks.
- `sequencer` — the one goroutine: consumes commands from a channel, stamps
  sequence numbers, applies to the book, appends resulting trades to the trade
  log, fans executions out to an SSE hub.
- `market` — service: submit/cancel, order lookup, L2 snapshot, trade history.
- `httpapi`.

**API:** `POST /v1/orders` (limit only: side, price, qty),
`DELETE /v1/orders/{id}`, `GET /v1/orderbook?depth=5` (L2),
`GET /v1/trades?since=`, `GET /v1/stream` (SSE executions).

**Seed:** a resting book of a few bids and asks around a mid price.

**Tests:** determinism — feeding the same command sequence into two fresh
engines yields identical trade logs and final books; parity against a naive
brute-force reference matcher on small random workloads; invariants after
every command: best bid < best ask, no negative quantities, fills execute at
the resting order's price, cancels of filled orders are rejected.

---

## Order and reuse

Implement in book order, 2 → 13. Notable couplings:

- **2 and 3** reuse `internal/geo` (distance, and Chapter 2's radius filter).
- **6** is conceptually a consumer of **4**'s queue; it stays self-contained,
  but build 4 first — its log/offset vocabulary makes 6's windowing clearer.
- **11 and 12** pair naturally: the double-entry ledger and the event-sourced
  wallet are two takes on "money movements as immutable records"; implement
  back-to-back.
- **13**'s sequencer is the single-writer endpoint of the determinism thread
  running through 4 (log order), 6 (event time), and 12 (replay).
