# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

This is the plunger-monitor project - a Golang server that provides hardware monitoring capabilities for a plunge pool system. It monitors temperature, ozone, pump power, and leaks, maintaining state in memory and providing real-time updates via WebSocket connections.

## Development Commands

### Basic Commands
- `make dev` or `go run .` - Start the development server on port 8080
- `make build` - Build the server binary to ./bin/plunger-monitor
- `make test` - Run all tests
- `make run` - Build and run the binary
- `make clean` - Remove build artifacts

### Command Line Options
- `-log-level` - Set log level: debug, info, warn, error (default: info)
- `-log-file` - Set log file path (default: stderr)
- `-mock-sensors` - Use mock sensors instead of real hardware (default: false)

Examples:
- `go run . -log-level=debug` - Run with debug logging to stderr
- `go run . -log-file=monitor.log -log-level=warn` - Log warnings+ to file
- `go run . -mock-sensors` - Run with mock sensors for testing
- `go run . -mock-sensors=false` - Run with hardware sensors for production

### Development Tools
- `make fmt` - Format code with go fmt
- `make lint` - Lint code (requires golangci-lint)
- `make tidy` - Clean up dependencies with go mod tidy
- `make deps` - Download dependencies

### Production Builds
- `make build-prod` - Build optimized binary for production
- `make build-arm` - Build for Raspberry Pi (ARM)
- `make build-arm64` - Build for Raspberry Pi 4 (ARM64)

### Server Management
- `make start` - Start server in background
- `make stop` - Stop background server
- `make health` - Check server health via HTTP endpoint

### Development Setup
- `make install-tools` - Install development tools (golangci-lint)
- `make help` - Show all available make targets

## Architecture & Structure

### Core Components

- **main.go** - HTTP server setup, graceful shutdown, and routing
- **monitor.go** - Core monitoring logic with goroutines for each sensor type
- **status.go** - WebSocket handler and HTTP API endpoints
- **types.go** - Data structures and interfaces

### Monitoring System

The server follows the pattern from the original plunger-server:
- **MonitorContext** - Manages monitoring goroutines and in-memory state
- **Sensors interface** - Hardware abstraction layer
- **SensorData** - Thread-safe in-memory storage for current sensor readings

### Sensor Implementations
- **MockSensors** - Simulated sensors for development and testing
- **HardwareSensors** - Full hardware sensor implementation for Raspberry Pi

The HardwareSensors implementation provides:
- **Temperature**: DS18B20 sensors via 1-Wire protocol with calibration offsets
- **Ozone Control**: GPIO relay control (pin 23) with normally-open/closed support
- **Pump Control**: GPIO relay/contactor control (pin 24) with status reading
- **Power Monitoring**: GPIO-based pump status + simulated power readings
- **Leak Detection**: GPIO digital input (pin 18) with location reporting

### Hardware Configuration
Default GPIO pin assignments (configurable in NewHardwareSensors):
- **Ozone Relay**: GPIO pin 23
- **Pump Relay**: GPIO pin 24  
- **Leak Sensor**: GPIO pin 18
- **Temperature Sensors**: DS18B20 addresses 28-000000000000 (Water), 28-111111111111 (Room)

### Monitoring Goroutines

Each sensor type has its own goroutine with different update frequencies:
- **Temperature**: 5-second intervals (water & room temp)
- **Ozone**: 2-second intervals with command processing for start/stop
- **Pump Power**: 1-second intervals (current, voltage, power)  
- **Leak Detection**: 1-second intervals with immediate alerting

### API Endpoints

- `GET /` - Simple web interface with real-time status display
- `GET /health` - Health check endpoint
- `GET /status` - Current status as JSON
- `POST /ozone/start?duration=30` - Start ozone generator
- `POST /ozone/stop` - Stop ozone generator
- `POST /pump/on` - Turn pump on
- `POST /pump/off` - Turn pump off
- `WS /status/ws` - WebSocket for real-time status updates

## Important Notes

- All sensor data is stored in memory only (no database persistence)
- **Hardware sensors by default** - use `-mock-sensors` flag for testing
- MockSensors provide realistic simulated data for development
- HardwareSensors provide full Raspberry Pi GPIO/1-Wire integration
- Hardware mode will show GPIO errors on non-Raspberry Pi systems (expected behavior)
- WebSocket sends updates every second with 30-second heartbeat pings
- Ozone generator has auto-stop functionality based on duration
- Server includes graceful shutdown with 30-second timeout
- Uses structured logging (slog) with configurable levels and output
- Ozone is automatically turned OFF at startup and shutdown for safety