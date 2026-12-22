package limiter

import (
    "context"
    "math"
    "sync"
    "time"
)

type tokenBucket struct {
    tokens     float64
    lastRefill time.Time
}

type TokenBucket struct {
    mu      sync.Mutex
    buckets map[string]*tokenBucket
    now     func() time.Time

    stopSweeper   context.CancelFunc
    sweeperDone   chan struct{}
    sweepInterval time.Duration
    retention     time.Duration
}

func NewTokenBucket(sweepInterval, retention time.Duration) *TokenBucket {
    ctx, cancel := context.WithCancel(context.Background())

    t := &TokenBucket{
        buckets:       make(map[string]*tokenBucket),
        now:           time.Now,
        stopSweeper:   cancel,
        sweeperDone:   make(chan struct{}),
        sweepInterval: sweepInterval,
        retention:     retention,
    }
    go t.runSweeper(ctx)
    return t
}

func (t *TokenBucket) Allow(ctx context.Context, key string, limit int, window time.Duration) (Result, error) {
    t.mu.Lock()
    defer t.mu.Unlock()

    now := t.now()
    capacity := float64(limit)
    refillPerSec := capacity / window.Seconds()

    b, ok := t.buckets[key]
    if !ok {
        // New bucket starts full — allow immediate burst.
        b = &tokenBucket{tokens: capacity, lastRefill: now}
        t.buckets[key] = b
    }

    // Refill based on elapsed time, capped at capacity.
    elapsed := now.Sub(b.lastRefill).Seconds()
    b.tokens = math.Min(capacity, b.tokens+elapsed*refillPerSec)
    b.lastRefill = now

    if b.tokens < 1.0 {
        // Time until we have a full token available.
        secondsUntilToken := (1.0 - b.tokens) / refillPerSec
        resetAt := now.Add(time.Duration(secondsUntilToken * float64(time.Second)))
        return Result{Allowed: false, Remaining: 0, ResetAt: resetAt}, nil
    }

    b.tokens--
    // Approximate "reset" as when the bucket would refill to full.
    secondsToFull := (capacity - b.tokens) / refillPerSec
    resetAt := now.Add(time.Duration(secondsToFull * float64(time.Second)))
    return Result{
        Allowed:   true,
        Remaining: int(math.Floor(b.tokens)),
        ResetAt:   resetAt,
    }, nil
}

func (t *TokenBucket) runSweeper(ctx context.Context) {
    defer close(t.sweeperDone)

    ticker := time.NewTicker(t.sweepInterval)
    defer ticker.Stop()

    for {
        select {
        case <-ctx.Done():
            return
        case <-ticker.C:
            t.sweep()
        }
    }
}

func (t *TokenBucket) sweep() {
    t.mu.Lock()
    defer t.mu.Unlock()

    cutoff := t.now().Add(-t.retention)
    for key, b := range t.buckets {
        if b.lastRefill.Before(cutoff) {
            delete(t.buckets, key)
        }
    }
}

func (t *TokenBucket) Close() error {
    t.stopSweeper()
    <-t.sweeperDone
    return nil
}