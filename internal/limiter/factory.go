package limiter

import (
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Config holds algorithm-independent settings. Algorithm-specific knobs
// live inside each implementation's constructor for now.
type Config struct {
	Algorithm     string
	SweepInterval time.Duration
	Retention     time.Duration

	// Redis-backed algorithms require these.
	RedisClient    *redis.Client
	RedisKeyPrefix string
	RedisTTL       time.Duration
}

// New returns a Limiter chosen by cfg.Algorithm, plus a close function
// that must be called on shutdown.
func New(cfg Config) (Limiter, func() error, error) {
	switch cfg.Algorithm {
	case "", "fixed_window":
		f := NewFixedWindow(cfg.SweepInterval, cfg.Retention)
		return f, f.Close, nil
	case "sliding_window_log":
		s := NewSlidingWindowLog(cfg.SweepInterval, cfg.Retention)
		return s, s.Close, nil
	case "sliding_window_counter":
		s := NewSlidingWindowCounter(cfg.SweepInterval, cfg.Retention)
		return s, s.Close, nil
	case "token_bucket":
		t := NewTokenBucket(cfg.SweepInterval, cfg.Retention)
		return t, t.Close, nil
	case "redis_token_bucket":
		if cfg.RedisClient == nil {
			return nil, nil, fmt.Errorf("redis_token_bucket requires REDIS_URL to be set")
		}
		r := NewRedisTokenBucket(cfg.RedisClient, cfg.RedisKeyPrefix, cfg.RedisTTL)
		return r, r.Close, nil
	default:
		return nil, nil, fmt.Errorf("unknown algorithm: %q", cfg.Algorithm)
	}
}
