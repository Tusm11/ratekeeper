package limiter

import (
	"context" // Import the "context" package for context management.
	"time" // Import the "time" package for time-related functionality.
)

type Result struct{
	Allowed bool // Indicates whether the request is allowed or not.
	Remianing int // Represents the remaining number of requests allowed in the current time window.
	ResetAfter time.Time // Represents the time after which the rate limit will reset.

}

type Limiter interface{
	Allow(ctx context.Context, key string, limit int, window time.Duration) (Result, error) // Allow checks if a request is allowed based on the rate limit for the given key. It returns a Result struct and an error if any.
	