# Plunger Monitor

A Golang-based hardware monitoring server for plunge pool systems. Provides real-time monitoring of temperature, ozone generation, pump control, and leak detection with WebSocket support for live updates.

## Features

- **Temperature Monitoring**: Track water and room temperature using DS18B20 sensors
- **Ozone Control**: Start/stop ozone generator with configurable duration and auto-shutoff
- **Pump Control**: Turn pump on/off with status monitoring
- **Leak Detection**: Digital leak sensor with location reporting
- **WebSocket API**: Real-time status updates pushed to connected clients
- **REST API**: Simple HTTP endpoints for status and control
- **Mock Mode**: Simulated sensors for development and testing without hardware
- **Graceful Shutdown**: Safe cleanup of resources and GPIO pins

## Requirements

### Hardware (Production)
- Raspberry Pi (tested on Pi 3/4)
- DS18B20 temperature sensors (1-Wire)
- GPIO-controlled relays for ozone and pump
- GPIO digital input for leak detection

### Software
- Go 1.21 or later
- Linux with GPIO support (for production)
- Make (optional, for convenience commands)

## Installation

### From Source

```bash
# Clone the repository
git clone <repository-url>
cd plunger-monitor

# Install dependencies
go mod download

# Build the binary
make build
# or
go build -o bin/plunger-monitor
```

### Cross-Compilation for Raspberry Pi

```bash
# For Raspberry Pi 3 (32-bit ARM)
make build-arm

# For Raspberry Pi 4 (64-bit ARM)
make build-arm64
```

## Usage

### Starting the Server

```bash
# Development mode with mock sensors
go run . -mock-sensors

# Production mode with hardware sensors
go run . -log-level=info

# With custom configuration
go run . -log-level=debug -log-file=monitor.log

# Run the built binary
./bin/plunger-monitor
```

### Command Line Options

| Flag | Default | Description |
|------|---------|-------------|
| `-log-level` | `info` | Logging level: debug, info, warn, error |
| `-log-file` | stderr | Log file path (use stderr for console output) |
| `-mock-sensors` | `false` | Use mock sensors instead of real hardware |

### Configuration

Hardware configuration is defined in `hardware-config.yaml`:

```yaml
# GPIO Pin Assignments
ozone_relay_pin: 23
pump_relay_pin: 24
leak_sensor_pin: 18

# Temperature Sensor IDs (1-Wire addresses)
temp_water_id: "28-000000000000"
temp_room_id: "28-111111111111"

# Calibration offsets (optional)
temp_water_offset: 0.0
temp_room_offset: 0.0

# Relay behavior
ozone_normally_open: true
pump_normally_open: true
```

## API Endpoints

### HTTP Endpoints

#### Status
```bash
# Get current status as JSON
GET /status

# Health check
GET /health
```

#### Ozone Control
```bash
# Start ozone generator for 30 minutes
POST /ozone/start?duration=30

# Stop ozone generator
POST /ozone/stop
```

#### Pump Control
```bash
# Turn pump on
POST /pump/on

# Turn pump off
POST /pump/off
```

### WebSocket

Connect to `/status/ws` for real-time status updates:

```javascript
const ws = new WebSocket('ws://localhost:8080/status/ws');
ws.onmessage = (event) => {
  const status = JSON.parse(event.data);
  console.log(status);
};
```

Status updates are sent every second. The server sends heartbeat pings every 30 seconds.

### Status Response Format

```json
{
  "temperature": {
    "water": 55.5,
    "room": 72.0,
    "lastUpdate": "2025-10-26T10:30:00Z"
  },
  "ozone": {
    "running": true,
    "startTime": "2025-10-26T10:00:00Z",
    "duration": 30,
    "remainingTime": 15.5
  },
  "pump": {
    "running": true,
    "lastUpdate": "2025-10-26T10:30:00Z"
  },
  "leak": {
    "detected": false,
    "location": "",
    "lastUpdate": "2025-10-26T10:30:00Z"
  }
}
```

## Development

### Make Commands

```bash
# Development
make dev          # Start development server
make test         # Run tests
make fmt          # Format code
make lint         # Lint code
make tidy         # Clean dependencies

# Building
make build        # Build for current platform
make build-prod   # Optimized production build
make build-arm    # Cross-compile for Raspberry Pi 3
make build-arm64  # Cross-compile for Raspberry Pi 4

# Operations
make run          # Build and run
make start        # Start server in background
make stop         # Stop background server
make health       # Check server health
make clean        # Remove build artifacts

# Setup
make install-tools # Install development tools
make help         # Show all targets
```

### Architecture

The server follows a concurrent monitoring pattern:

- **MonitorContext**: Manages monitoring goroutines and graceful shutdown
- **Sensors Interface**: Hardware abstraction layer (Mock vs Hardware)
- **SensorData**: Thread-safe in-memory storage for current readings
- **Monitoring Goroutines**: Separate goroutines for each sensor type with different update intervals:
  - Temperature: 5 seconds
  - Ozone: 2 seconds
  - Pump: 1 second
  - Leak: 1 second

### Testing with Mock Sensors

Mock sensors provide realistic simulated data:

```bash
# Run with mock sensors
go run . -mock-sensors -log-level=debug

# In another terminal, test the API
curl http://localhost:8080/status
curl -X POST http://localhost:8080/ozone/start?duration=5
```

## Hardware Setup

### GPIO Pin Assignments (Default)

| Function | GPIO Pin | Type |
|----------|----------|------|
| Ozone Relay | 23 | Output |
| Pump Relay | 24 | Output |
| Leak Sensor | 18 | Input |

### Temperature Sensors

DS18B20 sensors use the 1-Wire protocol. On Raspberry Pi:

1. Enable 1-Wire interface in `/boot/config.txt`:
   ```
   dtoverlay=w1-gpio
   ```

2. Reboot and verify sensors appear in `/sys/bus/w1/devices/`

3. Update `hardware-config.yaml` with your sensor addresses

### Relay Wiring

Connect GPIO pins to relay modules. Configure normally-open vs normally-closed behavior in the config file.

### Safety Features

- Ozone generator automatically turns OFF on:
  - Server startup
  - Server shutdown/crash
  - Duration expiration
  - Manual stop command

## Troubleshooting

### GPIO Permission Errors

On Linux, you may need to add your user to the `gpio` group:

```bash
sudo usermod -a -G gpio $USER
# Log out and back in
```

### Temperature Sensors Not Found

1. Verify 1-Wire is enabled: `ls /sys/bus/w1/devices/`
2. Check sensor addresses match your config
3. Try reading sensor directly: `cat /sys/bus/w1/devices/28-*/w1_slave`

### Port Already in Use

```bash
# Find and kill the process using port 8080
lsof -ti:8080 | xargs kill
# or
make stop
```

## Production Deployment

### Systemd Service

Create `/etc/systemd/system/plunger-monitor.service`:

```ini
[Unit]
Description=Plunger Monitor Service
After=network.target

[Service]
Type=simple
User=pi
WorkingDirectory=/home/pi/plunger-monitor
ExecStart=/home/pi/plunger-monitor/bin/plunger-monitor -log-file=/var/log/plunger-monitor.log
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
```

Enable and start:

```bash
sudo systemctl enable plunger-monitor
sudo systemctl start plunger-monitor
sudo systemctl status plunger-monitor
```

## License

[Add your license here]

## Contributing

[Add contribution guidelines here]
