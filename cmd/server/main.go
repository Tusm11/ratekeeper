package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Tusm11/ratekeeper/internal/config"
	"github.com/Tusm11/ratekeeper/internal/limiter"
	"github.com/Tusm11/ratekeeper/internal/store"
)

type checkRequest struct {
	Key    string `json:"key"`
	Limit  int    `json:"limit"`
	Window string `json:"window"` // e.g. "1s", "1m", "1h"
}

type checkResponse struct {
	Allowed   bool      `json:"allowed"`
	Remaining int       `json:"remaining"`
	ResetAt   time.Time `json:"reset_at"`
}

func main() {
	// ---- config ----
	port := config.StringEnv("PORT", "8080")
	redisURL := config.StringEnv("REDIS_URL", "")
	redisKeyPrefix := config.StringEnv("REDIS_KEY_PREFIX", "ratekeeper:tb")
	redisTTL := config.DurationEnv("REDIS_TTL", 1*time.Hour)

	// ---- redis (optional) ----
	var redisClient *redis.Client
	if redisURL != "" {
		initCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		c, closeRedis, err := store.NewRedis(initCtx, redisURL)
		cancel()
		if err != nil {
			log.Fatalf("redis init: %v", err)
		}
		defer closeRedis()
		redisClient = c
		log.Printf("connected to redis at %s", redisURL)
	}

	// ---- limiter ----
	limCfg := limiter.Config{
		Algorithm:      config.StringEnv("ALGO", "fixed_window"),
		SweepInterval:  config.DurationEnv("SWEEP_INTERVAL", 1*time.Minute),
		Retention:      config.DurationEnv("RETENTION", 10*time.Minute),
		RedisClient:    redisClient,
		RedisKeyPrefix: redisKeyPrefix,
		RedisTTL:       redisTTL,
	}

	lim, closeLim, err := limiter.New(limCfg)
	if err != nil {
		log.Fatalf("limiter init: %v", err)
	}
	defer closeLim()

	log.Printf("algorithm=%s sweep=%s retention=%s",
		limCfg.Algorithm, limCfg.SweepInterval, limCfg.Retention)

	// ---- routes ----
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if redisClient != nil {
			pingCtx, cancel := context.WithTimeout(r.Context(), 300*time.Millisecond)
			defer cancel()
			if err := redisClient.Ping(pingCtx).Err(); err != nil {
				http.Error(w, "redis unreachable", http.StatusServiceUnavailable)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ready"})
	})

	mux.HandleFunc("POST /v1/check", func(w http.ResponseWriter, r *http.Request) {
		var req checkRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if req.Key == "" || req.Limit <= 0 || req.Window == "" {
			http.Error(w, "key, limit, window required", http.StatusBadRequest)
			return
		}

		window, err := time.ParseDuration(req.Window)
		if err != nil {
			http.Error(w, "invalid window duration", http.StatusBadRequest)
			return
		}

		res, err := lim.Allow(r.Context(), req.Key, req.Limit, window)
		if err != nil {
			log.Printf("limiter error: %v", err)
			http.Error(w, "limiter error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if !res.Allowed {
			w.WriteHeader(http.StatusTooManyRequests)
		}
		json.NewEncoder(w).Encode(checkResponse{
			Allowed:   res.Allowed,
			Remaining: res.Remaining,
			ResetAt:   res.ResetAt,
		})
	})

	// ---- server ----
	server := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		log.Printf("listening on :%s", port)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-serverErr:
		log.Fatalf("server failed: %v", err)
	case sig := <-shutdown:
		log.Printf("received %s, shutting down", sig)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	} else {
		log.Println("shutdown complete")
	}
}
