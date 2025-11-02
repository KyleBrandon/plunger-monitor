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
	var useMockSensors = flag.Bool("mock-sensors", false, "Use mock sensors instead of real hardware")
	flag.Parse()

	// Configure structured logging
	setupLogging(*logLevel, *logFile)

	slog.Info("Starting Plunger Monitor Server...")

	// Create monitor context
	monitor := NewMonitorContext()

	// Load configuration (regardless of sensor type)
	hwConfig, err := loadHardwareConfig("./hardware-config.yaml")
	if err != nil {
		slog.Warn("Failed to load hardware config, using defaults", "error", err)
		hwConfig = getDefaultHardwareConfig()
	}

	// Create sensors based on command line flag
	var sensors Sensors
	if *useMockSensors {
		sensors = &MockSensors{}
		slog.Info("Using mock sensors for testing")
	} else {
		hwSensors, _ := NewHardwareSensors()
		sensors = hwSensors
		slog.Info("Using hardware sensors for production")
	}

	config := hwConfig

	// Initialize sensors (opens GPIO once)
	if err := sensors.Init(); err != nil {
		slog.Error("Failed to initialize sensors", "error", err)
		os.Exit(1)
	}
	defer sensors.Close()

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
    <style>
        body { font-family: Arial, sans-serif; max-width: 1200px; margin: 0 auto; padding: 20px; }
        .controls { display: flex; gap: 20px; margin: 20px 0; }
        .control-group { border: 1px solid #ccc; padding: 15px; border-radius: 5px; }
        button { padding: 8px 16px; margin: 5px; border: none; border-radius: 3px; cursor: pointer; }
        .start { background-color: #4CAF50; color: white; }
        .stop { background-color: #f44336; color: white; }
        .on { background-color: #2196F3; color: white; }
        .off { background-color: #FF9800; color: white; }
        #status { background: #f5f5f5; padding: 15px; border-radius: 5px; max-height: 400px; overflow-y: auto; }
        .endpoint { margin: 5px 0; }
        .method { font-weight: bold; color: #2196F3; }
    </style>
</head>
<body>
    <h1>Plunger Monitor Server</h1>
    
    <div class="controls">
        <div class="control-group">
            <h3>Ozone Control</h3>
            <button class="start" onclick="controlOzone('start', 30)">Start Ozone (30 min)</button>
            <button class="start" onclick="controlOzone('start', 60)">Start Ozone (60 min)</button>
            <button class="stop" onclick="controlOzone('stop')">Stop Ozone</button>
        </div>
        
        <div class="control-group">
            <h3>Pump Control</h3>
            <button class="on" onclick="controlPump('on')">Turn Pump ON</button>
            <button class="off" onclick="controlPump('off')">Turn Pump OFF</button>
        </div>
    </div>

    <h2>API Endpoints:</h2>
    <div class="endpoint"><span class="method">GET</span> <a href="/health">/health</a> - Health check</div>
    <div class="endpoint"><span class="method">GET</span> <a href="/status">/status</a> - Current status (JSON)</div>
    <div class="endpoint"><span class="method">POST</span> /ozone/start?duration=30 - Start ozone generator</div>
    <div class="endpoint"><span class="method">POST</span> /ozone/stop - Stop ozone generator</div>
    <div class="endpoint"><span class="method">POST</span> /pump/on - Turn pump on</div>
    <div class="endpoint"><span class="method">POST</span> /pump/off - Turn pump off</div>
    <div class="endpoint"><span class="method">WS</span> /status/ws - WebSocket for real-time status updates</div>

    <h2>Real-time Status:</h2>
    <pre id="status">Connecting...</pre>
    
    <script>
        const ws = new WebSocket('ws://localhost:' + window.location.port + '/status/ws');
        const statusEl = document.getElementById('status');
        
        ws.onmessage = function(event) {
            const status = JSON.parse(event.data);
            statusEl.textContent = JSON.stringify(status, null, 2);
        };
        
        ws.onopen = function() {
            statusEl.textContent = 'Connected to WebSocket - waiting for data...';
        };
        
        ws.onerror = function(error) {
            statusEl.textContent = 'WebSocket error: ' + error;
        };
        
        ws.onclose = function() {
            statusEl.textContent = 'WebSocket connection closed';
        };
        
        // Control functions
        async function controlOzone(action, duration = null) {
            try {
                let url = '/ozone/' + action;
                if (action === 'start' && duration) {
                    url += '?duration=' + duration;
                }
                
                const response = await fetch(url, { method: 'POST' });
                const result = await response.json();
                
                if (response.ok) {
                    console.log('Ozone command sent:', result.message);
                } else {
                    console.error('Ozone command failed:', result);
                }
            } catch (error) {
                console.error('Error sending ozone command:', error);
            }
        }
        
        async function controlPump(action) {
            try {
                const response = await fetch('/pump/' + action, { method: 'POST' });
                const result = await response.json();
                
                if (response.ok) {
                    console.log('Pump command sent:', result.message);
                } else {
                    console.error('Pump command failed:', result);
                }
            } catch (error) {
                console.error('Error sending pump command:', error);
            }
        }
    </script>
</body>
</html>`)
	})

	// Create HTTP server with configured port
	serverAddr := fmt.Sprintf(":%d", config.Server.Port)
	server := &http.Server{
		Addr:         serverAddr,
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

