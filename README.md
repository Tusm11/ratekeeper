# ratekeeper

A standalone HTTP rate-limiting service in Go. Other services call `/v1/check` to ask "is this key within its limit right now?" and get allow/deny plus remaining budget.

Built as a Go + distributed-systems practice project. Four in-memory algorithms and one Redis-backed algorithm share a common `Limiter` interface. State can live in-process or in Redis — the HTTP layer never changes.

## Why this project

Rate limiting shows up in every real backend, and the algorithm choice has real tradeoffs that you can only feel by building a few and watching them behave differently under the same traffic. Doing it both in-memory and distributed also surfaces the single hardest lesson in distributed state: compound read-modify-write needs server-side atomicity.

## Algorithms

| Algorithm                   | Memory per key | Accuracy | Notes |
| --------------------------- | -------------- | -------- | ----- |
| `fixed_window`              | O(1)           | Burst at window boundaries | Simplest, instructive failure mode |
| `sliding_window_log`        | O(N requests)  | Exact    | Perfect, but expensive on high-rate keys |
| `sliding_window_counter`    | O(1)           | ~99% on uniform traffic | Weighted-average approximation |
| `token_bucket`              | O(1)           | Burst-friendly | What real APIs (AWS, Stripe, GitHub) use |
| `redis_token_bucket`        | O(1) in Redis  | Same as `token_bucket` | Distributed: state in Redis, atomicity via Lua |

Pick with `ALGO=...` at startup. Only `redis_token_bucket` requires `REDIS_URL`.

## Run it

Requires Go 1.22+ and (for the Redis algorithm) Docker.

```bash
# In-memory, token bucket
ALGO=token_bucket go run ./cmd/server

# Redis-backed
cd deploy && docker compose up -d redis && cd ..
REDIS_URL=redis://localhost:6379/0 ALGO=redis_token_bucket go run ./cmd/server
```

PowerShell syntax if you're on Windows:

```powershell
$env:ALGO="token_bucket"; go run ./cmd/server
```

## Try it

```bash
curl -X POST http://localhost:8080/v1/check \
  -H "Content-Type: application/json" \
  -d '{"key":"user:42","limit":5,"window":"10s"}'
```

Response:

```json
{"allowed": true, "remaining": 4, "reset_at": "2026-12-22T22:30:15Z"}
```

Once limit is hit:

```json
{"allowed": false, "remaining": 0, "reset_at": "2026-12-22T22:30:15Z"}
```

Response status is 429 when denied.

## Two-node demo (proves distribution)

Start two instances on different ports, both pointing at the same Redis:

```bash
# Terminal 1
PORT=8080 REDIS_URL=redis://localhost:6379/0 ALGO=redis_token_bucket go run ./cmd/server
# Terminal 2
PORT=8081 REDIS_URL=redis://localhost:6379/0 ALGO=redis_token_bucket go run ./cmd/server
```

Hit either — the 5-request limit is shared. 3 requests at :8080 + 3 at :8081 = 5 allowed, 1 denied.

Peek at the shared state:

```bash
docker exec -it ratekeeper-redis redis-cli HGETALL "ratekeeper:tb:user:42"
```

## Layout

```
cmd/server/              # main.go — HTTP server, graceful shutdown, wiring
internal/
  limiter/               # Limiter interface + algorithm implementations
    limiter.go              # interface + Result
    factory.go              # picks algorithm by name
    fixed_window.go
    sliding_window.go       # sliding window log
    sliding_window_counter.go
    token_bucket.go
    redis_token_bucket.go   # Go wrapper around the Lua script
    redis_token_bucket.lua  # atomic script, embedded into the binary
  store/
    redis.go              # Redis client with timeouts + ping
  config/
    config.go             # env var helpers
deploy/
  docker-compose.yml      # Redis for local dev
DESIGN.md                 # decision log — read this if you want the why
```

## Config

| Env var             | Default                       | Notes |
| ------------------- | ----------------------------- | ----- |
| `PORT`              | `8080`                        | |
| `ALGO`              | `fixed_window`                | Algorithm name (see table above) |
| `SWEEP_INTERVAL`    | `1m`                          | In-memory algos — how often stale keys are evicted |
| `RETENTION`         | `10m`                         | In-memory algos — max idle time before a key is dropped |
| `REDIS_URL`         | (empty)                       | Empty = in-memory mode. Required for `redis_token_bucket`. |
| `REDIS_KEY_PREFIX`  | `ratekeeper:tb`               | Namespace for keys in Redis |
| `REDIS_TTL`         | `1h`                          | How long Redis keeps a bucket after last touch |

## Endpoints

- `POST /v1/check` — the rate-limit check. Body: `{key, limit, window}`. Returns 200 allow or 429 deny.
- `GET /healthz` — process alive
- `GET /readyz` — dependencies reachable (pings Redis if configured)

## Tests

```bash
go test ./...
```

Includes a concurrency test that fires 100 parallel requests at the same key with limit=50 and asserts exactly 50 are allowed — proving the mutex is actually serializing correctly.

## Not done (intentional scope)

- No per-tenant auth or admin UI
- No gRPC
- In-memory algorithms don't degrade gracefully if Redis is the chosen backend and fails mid-request (next iteration: fail-open policy with a local cache)
- No Prometheus `/metrics` yet

## Design notes

See `DESIGN.md` for the decision log: why each algorithm was picked, what tradeoffs each one has, and which decisions would need to change at larger scale.
