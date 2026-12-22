package limiter

import (
    "context"
    "sync"
    "time"
)

type counterBucket struct {
    currentStart time.Time
    currentCount int
    previousCount int
}

type SlidingWindowCounter struct {
    mu      sync.Mutex
    buckets map[string]*counterBucket
    now     func() time.Time

    stopSweeper   context.CancelFunc
    sweeperDone   chan struct{}
    sweepInterval time.Duration
    retention     time.Duration
}

func NewSlidingWindowCounter(sweepInterval, retention time.Duration) *SlidingWindowCounter {
    ctx, cancel := context.WithCancel(context.Background())

    s := &SlidingWindowCounter{
        buckets:       make(map[string]*counterBucket),
        now:           time.Now,
        stopSweeper:   cancel,
        sweeperDone:   make(chan struct{}),
        sweepInterval: sweepInterval,
        retention:     retention,
    }
    go s.runSweeper(ctx)
    return s
}

func (s *SlidingWindowCounter) Allow(ctx context.Context, key string, limit int, window time.Duration) (Result, error) {
    s.mu.Lock()
    defer s.mu.Unlock()

    now := s.now()

    b, ok := s.buckets[key]
    if !ok {
        b = &counterBucket{currentStart: now}
        s.buckets[key] = b
    }

    // Roll the window forward if we've crossed into a new one.
    elapsed := now.Sub(b.currentStart)
    switch {
    case elapsed >= 2*window:
        // Two or more windows have passed with no activity — discard history.
        b.previousCount = 0
        b.currentCount = 0
        b.currentStart = now
        elapsed = 0
    case elapsed >= window:
        // One window has passed — current becomes previous.
        b.previousCount = b.currentCount
        b.currentCount = 0
        b.currentStart = b.currentStart.Add(window)
        elapsed = now.Sub(b.currentStart)
    }

    // Fraction of the current window elapsed.
    fraction := float64(elapsed) / float64(window)
    // Weighted estimate: portion of previous window still overlapping now + current.
    estimated := float64(b.previousCount)*(1.0-fraction) + float64(b.currentCount)

    resetAt := b.currentStart.Add(window)

    if int(estimated) >= limit {
        return Result{Allowed: false, Remaining: 0, ResetAt: resetAt}, nil
    }

    b.currentCount++
    remaining := limit - int(estimated) - 1
    if remaining < 0 {
        remaining = 0
    }
    return Result{Allowed: true, Remaining: remaining, ResetAt: resetAt}, nil
}

func (s *SlidingWindowCounter) runSweeper(ctx context.Context) {
    defer close(s.sweeperDone)

    ticker := time.NewTicker(s.sweepInterval)
    defer ticker.Stop()

    for {
        select {
        case <-ctx.Done():
            return
        case <-ticker.C:
            s.sweep()
        }
    }
}

func (s *SlidingWindowCounter) sweep() {
    s.mu.Lock()
    defer s.mu.Unlock()

    cutoff := s.now().Add(-s.retention)
    for key, b := range s.buckets {
        if b.currentStart.Before(cutoff) && b.currentCount == 0 && b.previousCount == 0 {
            delete(s.buckets, key)
        }
    }
}

func (s *SlidingWindowCounter) Close() error {
    s.stopSweeper()
    <-s.sweeperDone
    return nil
}