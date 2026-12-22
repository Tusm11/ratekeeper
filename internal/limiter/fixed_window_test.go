package limiter

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Unit behaviour: first N requests allowed, (N+1)th denied, resets after window.
func TestFixedWindow_BasicAllowDeny(t *testing.T) {
	f := NewFixedWindow(1*time.Hour, 1*time.Hour) // sweeper won't interfere
	t.Cleanup(func() { _ = f.Close() })

	ctx := context.Background()
	limit := 3
	window := 1 * time.Second

	for i := 0; i < limit; i++ {
		res, err := f.Allow(ctx, "k", limit, window)
		if err != nil {
			t.Fatalf("request %d: unexpected err: %v", i+1, err)
		}
		if !res.Allowed {
			t.Fatalf("request %d: expected allowed, got denied", i+1)
		}
	}

	// One over — should deny.
	res, err := f.Allow(ctx, "k", limit, window)
	if err != nil {
		t.Fatalf("over-limit: unexpected err: %v", err)
	}
	if res.Allowed {
		t.Fatalf("over-limit: expected denied, got allowed")
	}
}

// Window boundary: after the window elapses, the counter resets.
// Uses the injectable clock to avoid real sleep.
func TestFixedWindow_WindowResets(t *testing.T) {
	f := NewFixedWindow(1*time.Hour, 1*time.Hour)
	t.Cleanup(func() { _ = f.Close() })

	base := time.Now()
	fake := base
	f.now = func() time.Time { return fake }

	ctx := context.Background()
	limit := 2
	window := 1 * time.Second

	// Spend the budget.
	_, _ = f.Allow(ctx, "k", limit, window)
	_, _ = f.Allow(ctx, "k", limit, window)

	// Denied right now.
	if res, _ := f.Allow(ctx, "k", limit, window); res.Allowed {
		t.Fatalf("expected denied before window expiry")
	}

	// Jump the clock past the window.
	fake = base.Add(2 * time.Second)

	if res, _ := f.Allow(ctx, "k", limit, window); !res.Allowed {
		t.Fatalf("expected allowed after window reset")
	}
}

// Concurrency: 100 parallel Allows against limit=50 must yield exactly 50 allowed.
// This is what proves the mutex is actually serializing the compound read-check-write.
// Run with `go test -race ./...` to additionally catch data races.
func TestFixedWindow_Concurrency(t *testing.T) {
	f := NewFixedWindow(1*time.Hour, 1*time.Hour)
	t.Cleanup(func() { _ = f.Close() })

	ctx := context.Background()
	const total = 100
	const limit = 50

	var allowed int64
	var wg sync.WaitGroup
	wg.Add(total)

	for i := 0; i < total; i++ {
		go func() {
			defer wg.Done()
			res, err := f.Allow(ctx, "same-key", limit, 10*time.Second)
			if err != nil {
				t.Errorf("unexpected err: %v", err)
				return
			}
			if res.Allowed {
				atomic.AddInt64(&allowed, 1)
			}
		}()
	}
	wg.Wait()

	if allowed != limit {
		t.Fatalf("expected exactly %d allowed, got %d", limit, allowed)
	}
}
