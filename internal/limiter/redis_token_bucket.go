package limiter

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

//go:embed redis_token_bucket.lua
var redisTokenBucketScript string

type RedisTokenBucket struct {
	client    *redis.Client
	script    *redis.Script
	keyPrefix string
	ttl       time.Duration
}

func NewRedisTokenBucket(client *redis.Client, keyPrefix string, ttl time.Duration) *RedisTokenBucket {
	return &RedisTokenBucket{
		client:    client,
		script:    redis.NewScript(redisTokenBucketScript),
		keyPrefix: keyPrefix,
		ttl:       ttl,
	}
}

func (r *RedisTokenBucket) Allow(ctx context.Context, key string, limit int, window time.Duration) (Result, error) {
	fullKey := r.keyPrefix + ":" + key
	capacity := float64(limit)
	refillPerSec := capacity / window.Seconds()
	nowMs := time.Now().UnixMilli()
	ttlMs := r.ttl.Milliseconds()

	raw, err := r.script.Run(ctx, r.client,
		[]string{fullKey},
		capacity, refillPerSec, nowMs, ttlMs,
	).Result()
	if err != nil {
		return Result{}, fmt.Errorf("redis script: %w", err)
	}

	arr, ok := raw.([]interface{})
	if !ok || len(arr) != 3 {
		return Result{}, fmt.Errorf("unexpected script result: %v", raw)
	}

	allowed, _ := arr[0].(int64)
	remaining, _ := arr[1].(int64)
	resetAtMs, _ := arr[2].(int64)

	return Result{
		Allowed:   allowed == 1,
		Remaining: int(remaining),
		ResetAt:   time.UnixMilli(resetAtMs),
	}, nil
}

// Close is a no-op — the Redis client is owned and closed by main.
func (r *RedisTokenBucket) Close() error { return nil }
