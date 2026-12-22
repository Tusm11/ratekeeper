# Ratekeeper — Design Notes

## Goal
Standalone HTTP rate-limiting service. Other services call /check to
ask "is this key within its limit right now?"

## Non-goals
- Multi-tenancy, billing, admin UI
- gRPC (HTTP/JSON only)
- Persistence of limit configs (configs come in each request for now)

## Phase 1 (current)
Single node, in-memory, fixed window.