package limiter

import (
    "context"
    "sync"
    "time"
)

// slidingBucket holds the timestamps of recent allowed requests for one key.
// Timestamps are kept oldest-first; evictions happen from the front.
type slidingBucket struct {
    timestamps []time.Time
}

type SlidingWindowLog struct {
    mu      sync.Mutex
    buckets map[string]*slidingBucket
    now     func() time.Time

    stopSweeper   context.CancelFunc
    sweeperDone   chan struct{}
    sweepInterval time.Duration
    retention     time.Duration
}

func NewSlidingWindowLog(sweepInterval, retention time.Duration) *SlidingWindowLog {
    ctx, cancel := context.WithCancel(context.Background())

    s := &SlidingWindowLog{
        buckets:       make(map[string]*slidingBucket),
        now:           time.Now,
        stopSweeper:   cancel,
        sweeperDone:   make(chan struct{}),
        sweepInterval: sweepInterval,
        retention:     retention,
    }
    go s.runSweeper(ctx)
    return s
}

func (s *SlidingWindowLog) Allow(ctx context.Context, key string, limit int, window time.Duration) (Result, error) {
    s.mu.Lock()
    defer s.mu.Unlock()

    now := s.now()
    cutoff := now.Add(-window)

    b, ok := s.buckets[key]
    if !ok {
        b = &slidingBucket{}
        s.buckets[key] = b
    }

    // Drop timestamps older than the current window.
    i := 0
    for i < len(b.timestamps) && b.timestamps[i].Before(cutoff) {
        i++
    }
    if i > 0 {
        b.timestamps = b.timestamps[i:]
    }

    if len(b.timestamps) >= limit {
        // Oldest surviving timestamp dictates when a slot frees up.
        resetAt := b.timestamps[0].Add(window)
        return Result{Allowed: false, Remaining: 0, ResetAt: resetAt}, nil
    }

    b.timestamps = append(b.timestamps, now)
    return Result{
        Allowed:   true,
        Remaining: limit - len(b.timestamps),
        ResetAt:   now.Add(window),
    }, nil
}

func (s *SlidingWindowLog) runSweeper(ctx context.Context) {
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

func (s *SlidingWindowLog) sweep() {
    s.mu.Lock()
    defer s.mu.Unlock()

    cutoff := s.now().Add(-s.retention)
    for key, b := range s.buckets {
        // Drop old timestamps inside the bucket first.
        i := 0
        for i < len(b.timestamps) && b.timestamps[i].Before(cutoff) {
            i++
        }
        if i > 0 {
            b.timestamps = b.timestamps[i:]
        }
        // If the bucket is now empty, evict the key entirely.
        if len(b.timestamps) == 0 {
            delete(s.buckets, key)
        }
    }
}

func (s *SlidingWindowLog) Close() error {
    s.stopSweeper()
    <-s.sweeperDone
    return nil
}