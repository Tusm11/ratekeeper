package main // This is the main package for the server application.

import (
	"encoding/json"
	"log"
	"net/http"
	"context"
	"errors" // Import necessary packages for HTTP handling, logging, context management, error handling, OS signal handling, and time management.
	"os" // Import the "os" package for operating system functionality.
	"os/signal" // Import the "os/signal" package for handling OS signals.
	"syscall" // Import the "syscall" package for low-level system call functionality.
	"time" // Import the "time" package for time-related functionality.
)
func main() {
	mux:=http.NewServeMux() // Create a new HTTP request multiplexer (router).
	mux.HandleFunc("GET /healthz", func (w http.ResponseWriter, r *http.Request){
		w.Header().Set("Content-Type", "application/json") // Set the response content type to JSON.
		json.NewEncoder(w).Encode(map[string]string{"status":"ok"})
	})
	import (
    // ... existing imports
    "github.com/Tusm11/ratekeeper/internal/config"
    "github.com/Tusm11/ratekeeper/internal/limiter"
)

func main() {
    port := config.StringEnv("PORT", "8080")

    limCfg := limiter.Config{
        Algorithm:     config.StringEnv("ALGO", "fixed_window"),
        SweepInterval: config.DurationEnv("SWEEP_INTERVAL", 1*time.Minute),
        Retention:     config.DurationEnv("RETENTION", 10*time.Minute),
    }

    lim, closeLim, err := limiter.New(limCfg)
    if err != nil {
        log.Fatalf("limiter init: %v", err)
    }
    defer closeLim()

    log.Printf("algorithm=%s sweep=%s retention=%s", limCfg.Algorithm, limCfg.SweepInterval, limCfg.Retention)

    // ... rest of main (mux, server, shutdown) stays unchanged
}
	server := &http.Server{
		Addr: ":8080", // Set the server address to listen on port 8080. // '&http.Server' is a struct that represents an HTTP server in Go. It contains various fields that can be configured to customize the behavior of the server.
		Handler: mux, // Assign the request multiplexer as the handler for incoming requests.
		ReadheadTimeout: 5 * time.Second, // Set the read timeout for incoming requests to 5 seconds.
	}
	//starting the server in a goroutine so that it doesn't block the graceful shutdown handling below
	serverErr:= make(chan error, 1) // Create a channel to receive server errors.
	go func(){
		log.Println("Starting server on port 8080") // Log a message indicating that the server is starting.
		if err:= server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) { // Start the server and check for errors. If the error is not related to server closure, send it to the serverErr channel.
			serverErr<- err // Send the error to the serverErr channel.
		}
	}()

	//wait for shutddown signal or server error
	shutdown := make(chan os.Signal, 1) // Create a channel to receive OS signals for graceful shutdown.
	signal.Notify(shutdown, syscall.SIGINT, syscall.SIGTERM)

	select{
		case err:= <- serverErr: // Wait for a server error.
			log.Fatalf("Server error: %v", err) // Log the server error and exit the program.
	case sig:=<- shutdown: // Wait for a shutdown signal.
		log.Printf("Received signal %v, shutting down gracefully...", sig) // Log the received shutdown signal.
	}

	//give in-flight requests(in-flight requests are requests that are currently being processed by the server) upto 10 secs to finish
	defer cancel() // Ensure that the context is canceled when the function exits.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second) // Create a context with a timeout of 10 seconds for graceful shutdown.
	if err:=server.Shutdown(ctx); err!=nil{ // Attempt to gracefully shut down the server using the context.
		log.Fatalf("Server shutdown failed: %v", err) // Log any errors that occur during shutdown and exit the program.
	}else{
		log.Println("Server shutdown gracefully") // Log a message indicating that the server has shut down gracefully.
	}
}