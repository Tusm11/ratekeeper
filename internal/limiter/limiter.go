package limiter

import (
	"context"
	"time"
)

// Result is what a limiter returns for a single Allow check.
type Result struct {
	Allowed   bool      // Whether the request was allowed.
	Remaining int       // Requests still allowed in the current window/budget.
	ResetAt   time.Time // When remaining budget resets (or next token becomes available).
}

// Limiter is the contract every algorithm (fixed window, sliding window log,
// sliding window counter, token bucket, etc.) satisfies. Different
// implementations may back their state in memory, Redis, or anywhere else.
type Limiter interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) (Result, error)
}
