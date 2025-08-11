package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

// StatusHandler handles WebSocket connections for status updates
type StatusHandler struct {
	monitor *MonitorContext
}

// NewStatusHandler creates a new status handler
func NewStatusHandler(monitor *MonitorContext) *StatusHandler {
	return &StatusHandler{
		monitor: monitor,
	}
}

// RegisterRoutes registers HTTP handlers
func (h *StatusHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/status/ws", h.handleStatusWS)
	mux.HandleFunc("/ozone/start", h.handleOzoneStart)
	mux.HandleFunc("/ozone/stop", h.handleOzoneStop)
	mux.HandleFunc("/pump/on", h.handlePumpOn)
	mux.HandleFunc("/pump/off", h.handlePumpOff)
	mux.HandleFunc("/status", h.handleStatus)
}

// handleStatusWS handles WebSocket connections for real-time status updates
func (h *StatusHandler) handleStatusWS(w http.ResponseWriter, r *http.Request) {
	slog.Info("New WebSocket connection")
	
	opts := &websocket.AcceptOptions{
		OriginPatterns: []string{"*"}, // Allow all origins for development
	}
	
	c, err := websocket.Accept(w, r, opts)
	if err != nil {
		slog.Error("WebSocket accept error", "error", err)
		return
	}
	defer c.Close(websocket.StatusInternalError, "Unexpected connection close")
	
	ctx := c.CloseRead(r.Context())
	h.streamStatus(ctx, c)
}

// handleOzoneStart handles HTTP requests to start ozone generator
func (h *StatusHandler) handleOzoneStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	
	// Parse duration from request
	duration := 30 // default 30 minutes
	if d := r.URL.Query().Get("duration"); d != "" {
		// Parse duration from query parameter
		if parsed, err := time.ParseDuration(d + "m"); err == nil {
			duration = int(parsed.Minutes())
		}
	}
	
	h.monitor.ControlOzone(OzoneCommand{
		Action:   "start",
		Duration: duration,
	})
	
	slog.Info("Ozone start requested", "duration_minutes", duration)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":   "ok",
		"message":  "ozone start requested",
		"duration": duration,
	})
}

// handleOzoneStop handles HTTP requests to stop ozone generator
func (h *StatusHandler) handleOzoneStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	
	h.monitor.ControlOzone(OzoneCommand{
		Action: "stop",
	})
	
	slog.Info("Ozone stop requested")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "ok",
		"message": "ozone stop requested",
	})
}

// handlePumpOn handles HTTP requests to turn pump on
func (h *StatusHandler) handlePumpOn(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	
	h.monitor.ControlPump(PumpCommand{
		Action: "on",
	})
	
	slog.Info("Pump on requested")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "ok",
		"message": "pump on requested",
	})
}

// handlePumpOff handles HTTP requests to turn pump off
func (h *StatusHandler) handlePumpOff(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	
	h.monitor.ControlPump(PumpCommand{
		Action: "off",
	})
	
	slog.Info("Pump off requested")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "ok",
		"message": "pump off requested",
	})
}

// handleStatus handles HTTP requests for current status (JSON API)
func (h *StatusHandler) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	
	status := h.monitor.GetCurrentState()
	
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*") // Allow CORS for development
	
	if err := json.NewEncoder(w).Encode(status); err != nil {
		slog.Error("Error encoding status response", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
}

// streamStatus continuously sends status updates via WebSocket
func (h *StatusHandler) streamStatus(ctx context.Context, c *websocket.Conn) {
	slog.Debug("Starting status stream")
	defer slog.Debug("Status stream ended")
	
	ticker := time.NewTicker(1 * time.Second)
	heartbeatTicker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	defer heartbeatTicker.Stop()
	
	for {
		select {
		case <-ctx.Done():
			slog.Info("WebSocket client disconnected")
			c.Close(websocket.StatusNormalClosure, "Connection closed")
			return
			
		case <-ticker.C:
			status := h.monitor.GetCurrentState()
			
			if err := c.Write(ctx, websocket.MessageText, encodeJSON(status)); err != nil {
				slog.Error("Error writing status to WebSocket", "error", err)
				c.Close(websocket.StatusInternalError, "Error writing status")
				return
			}
			
		case <-heartbeatTicker.C:
			if err := c.Ping(ctx); err != nil {
				slog.Error("Error sending ping", "error", err)
				c.Close(websocket.StatusInternalError, "Error sending ping")
				return
			}
		}
	}
}

// encodeJSON is a helper to encode objects to JSON bytes
func encodeJSON(v interface{}) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		slog.Error("Error marshaling JSON", "error", err)
		return []byte("{\"error\":\"json_encoding_error\"}")
	}
	return data
}