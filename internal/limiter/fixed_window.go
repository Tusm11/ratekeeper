package limiter

import (
    "context"
    "sync"
    "time"
)

type bucket struct {
    count       int
    windowStart time.Time
}

type FixedWindow struct {
    mu      sync.Mutex
    buckets map[string]*bucket
    now     func() time.Time

    // Sweeper lifecycle.
    stopSweeper   context.CancelFunc
    sweeperDone   chan struct{}
    sweepInterval time.Duration
}

// NewFixedWindow constructs a FixedWindow and starts a background sweeper
// that evicts buckets whose window ended more than `retention` ago.
// Call Close to stop the sweeper before discarding the limiter.
func NewFixedWindow(sweepInterval, retention time.Duration) *FixedWindow {
    ctx, cancel := context.WithCancel(context.Background())

    f := &FixedWindow{
        buckets:       make(map[string]*bucket),
        now:           time.Now,
        stopSweeper:   cancel,
        sweeperDone:   make(chan struct{}),
        sweepInterval: sweepInterval,
    }

    go f.runSweeper(ctx, retention)
    return f
}

func (f *FixedWindow) runSweeper(ctx context.Context, retention time.Duration) {
    defer close(f.sweeperDone)

    ticker := time.NewTicker(f.sweepInterval)
    defer ticker.Stop()

    for {
        select {
        case <-ctx.Done():
            return
        case <-ticker.C:
            f.sweep(retention)
        }
    }
}

func (f *FixedWindow) sweep(retention time.Duration) {
    f.mu.Lock()
    defer f.mu.Unlock()

    cutoff := f.now().Add(-retention)
    for key, b := range f.buckets {
        if b.windowStart.Before(cutoff) {
            delete(f.buckets, key)
        }
    }
}

// Close stops the background sweeper and waits for it to exit.
// Safe to call once; a second call will panic (context already cancelled).
func (f *FixedWindow) Close() error {
    f.stopSweeper()
    <-f.sweeperDone
    return nil
}

func (f *FixedWindow) Allow(ctx context.Context, key string, limit int, window time.Duration) (Result, error) {
    f.mu.Lock()
    defer f.mu.Unlock()

    now := f.now()
    b, ok := f.buckets[key]
    if !ok || now.Sub(b.windowStart) >= window {
        b = &bucket{count: 0, windowStart: now}
        f.buckets[key] = b
    }

    resetAt := b.windowStart.Add(window)

    if b.count >= limit {
        return Result{Allowed: false, Remaining: 0, ResetAt: resetAt}, nil
    }

    b.count++
    return Result{Allowed: true, Remaining: limit - b.count, ResetAt: resetAt}, nil
}