package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func setupLogging(level, file string) {
	// Parse log level
	var slogLevel slog.Level
	switch level {
	case "debug":
		slogLevel = slog.LevelDebug
	case "info":
		slogLevel = slog.LevelInfo
	case "warn":
		slogLevel = slog.LevelWarn
	case "error":
		slogLevel = slog.LevelError
	default:
		slogLevel = slog.LevelInfo
	}
	
	// Configure output destination
	var output *os.File = os.Stderr // default to stderr
	if file != "" {
		var err error
		output, err = os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to open log file %s: %v\nFalling back to stderr\n", file, err)
			output = os.Stderr
		}
	}
	
	// Create slog handler with options
	opts := &slog.HandlerOptions{
		Level: slogLevel,
	}
	
	handler := slog.NewTextHandler(output, opts)
	logger := slog.New(handler)
	slog.SetDefault(logger)
}

func main() {
	// Command line flags
	var logLevel = flag.String("log-level", "info", "Log level (debug, info, warn, error)")
	var logFile = flag.String("log-file", "", "Log file path (default: stderr)")
	flag.Parse()
	
	// Configure structured logging
	setupLogging(*logLevel, *logFile)
	
	slog.Info("Starting Plunger Monitor Server...")
	
	// Create monitor context
	monitor := NewMonitorContext()
	
	// Create mock sensors (replace with real hardware sensors in production)
	sensors := &MockSensors{}
	
	// Start monitoring routines
	monitor.Start(sensors)
	defer monitor.Stop(sensors)
	
	// Create status handler
	statusHandler := NewStatusHandler(monitor)
	
	// Setup HTTP routes
	mux := http.NewServeMux()
	statusHandler.RegisterRoutes(mux)
	
	// Add a simple health check endpoint
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, `{"status":"healthy","uptime":"%s"}`, time.Since(monitor.startTime).String())
	})
	
	// Add basic index page with API documentation
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<!DOCTYPE html>
<html>
<head>
    <title>Plunger Monitor</title>
</head>
<body>
    <h1>Plunger Monitor Server</h1>
    <h2>Available Endpoints:</h2>
    <ul>
        <li><a href="/health">GET /health</a> - Health check</li>
        <li><a href="/status">GET /status</a> - Current status (JSON)</li>
        <li>POST /ozone/start?duration=30 - Start ozone generator</li>
        <li>POST /ozone/stop - Stop ozone generator</li>
        <li>WS /status/ws - Real-time status updates</li>
    </ul>
    <h2>Real-time Status:</h2>
    <pre id="status">Connecting...</pre>
    
    <script>
        const ws = new WebSocket('ws://localhost:8080/status/ws');
        const statusEl = document.getElementById('status');
        
        ws.onmessage = function(event) {
            const status = JSON.parse(event.data);
            statusEl.textContent = JSON.stringify(status, null, 2);
        };
        
        ws.onopen = function() {
            statusEl.textContent = 'Connected to WebSocket';
        };
        
        ws.onerror = function(error) {
            statusEl.textContent = 'WebSocket error: ' + error;
        };
        
        ws.onclose = function() {
            statusEl.textContent = 'WebSocket connection closed';
        };
    </script>
</body>
</html>`)
	})
	
	// Create HTTP server
	server := &http.Server{
		Addr:         ":8080",
		Handler:      mux,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}
	
	// Start server in a goroutine
	serverErr := make(chan error, 1)
	go func() {
		slog.Info("Server starting", "addr", server.Addr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serverErr <- err
		}
	}()
	
	// Wait for interrupt signal or server error
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	
	select {
	case <-quit:
		slog.Info("Received shutdown signal")
	case err := <-serverErr:
		slog.Error("Server failed to start", "error", err)
		return // This will trigger the defer and ensure safe shutdown
	}
	
	slog.Info("Shutting down server...")
	
	// Create shutdown context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	
	// Shutdown HTTP server
	if err := server.Shutdown(ctx); err != nil {
		slog.Error("Server forced to shutdown", "error", err)
		os.Exit(1)
	}
	
	slog.Info("Server exited")
}