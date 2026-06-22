# scyna-impl — framework core: engine (NATS) + utility libs

> Inspired by [scyna](https://github.com/hongsan/scyna) and [go-zero](https://github.com/zeromicro/go-zero).

A working reference implementation for the architecture separation described in
[`../../25-engine-vs-3rd-and-system-overview.md`](../../25-engine-vs-3rd-and-system-overview.md):
**engine** (communication + load balancing on NATS) depends on **utility libs** (`x/*`),
never the other way around.

> 📊 **Sơ đồ kiến trúc:** xem [`ARCHITECTURE.md`](./ARCHITECTURE.md) (hình SVG trong [`docs/diagrams/`](./docs/diagrams))
> — dependency layers · request lifecycle · 4 messaging planes · server entrypoints.

---

## Architecture

### Dependency layers

```text
┌────────────────────────────────────────────────────────────────┐
│                      Your Service                              │
│           (feeding-svc / news-feed-svc / auth-svc …)          │
└────────────────────────────┬───────────────────────────────────┘
                             │ uses
              ┌──────────────▼──────────────────┐
              │            engine/               │
              │  App · Context · Endpoint        │
              │  Middleware · DomainBus · Signal │
              │  Task · Session · Settings       │
              └───────┬───────────────┬──────────┘
                      │               │ implements via interface
          ┌───────────▼────┐   ┌──────▼────────────────────┐
          │   x/*  (3rd)   │   │     transport/nats/        │
          │  idgen         │   │  Transport (req/reply)     │
          │  resilience    │   │  Bus (pub/sub)             │
          │  crypto · auth │   │  DurableBus (JetStream)   │
          │  config        │   └───────────────────────────┘
          └────────────────┘
```

`x/*` has zero knowledge of `engine` or `transport`. The fitness test in
[arch_test.go](arch_test.go) enforces this boundary at every CI run.

---

### Request lifecycle

```text
Client / API Gateway
        │
        │  NATS request  {"tid":…, "tok":"<jwt>", "dl":<deadline-ns>, "b":<body>}
        ▼
┌────────────────────────────────────────────┐
│  transport/nats  QueueSubscribe            │
│  subject: "API.user.profile"               │  ← load-balanced across
│  queue group: "API"                        │    all service instances
└────────────────────┬───────────────────────┘
                     │ raw []byte
┌────────────────────▼───────────────────────┐
│  engine.Endpoint()                         │
│  · decode wireRequest                      │
│  · reconstruct deadline-bounded context    │
│  · newContext(TraceID, Token, Headers)     │
└────────────────────┬───────────────────────┘
                     │ *Context + body []byte
        ┌────────────▼──────────────────────────────┐
        │            Middleware chain                │
        │                                           │
        │  Recover ──► Timeout ──► RateLimit        │
        │     ──► Tracing ──► Logging ──► Auth      │
        │     ──► [per-endpoint middleware] ──► ...  │
        └────────────┬──────────────────────────────┘
                     │
        ┌────────────▼──────────────────────────────┐
        │  Typed handler  fn(c *Context, Req) Resp  │
        │                                           │
        │  c.Log.Info(…)          ← trace-scoped    │
        │  c.Raise(OrderPlaced{}) ← domain event    │
        │  InvokeEndpoint(…)      ← child span      │
        └────────────┬──────────────────────────────┘
                     │ encode wireResponse {"b":<resp>}
        NATS reply ◄─┘
```

---

### Real-world example — media content platform

```text
                  ┌──────────────────────────────────┐
  Browser / App ──►     API Gateway  (HTTP → NATS)   │
                  └─────────────────┬────────────────┘
                                    │
                 ┌──────────────────▼───────────────────────────┐
                 │               NATS Cluster                    │
                 │  Core NATS : request/reply  (queue groups)   │
                 │  JetStream : durable streams (at-least-once)  │
                 └───┬────────────┬──────────────┬──────────────┘
                     │            │               │
          ┌──────────▼──┐  ┌──────▼──────┐  ┌────▼──────────┐
          │ feeding-svc │  │ news-feed   │  │  auth-svc     │
          │  (3 pods)   │  │  (2 pods)   │  │  (2 pods)     │
          │  queue grp  │  │  queue grp  │  │  queue grp    │
          └──────┬──────┘  └─────────────┘  └───────────────┘
                 │
                 │  on PostPublished (JetStream, durable)
                 ▼
          ┌─────────────────────────────────────────────┐
          │         Event consumer (inbox)               │
          │  · idempotent (dedup by event-id)            │
          │  · fan-out to search-index-svc, notif-svc   │
          └──────────────────────────┬──────────────────┘
                                     │
                 ┌───────────────────▼───────────────────┐
                 │         DomainBus  (in-process)        │
                 │  PostPublished → update local cache    │
                 │                → emit audit log        │
                 │  (async, trace-child of the publisher) │
                 └───────────────────────────────────────┘
```

**Key properties demonstrated by the design:**

| Concern | Mechanism |
| --- | --- |
| Load balancing | NATS queue groups — any pod handles any request |
| Trace propagation | `TraceID` / `ParentID` carried in `wireRequest` across services |
| Auth | JWT verified server-side by `Auth` middleware; token never forwarded internally |
| Deadline propagation | `dl` unix-nano in envelope; server cancels early if caller already timed out |
| At-least-once delivery | JetStream durable consumer + `event.Inbox` dedup |
| In-process fan-out | `DomainBus` — async, zero network hop, child trace of the handler |
| Graceful shutdown | `App.Run()` blocks on SIGINT/SIGTERM then drains subscriptions in reverse order |

---

## Package map

```text
module github.com/scyna/impl
  x/idgen          3rd  — distributed ID (prefix<<44 | seq), thread-safe
  x/resilience     3rd  — circuit breaker · token-bucket limiter · retry · timeout · shedder (load shedding)
  x/singleflight   3rd  — coalesce concurrent calls with the same key
  x/config         3rd  — layered loader: defaults < JSON file < env (type inference)
  x/crypto         3rd  — argon2id · AES-256-GCM · JWT HS256/RS256 · CSPRNG
  x/auth           3rd  — OAuth2 resource server: verify RS256/HS256, JWKS by kid,
                          check iss/aud, extract Subject + scopes + roles
  x/sqlx           3rd  — (phase 2) *sql.DB wrapper: per-query log+trace via Observer
  x/cache          3rd  — (phase 2) cache-aside + breakdown/penetration protection
  x/httpx          3rd  — (phase 2) HTTP server middleware + client RoundTripper with trace
  x/syncx          3rd  — (phase 2) concurrency Limit + generic resource Pool
  x/mr             3rd  — (phase 2) bounded-concurrency Finish/ForEach/Map/MapReduce (generics)
  x/fx             3rd  — (phase 2) functional Stream pipeline: From/Filter/Map/Reduce/Parallel
  x/bloom          3rd  — (phase 2) in-memory Bloom filter (double hashing)
  x/hash           3rd  — (phase 2) consistent hashing ring (virtual nodes)
  x/discovery      3rd  — (phase 2) service registry interface + InProcess impl (etcd = adapter later)

  engine/          core
    transport.go         Transport interface (request/reply + queue-group subscribe)
    bus.go               Bus interface (pub/sub); DurableBus for JetStream
    engine.go            Engine + Options (codec · idgen · trace · log · middleware)
    error.go             Coded Error; only Code+Message sent over wire (no internal leakage)
    envelope.go          wireRequest / wireResponse: TraceID · ParentID · Token · Deadline
    context.go           Context: std ctx · TraceID · Token · Headers · Logger · child Call
    codec.go             Codec interface (JSON default; proto plug-in later)
    router.go            path → NATS subject (:id → *), Endpoint(), Request()
    typed.go             RegisterEndpoint / CallEndpoint / InvokeEndpoint (generics + codec)
    middleware.go        Recover · Timeout · RateLimit · Breaker · Logging · Tracing · Auth
    trace.go             Span + TraceSink (swap in OTel / Prometheus / NATS sink)
    log.go               Logger / LogSink + AsyncSink (buffered, trace-correlated)
    signal.go            Signaler: ScopeInstance (queue-balanced) · ScopeAll (broadcast)
    app.go               App: OnStart/OnStop lifecycle, Run() blocks on SIGINT/SIGTERM
    session.go           Session: instance ID · sequence counter · periodic heartbeat
    domainevent.go       DomainBus in-process: RegisterDomainHandler[E] · Context.Raise
    task.go              Task builder (fluent) + Scheduler interface (backend plug-in)
    settings.go          Dynamic settings: cache + SettingsStore interface + live-update via signal

  transport/nats/  core  — Transport + Bus on real NATS: queue-group load balance,
                           request/reply with RequestWithContext, pub/sub/broadcast
    jetstream.go         engine.DurableBus on JetStream: persistent events + ack/nak redelivery
    sinks.go             SignalTraceSink / SignalLogSink: emit spans and logs over Bus

  event/           core  — outbox (at-least-once publish) + inbox (idempotent consume) on engine.Bus
  _example/        demo  — runnable examples for each major feature
  arch_test.go     guard — enforces dependency direction: x/* ↛ engine ↛ transport (concrete)
```

---

## Build & test

Requires network on first run (`go mod tidy` pulls `nats.go` + embedded `nats-server`).

This module is intentionally **excluded from the root `go.work`** (it is a reference
implementation, not a production service). Pass `GOWORK=off` to every command, otherwise
Go will error with `directory prefix . does not contain modules listed in go.work`.

```bash
cd architecture-proposal/references/scyna-impl

GOWORK=off go mod tidy            # fetch dependencies, generate go.sum
GOWORK=off go vet ./...
GOWORK=off go test ./...          # unit + integration tests (embedded NATS server)

# run examples
GOWORK=off go run ./_example/           # basic: typed endpoint + domain event
GOWORK=off go run ./_example/02_signal/ # Signal: ScopeAll broadcast vs ScopeInstance queue
GOWORK=off go run ./_example/03_chained/# InvokeEndpoint: child-span trace propagation
GOWORK=off go run ./_example/04_auth/   # Auth middleware: JWT HS256 + scope enforcement
```

---

## What the tests prove

**Unit — `x/`** (no NATS needed):

- `idgen`: no duplicates, correct prefix encoding, concurrent-safe.
- `resilience`: breaker closed→open→half-open→closed; half-open failure reopens; limiter burst then deny + refill; retry until success or exhausted.
- `singleflight`: 20 concurrent calls on the same key → underlying function runs exactly once.
- `config`: precedence defaults < file < env; type inference for int/bool/string; missing file is silently skipped.
- `crypto`: argon2id hash + verify; AES-GCM round-trip + tamper detection; JWT sign/verify + wrong secret + expired.
- `auth`: RS256 (static key) + HS256 verify; reject wrong issuer / wrong audience; JWKS resolution via httptest; scope and role extraction.

**Integration — `transport/nats/nats_test.go`** (embedded NATS server):

- **Load balance**: 30 requests via queue group `API` → all 3 subscribers receive roughly equal share.
- **Request/reply** happy path + **RemoteError** carries stable error code across the wire.
- **No responder** → `engine.ErrNoResponder`.
- **Rate limit** (server-side limiter) → 2 requests pass, 3 are rejected.
- **Circuit breaker** (client-side) opens after consecutive failures → `ErrBreakerOpen`, server never called.
- **Retry** (client-side): server fails twice then succeeds → exactly 3 total calls.

**Event layer — `event/event_test.go`** (embedded NATS server):

- **Outbox relay**: append → `PublishPending` pushes to bus → consumer receives; no pending events remain after relay.
- **Inbox idempotent**: same event delivered twice (simulating at-least-once) → handler runs exactly once.

**Fitness — `arch_test.go`**:

- `x/*` does not import `engine`, `transport`, or `event`.
- `engine` and `event` do not import any concrete transport (only interfaces).
- `_test.go` files are excluded from the check.

---

## Dependency boundary (invariant)

```text
x/*  ←  engine  ←  transport/nats
          ↑
        event/
```

`x/*` knows nothing about `engine`. `engine` imports only `x/resilience` (for middleware).
`transport/nats` imports `engine` to implement its interfaces. This is the invariant that
`arch_test.go` guards — any violation is a compile-time test failure.

---

## What is complete

- **Endpoint layer**: typed handler + codec, full middleware stack, trace/log, cross-service
  trace propagation (`InvokeEndpoint` carries `ParentID` in the wire envelope).
- **JetStream Bus** (`transport/nats/jetstream.go`): persistent events, durable consumer,
  real ack/nak redelivery. `event.Consumer` upgrades automatically when `DurableBus` is present;
  falls back to core NATS otherwise. The `Bus` interface is unchanged.
- **Deadline propagation**: `context.Context` deadline serialized as unix-nano in the wire
  envelope; server reconstructs it and cancels processing early if the caller already timed out.
- **NATS sinks** (`transport/nats/sinks.go`): `SignalTraceSink` / `SignalLogSink` publish
  spans and log records over the Bus — engine core remains transport-agnostic.
- **Runtime group**: `App` (lifecycle + graceful shutdown in reverse registration order),
  `Session` (instance ID / sequence / heartbeat), `DomainBus` (in-process async events with
  child trace), `Task` (fluent builder + `Scheduler` interface), `Settings` (live config +
  `SettingsStore` interface). All backends are interfaces — in-memory implementations exist
  only in tests, keeping the core free of embedded state.

---

## Phase 2 — go-zero style utility layer

- Real `OutboxStore` / `InboxStore` adapters (Postgres / Scylla) replacing the in-memory stubs.
- `x/sqlx`: DB driver wrapper (Scylla / MySQL / Oracle / Postgres) with per-query log + trace.
- Proto codec plug-in (`Codec` interface) to replace JSON when binary parity with scyna-go is needed.
- Production observability: OTel exporter and Prometheus collector as `TraceSink` / `LogSink` implementations.
