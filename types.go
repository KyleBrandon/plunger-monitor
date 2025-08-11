package main

import (
	"context"
	"sync"
	"time"
)

// SensorData holds the current state of all sensors in memory
type SensorData struct {
	sync.RWMutex
	Temperature TemperatureData `json:"temperature"`
	Ozone       OzoneData       `json:"ozone"`
	Pump        PumpData        `json:"pump"`
	Leak        LeakData        `json:"leak"`
	LastUpdated time.Time       `json:"last_updated"`
}

type TemperatureData struct {
	WaterTemp float64   `json:"water_temp"`
	RoomTemp  float64   `json:"room_temp"`
	Timestamp time.Time `json:"timestamp"`
	Error     string    `json:"error,omitempty"`
}

type OzoneData struct {
	Running     bool      `json:"running"`
	StartTime   time.Time `json:"start_time,omitempty"`
	Duration    int       `json:"duration_minutes"`
	SecondsLeft float64   `json:"seconds_left"`
	Error       string    `json:"error,omitempty"`
}

type PumpData struct {
	PowerOn   bool      `json:"power_on"`
	Current   float64   `json:"current_amps"`
	Voltage   float64   `json:"voltage"`
	Power     float64   `json:"power_watts"`
	Timestamp time.Time `json:"timestamp"`
	Error     string    `json:"error,omitempty"`
}

type LeakData struct {
	Detected  bool      `json:"detected"`
	Location  string    `json:"location,omitempty"`
	Timestamp time.Time `json:"timestamp"`
	Error     string    `json:"error,omitempty"`
}

// SystemStatus is the complete status sent via WebSocket
type SystemStatus struct {
	Temperature TemperatureData `json:"temperature"`
	Ozone       OzoneData       `json:"ozone"`
	Pump        PumpData        `json:"pump"`
	Leak        LeakData        `json:"leak"`
	LastUpdated time.Time       `json:"last_updated"`
	Uptime      string          `json:"uptime"`
}

// MonitorContext manages the monitoring goroutines
type MonitorContext struct {
	ctx        context.Context
	cancel     context.CancelFunc
	wg         *sync.WaitGroup
	sensorData *SensorData
	startTime  time.Time

	// Channels for controlling monitoring
	ozoneControlCh chan OzoneCommand
	pumpControlCh  chan PumpCommand
}

type OzoneCommand struct {
	Action   string // "start" or "stop"
	Duration int    // minutes for start command
}

type PumpCommand struct {
	Action string // "on" or "off"
}

// Sensors interface for hardware abstraction
type Sensors interface {
	ReadTemperatures() (waterTemp, roomTemp float64, err error)
	ReadOzoneStatus() (running bool, err error)
	ReadPumpPower() (powerOn bool, current, voltage, power float64, err error)
	ReadLeakSensor() (detected bool, location string, err error)
	TurnOzoneOn() error
	TurnOzoneOff() error
	TurnPumpOn() error
	TurnPumpOff() error
}

// MockSensors implements Sensors interface for testing
type MockSensors struct{}

func (m *MockSensors) ReadTemperatures() (float64, float64, error) {
	// Simulate temperature readings
	waterTemp := 55.0 + float64(time.Now().UnixNano()%10000)/1000.0 // 55-65°F range
	roomTemp := 70.0 + float64(time.Now().UnixNano()%5000)/1000.0   // 70-75°F range
	return waterTemp, roomTemp, nil
}

func (m *MockSensors) ReadOzoneStatus() (bool, error) {
	// Simulate ozone status
	return false, nil
}

func (m *MockSensors) ReadPumpPower() (bool, float64, float64, float64, error) {
	// Simulate pump power readings
	powerOn := time.Now().Unix()%60 < 30 // on for 30s, off for 30s
	current := 5.2
	voltage := 120.0
	power := current * voltage
	return powerOn, current, voltage, power, nil
}

func (m *MockSensors) ReadLeakSensor() (bool, string, error) {
	// Simulate no leak detected
	return false, "", nil
}

func (m *MockSensors) TurnOzoneOn() error {
	return nil
}

func (m *MockSensors) TurnOzoneOff() error {
	return nil
}

func (m *MockSensors) TurnPumpOn() error {
	return nil
}

func (m *MockSensors) TurnPumpOff() error {
	return nil
}