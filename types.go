package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/stianeikeland/go-rpio/v4"
	"github.com/yryz/ds18b20"
	"gopkg.in/yaml.v3"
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

// HardwareConfig represents the YAML configuration structure
type HardwareConfig struct {
	Server struct {
		Port int `yaml:"port"`
	} `yaml:"server"`
	GPIO struct {
		OzoneRelayPin int `yaml:"ozone_relay_pin"`
		PumpRelayPin  int `yaml:"pump_relay_pin"`
		LeakSensorPin int `yaml:"leak_sensor_pin"`
	} `yaml:"gpio"`
	Temperature struct {
		Sensors map[string]struct {
			Address           string  `yaml:"address"`
			CalibrationOffset float64 `yaml:"calibration_offset"`
		} `yaml:"sensors"`
	} `yaml:"temperature"`
	Ozone struct {
		RelayNormallyOpen bool `yaml:"relay_normally_open"`
	} `yaml:"ozone"`
	Pump struct {
		RelayNormallyOpen bool `yaml:"relay_normally_open"`
	} `yaml:"pump"`
	Leak struct {
		Locations []string `yaml:"locations"`
	} `yaml:"leak"`
}

// DeviceConfig holds configuration for a hardware device
type DeviceConfig struct {
	DriverType               string  `json:"driver_type"`
	SensorType               string  `json:"sensor_type"`
	Address                  string  `json:"address"`
	Name                     string  `json:"name"`
	Description              string  `json:"description"`
	NormallyOn               bool    `json:"normally_on,omitempty"`
	CalibrationOffsetCelsius float64 `json:"calibration_offset_celsius"`
}

// SensorConfig holds configuration for all hardware sensors
type SensorConfig struct {
	TemperatureSensors map[string]DeviceConfig
	LeakSensor         DeviceConfig
	OzoneDevice        DeviceConfig
	PumpDevice         DeviceConfig
}

// HardwareSensors implements Sensors interface for real hardware
type HardwareSensors struct {
	config     SensorConfig
	gpioAccess bool
}

// checkGPIOAccess safely checks if GPIO is accessible without causing segfaults
func checkGPIOAccess() bool {
	// Check if /dev/mem exists and is accessible
	if _, err := os.Stat("/dev/mem"); os.IsNotExist(err) {
		slog.Debug("GPIO not available: /dev/mem does not exist")
		return false
	}

	// Try to open /dev/mem with read access to test permissions
	fd, err := syscall.Open("/dev/mem", syscall.O_RDONLY, 0)
	if err != nil {
		slog.Debug("GPIO not accessible", "error", err)
		return false
	}
	syscall.Close(fd)

	slog.Debug("GPIO access available")
	return true
}

// loadHardwareConfig loads hardware configuration from YAML file
func loadHardwareConfig(configPath string) (HardwareConfig, error) {
	var config HardwareConfig

	slog.Debug("Loading hardware config", "path", configPath)

	data, err := os.ReadFile(configPath)
	if err != nil {
		slog.Debug("Failed to read config file", "path", configPath, "error", err)
		return config, fmt.Errorf("failed to read config file %s: %v", configPath, err)
	}

	slog.Debug("Config file loaded", "size", len(data))

	if err := yaml.Unmarshal(data, &config); err != nil {
		slog.Debug("Failed to parse YAML", "error", err)
		return config, fmt.Errorf("failed to parse YAML config: %v", err)
	}

	slog.Debug("Hardware config parsed", "port", config.Server.Port, "temp_sensors", len(config.Temperature.Sensors))

	return config, nil
}

// NewHardwareSensors creates a new HardwareSensors with configuration from YAML file
func NewHardwareSensors() (*HardwareSensors, HardwareConfig) {
	// Try to load config from file, fallback to defaults if not found
	hwConfig, err := loadHardwareConfig("hardware-config.yaml")
	if err != nil {
		slog.Warn("Failed to load hardware config, using defaults", "error", err)
		hwConfig = getDefaultHardwareConfig()
	}

	// Convert HardwareConfig to SensorConfig
	config := SensorConfig{
		TemperatureSensors: make(map[string]DeviceConfig),
		LeakSensor: DeviceConfig{
			DriverType:  "GPIO",
			SensorType:  "leak",
			Address:     fmt.Sprintf("%d", hwConfig.GPIO.LeakSensorPin),
			Name:        "Leak",
			Description: "Leak detection sensor",
		},
		OzoneDevice: DeviceConfig{
			DriverType:  "GPIO",
			SensorType:  "power",
			Address:     fmt.Sprintf("%d", hwConfig.GPIO.OzoneRelayPin),
			Name:        "Ozone",
			Description: "Ozone generator relay",
			NormallyOn:  !hwConfig.Ozone.RelayNormallyOpen,
		},
		PumpDevice: DeviceConfig{
			DriverType:  "GPIO",
			SensorType:  "power",
			Address:     fmt.Sprintf("%d", hwConfig.GPIO.PumpRelayPin),
			Name:        "Pump",
			Description: "Pump relay",
			NormallyOn:  !hwConfig.Pump.RelayNormallyOpen,
		},
	}

	// Convert temperature sensors
	slog.Debug("Converting temperature sensors", "count", len(hwConfig.Temperature.Sensors))
	for name, sensor := range hwConfig.Temperature.Sensors {
		slog.Debug("Adding temperature sensor", "name", name, "address", sensor.Address, "offset", sensor.CalibrationOffset)
		config.TemperatureSensors[name] = DeviceConfig{
			DriverType:               "DS18B20",
			SensorType:               "temperature",
			Address:                  sensor.Address,
			Name:                     name,
			Description:              fmt.Sprintf("%s temperature sensor", name),
			CalibrationOffsetCelsius: sensor.CalibrationOffset,
		}
	}

	slog.Debug("Final sensor config", "temp_sensor_count", len(config.TemperatureSensors))

	// Check GPIO access during initialization
	gpioAvailable := checkGPIOAccess()
	if !gpioAvailable {
		slog.Warn("GPIO access not available - hardware sensors will return errors")
	}

	return &HardwareSensors{
		config:     config,
		gpioAccess: gpioAvailable,
	}, hwConfig
}

// getDefaultHardwareConfig returns default hardware configuration
func getDefaultHardwareConfig() HardwareConfig {
	return HardwareConfig{
		Server: struct {
			Port int `yaml:"port"`
		}{
			Port: 8080,
		},
		GPIO: struct {
			OzoneRelayPin int `yaml:"ozone_relay_pin"`
			PumpRelayPin  int `yaml:"pump_relay_pin"`
			LeakSensorPin int `yaml:"leak_sensor_pin"`
		}{
			OzoneRelayPin: 24,
			PumpRelayPin:  22,
			LeakSensorPin: 17,
		},
		Temperature: struct {
			Sensors map[string]struct {
				Address           string  `yaml:"address"`
				CalibrationOffset float64 `yaml:"calibration_offset"`
			} `yaml:"sensors"`
		}{
			Sensors: map[string]struct {
				Address           string  `yaml:"address"`
				CalibrationOffset float64 `yaml:"calibration_offset"`
			}{
				"water": {
					Address:           "28-000000000000",
					CalibrationOffset: 0.0,
				},
				"room": {
					Address:           "28-111111111111",
					CalibrationOffset: 0.0,
				},
			},
		},
		Ozone: struct {
			RelayNormallyOpen bool `yaml:"relay_normally_open"`
		}{
			RelayNormallyOpen: true,
		},
		Pump: struct {
			RelayNormallyOpen bool `yaml:"relay_normally_open"`
		}{
			RelayNormallyOpen: true,
		},
		Leak: struct {
			Locations []string `yaml:"locations"`
		}{
			Locations: []string{"Pool Area", "Equipment Room"},
		},
	}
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

// readTemperatureSensor reads a single temperature sensor
func (h *HardwareSensors) readTemperatureSensor(device *DeviceConfig) (float64, error) {
	slog.Debug("Reading temperature sensor", "name", device.Name, "address", device.Address)

	t, err := ds18b20.Temperature(device.Address)
	if err != nil {
		slog.Error("Failed to read temperature sensor", "name", device.Name, "address", device.Address, "error", err)
		return 0, err
	}

	// Apply calibration offset
	t += device.CalibrationOffsetCelsius

	// Convert from Celsius to Fahrenheit
	tempF := (t * 9 / 5) + 32

	slog.Debug("Temperature reading", "name", device.Name, "celsius", t, "fahrenheit", tempF)
	return tempF, nil
}

// ReadTemperatures reads both water and room temperature sensors
func (h *HardwareSensors) ReadTemperatures() (float64, float64, error) {
	slog.Debug("Reading temperature sensors")

	// Log available temperature sensors
	slog.Debug("Available temperature sensors", "count", len(h.config.TemperatureSensors))
	for name, device := range h.config.TemperatureSensors {
		slog.Debug("Temperature sensor config", "name", name, "address", device.Address, "offset", device.CalibrationOffsetCelsius)
	}

	var waterTemp, roomTemp float64
	var waterErr, roomErr error

	// Read water temperature (try both "Water" and "water")
	if waterDevice, exists := h.config.TemperatureSensors["Water"]; exists {
		slog.Debug("Reading Water temperature sensor", "address", waterDevice.Address)
		waterTemp, waterErr = h.readTemperatureSensor(&waterDevice)
		if waterErr != nil {
			slog.Error("Water temperature sensor error", "error", waterErr, "address", waterDevice.Address)
		}
	} else if waterDevice, exists := h.config.TemperatureSensors["water"]; exists {
		slog.Debug("Reading water temperature sensor", "address", waterDevice.Address)
		waterTemp, waterErr = h.readTemperatureSensor(&waterDevice)
		if waterErr != nil {
			slog.Error("water temperature sensor error", "error", waterErr, "address", waterDevice.Address)
		}
	} else {
		slog.Warn("Water/water temperature sensor not found in config")
		waterErr = fmt.Errorf("water temperature sensor not configured")
	}

	// Read room temperature (try both "Room" and "room")
	if roomDevice, exists := h.config.TemperatureSensors["Room"]; exists {
		slog.Debug("Reading Room temperature sensor", "address", roomDevice.Address)
		roomTemp, roomErr = h.readTemperatureSensor(&roomDevice)
		if roomErr != nil {
			slog.Error("Room temperature sensor error", "error", roomErr, "address", roomDevice.Address)
		}
	} else if roomDevice, exists := h.config.TemperatureSensors["room"]; exists {
		slog.Debug("Reading room temperature sensor", "address", roomDevice.Address)
		roomTemp, roomErr = h.readTemperatureSensor(&roomDevice)
		if roomErr != nil {
			slog.Error("room temperature sensor error", "error", roomErr, "address", roomDevice.Address)
		}
	} else {
		slog.Warn("Room/room temperature sensor not found in config")
		roomErr = fmt.Errorf("room temperature sensor not configured")
	}

	// Return error if both sensors failed
	if waterErr != nil && roomErr != nil {
		return 0, 0, fmt.Errorf("both temperature sensors failed: water=%v, room=%v", waterErr, roomErr)
	}

	// Log individual sensor errors but don't fail completely if one sensor works
	if waterErr != nil {
		slog.Warn("Water temperature sensor failed", "error", waterErr)
	}
	if roomErr != nil {
		slog.Warn("Room temperature sensor failed", "error", roomErr)
	}

	return waterTemp, roomTemp, nil
}

func (h *HardwareSensors) ReadOzoneStatus() (bool, error) {
	slog.Debug("Reading ozone status")
	return h.isDeviceOn(&h.config.OzoneDevice)
}

func (h *HardwareSensors) ReadPumpPower() (bool, float64, float64, float64, error) {
	slog.Debug("Reading pump power status")

	// Check if pump is on via GPIO
	powerOn, err := h.isDeviceOn(&h.config.PumpDevice)
	if err != nil {
		return false, 0, 0, 0, fmt.Errorf("failed to read pump GPIO status: %v", err)
	}

	// TODO: Implement real power monitoring with current/voltage sensors
	// For now, simulate power readings when pump is on
	var current, voltage, power float64
	if powerOn {
		current = 5.2   // Simulated 5.2 amps
		voltage = 120.0 // Simulated 120V
		power = current * voltage
	}

	return powerOn, current, voltage, power, nil
}

func (h *HardwareSensors) ReadLeakSensor() (bool, string, error) {
	slog.Debug("Reading leak sensor")

	// Check GPIO access first to prevent segfaults
	if !h.gpioAccess {
		return false, "", fmt.Errorf("GPIO access not available")
	}

	// Recover from potential GPIO panics
	defer func() {
		if r := recover(); r != nil {
			slog.Error("GPIO panic recovered", "panic", r)
		}
	}()

	if err := rpio.Open(); err != nil {
		return false, "", fmt.Errorf("failed to open GPIO: %v", err)
	}
	defer rpio.Close()

	pinNumber, err := strconv.Atoi(h.config.LeakSensor.Address)
	if err != nil {
		return false, "", fmt.Errorf("invalid leak sensor pin address %s: %v", h.config.LeakSensor.Address, err)
	}

	pin := rpio.Pin(pinNumber)

	// Safely set pin mode
	defer func() {
		if r := recover(); r != nil {
			slog.Error("GPIO pin operation failed", "pin", pinNumber, "panic", r)
		}
	}()

	pin.Input()
	res := pin.Read()

	if res == 1 {
		return true, h.config.LeakSensor.Name, nil
	}

	return false, "", nil
}

func (h *HardwareSensors) TurnOzoneOn() error {
	slog.Debug("Turning ozone on")
	return h.turnDeviceOn(&h.config.OzoneDevice)
}

func (h *HardwareSensors) TurnOzoneOff() error {
	slog.Debug("Turning ozone off")
	return h.turnDeviceOff(&h.config.OzoneDevice)
}

func (h *HardwareSensors) TurnPumpOn() error {
	slog.Debug("Turning pump on")
	return h.turnDeviceOn(&h.config.PumpDevice)
}

func (h *HardwareSensors) TurnPumpOff() error {
	slog.Debug("Turning pump off")
	return h.turnDeviceOff(&h.config.PumpDevice)
}

// Helper methods for GPIO control

func (h *HardwareSensors) isDeviceOn(device *DeviceConfig) (bool, error) {
	slog.Debug("Checking if device is on", "name", device.Name, "address", device.Address)

	// Check GPIO access first to prevent segfaults
	if !h.gpioAccess {
		return false, fmt.Errorf("GPIO access not available")
	}

	// Recover from potential GPIO panics
	defer func() {
		if r := recover(); r != nil {
			slog.Error("GPIO panic in isDeviceOn", "device", device.Name, "panic", r)
		}
	}()

	if err := rpio.Open(); err != nil {
		return false, fmt.Errorf("failed to open GPIO: %v", err)
	}
	defer rpio.Close()

	pinNumber, err := strconv.Atoi(device.Address)
	if err != nil {
		return false, fmt.Errorf("invalid pin address %s: %v", device.Address, err)
	}

	pin := rpio.Pin(pinNumber)

	// Safely access GPIO pin
	defer func() {
		if r := recover(); r != nil {
			slog.Error("GPIO pin access failed", "device", device.Name, "pin", pinNumber, "panic", r)
		}
	}()

	pin.Input()
	res := pin.Read()

	var pinOnValue rpio.State = 1
	if device.NormallyOn {
		pinOnValue = 0
	}

	deviceOn := res == pinOnValue

	slog.Debug("isDeviceOn", "device", device.Name, "pin", pinNumber, "deviceOn", deviceOn)

	return deviceOn, nil
}

func (h *HardwareSensors) turnDeviceOn(device *DeviceConfig) error {
	slog.Debug("Turning device on", "name", device.Name)

	// Check GPIO access first to prevent segfaults
	if !h.gpioAccess {
		return fmt.Errorf("GPIO access not available")
	}

	// Recover from potential GPIO panics
	defer func() {
		if r := recover(); r != nil {
			slog.Error("GPIO panic in turnDeviceOn", "device", device.Name, "panic", r)
		}
	}()

	if err := rpio.Open(); err != nil {
		return fmt.Errorf("failed to open GPIO: %v", err)
	}
	defer rpio.Close()

	pinNumber, err := strconv.Atoi(device.Address)
	if err != nil {
		return fmt.Errorf("invalid pin address %s: %v", device.Address, err)
	}

	pin := rpio.Pin(pinNumber)

	// Safely access GPIO pin
	defer func() {
		if r := recover(); r != nil {
			slog.Error("GPIO device control failed", "device", device.Name, "pin", pinNumber, "panic", r)
		}
	}()

	pin.Output()

	// If the device is normally on, that means the pin is low when it is on
	if device.NormallyOn {
		pin.Low()
	} else {
		pin.High()
	}

	return nil
}

func (h *HardwareSensors) turnDeviceOff(device *DeviceConfig) error {
	slog.Debug("Turning device off", "name", device.Name)

	// Check GPIO access first to prevent segfaults
	if !h.gpioAccess {
		return fmt.Errorf("GPIO access not available")
	}

	// Recover from potential GPIO panics
	defer func() {
		if r := recover(); r != nil {
			slog.Error("GPIO panic in turnDeviceOff", "device", device.Name, "panic", r)
		}
	}()

	if err := rpio.Open(); err != nil {
		return fmt.Errorf("failed to open GPIO: %v", err)
	}
	defer rpio.Close()

	pinNumber, err := strconv.Atoi(device.Address)
	if err != nil {
		return fmt.Errorf("invalid pin address %s: %v", device.Address, err)
	}

	pin := rpio.Pin(pinNumber)

	// Safely access GPIO pin
	defer func() {
		if r := recover(); r != nil {
			slog.Error("GPIO device control failed", "device", device.Name, "pin", pinNumber, "panic", r)
		}
	}()

	pin.Output()

	// If the device is normally on, that means the pin is high when it is off
	if device.NormallyOn {
		pin.High()
	} else {
		pin.Low()
	}

	return nil
}
