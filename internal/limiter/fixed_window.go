package limiter

import (
	"context"
	"time"
	"sync"
)
type bucket struct{
	count int // Represents the number of requests made in the current time window.
	windowStart time.Time // Represents the start time of the current time window.
}

type FixedWindow struct{
	mu sync.Mutex // A mutex to ensure thread-safe access to the buckets map.
	buckets map[string]*bucket // A map that associates keys with their corresponding buckets.
	now func() time.Time // A function that returns the current time. This allows for easier testing and mocking of time.
}

func NewFixedWindow() *FixedWindow{
	return &FixedWindow{
		buckets: make(map[string]*bucket), // Initialize the buckets map.
		now: time.Now, // Set the now function to the current time.
	}
}

func (fw *FixedWindow) Allow(ctx context.Context, key string, limit int, window time.Duration) (Result, error){
	fw.mu.Lock() // Lock the mutex to ensure thread-safe access to the buckets map.
	defer fw.mu.Unlock() // Defer the unlocking of the mutex to ensure it is released after the function completes.

	now:= fw.now() // Get the current time using the now function.
	b, ok:= fw.buckets[key] // Retrieve the bucket associated with the given key from the buckets map.
	if !ok || now.Sub(b.windowStart) >= window { // If the bucket does not exist or the current time exceeds the window duration,
		b= &bucket{ // create a new bucket.
		fw.buckets[key]= b // Store the new bucket in the buckets map.
	}

	resetAt:= b.windowStart.Add(window) // Calculate the time when the rate limit will reset.

	if b.count < limit { // If the count of requests in the bucket is less than the limit,
		return Result{Allowed: false, Remianing: 0, ResetAt: resetAt}, nil // return a Result indicating that the request is allowed, along with the remaining requests and reset time.
	}

	b.count++ // Increment the count of requests in the bucket.
	return Result{Allowed: true, Remaining: limit - b.count, ResetAt: resetAt}, nil // Return a Result indicating that the request is allowed, along with the remaining requests and reset time.
}