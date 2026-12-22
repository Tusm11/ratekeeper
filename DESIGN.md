# ratekeeper — Design Notes

Decision log. Each entry answers "why this, over the alternatives" — so future me (or a reader) can see the reasoning, not just the code.

## Goal

A standalone HTTP service other apps call to ask "is this key within its limit right now?" Returns allow/deny plus remaining budget and a reset time. Must support multiple algorithms, and work both single-node (in-memory) and distributed (shared state).

## Non-goals

- Multi-tenancy, billing, admin UI
- gRPC — HTTP/JSON is enough
- Persisting limit configs across restarts — config comes in with each request

## Core shape

A `Limiter` interface:

```go
Allow(ctx, key, limit, window) (Result, error)
```

The HTTP handler holds a `Limiter` and doesn't know which algorithm is behind it. Algorithm chosen at startup via `ALGO` env var. A factory (`limiter.New`) constructs the right implementation and returns the interface.

## Why `context.Context` in the interface

The in-memory algorithms ignore it. Redis-backed ones use it for request-scoped cancellation. Adding it from day one means later implementations don't force an interface break.

## Why `Result` struct instead of multiple return values

Clients need more than yes/no — they want `Remaining` and `ResetAt` to render `X-RateLimit-*` and `Retry-After` headers. Named fields read cleaner at call sites than `(bool, int, time.Time, error)`.

## Why `Close()` returned separately from the interface

Not every implementation has a background goroutine. Keeping lifecycle out of the behavioral interface is a general Go principle. Factory returns `(Limiter, func() error, error)` instead.

## Algorithm choices (and why each one exists)

### Fixed window
Simplest. One counter per key, resets on window boundary. Known limitation: burst across window boundaries (5 at t=9.9s + 5 at t=10.1s = 10 in 0.2s under `limit=5/10s`). Not a bug — the pedagogical point.

### Sliding window log
Perfect accuracy by keeping the actual timestamp of every allowed request. Memory cost: O(allowed requests in current window) per key. At 1000 req/s with a 60s window, that's 60k timestamps per key — not viable for big keyspaces at high rate. Motivates the next algorithm.

### Sliding window counter
Weighted-average approximation. Two integers per key: current and previous window counts. On each call, weight the previous count by the un-elapsed fraction of the current window and add to the current count. O(1) memory, within ~1% of ground truth on uniform traffic, degrades gracefully with bursty traffic. The standard choice for most production rate limiters.

### Token bucket
Different mental model: capacity + refill rate. Burst-friendly — allows bursts up to capacity when idle, caps sustained rate at refill. What AWS/Stripe/GitHub actually use. Our interface collapses this to `capacity = limit`, `refill = limit/window` — doesn't let callers express asymmetric burst vs sustained. Known limitation; would need interface extension to fix.

### Redis token bucket
State in a Redis hash, atomicity via a Lua script. No in-process state. The next section covers why.

## Why Lua for Redis

A naive GET-compute-SET races: two concurrent Allows read the same value, both decrement, both write — a token gets double-spent. Options:

- **WATCH/MULTI/EXEC** — optimistic locking, retry on conflict. Works but spins under contention.
- **MULTI/EXEC alone** — just queues commands, not actually atomic for read-then-write.
- **Lua `EVAL`** — Redis runs the script atomically on its single-threaded event loop. No other command interleaves.

Lua wins. The script is embedded into the Go binary via `//go:embed`, so there's no runtime file dependency. `redis.NewScript` wraps it with EVALSHA caching and auto-falls-back to EVAL if Redis flushed its script cache.

## Why state is a Redis hash, not a JSON blob

`HMGET`/`HMSET` on individual fields is cheaper than parsing JSON inside Lua on every call. Hashes are also memory-efficient in Redis's internal representation.

## Why `PEXPIRE` on every write

In-memory algorithms need a background sweeper goroutine to evict cold keys. Redis offers TTL natively. Setting `PEXPIRE` on every write means Redis evicts idle buckets automatically — no sweeper needed on the Go side.

## Why fail-loud on misconfiguration

If `ALGO=redis_token_bucket` but `REDIS_URL` is empty, the factory refuses to start. The alternative — silently falling back to in-memory — would mean the "distributed" rate limiter is secretly per-node. That's a worse failure mode than crashing at boot.

## `/healthz` vs `/readyz`

- `/healthz` = "my process is alive" (don't restart me)
- `/readyz` = "my dependencies are reachable" (route traffic to me)

Standard split. Lets orchestrators distinguish between "the pod is broken" and "the pod is fine but Redis is down."

## Known rough edges / future work

- **Fail-open vs fail-closed when Redis dies mid-request.** Currently returns 500. Real options: fail-open (allow on Redis error, minimizes impact on upstream), fail-closed (deny everything, strict), or a local cache that serves stale decisions for a short window.
- **Local cache in front of Redis.** Every request hits Redis today. A per-node LRU of recent Allow results (with a short TTL) would cut Redis load dramatically in exchange for a small, bounded over-allowance under hot keys.
- **Interface can't express asymmetric burst vs sustained for token bucket.** Real APIs want "100 req/s sustained, but allow bursts of 500." Our `(limit, window)` collapses this to one knob. Fix: extended request body with optional capacity override.
- **Sweeper holds the mutex for its whole pass.** Fine at small scale. At millions of keys this becomes a latency spike. Sharded map + per-shard mutex would fix it.
- **Pretend-free sliding window log slice reuse.** Reslicing drops the head but doesn't reclaim memory until the underlying array is GC'd. Periodic copy-to-fresh-slice would help for very-hot keys.
- **No Prometheus `/metrics` yet.** Blocks real observability; would add allowed/denied counters per algorithm.
- **No load test numbers in the README.** Need to benchmark before claiming throughput.
- **Single-point Redis in this setup.** Production would use Redis Sentinel or Cluster; the current setup is a single container.

## What this project was for

Practicing Go backend fluency (`net/http`, goroutine lifecycle, interfaces, `context`, `//go:embed`) alongside system-design decisions (algorithm tradeoffs, atomicity, fail-open vs fail-closed, healthz/readyz) in one buildable thing. Each algorithm earns the next — the limitations of fixed window motivate sliding window log, the memory cost of that motivates sliding window counter, and the whole in-memory family motivates the Redis-backed version.
