package main

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// NewMonitorContext creates a new monitoring context
func NewMonitorContext() *MonitorContext {
	ctx, cancel := context.WithCancel(context.Background())
	
	// Initialize sensor data with safe defaults
	sensorData := &SensorData{
		LastUpdated: time.Now(),
		Ozone: OzoneData{
			Running:     false, // Explicitly ensure ozone starts as OFF
			SecondsLeft: 0,
		},
	}
	
	return &MonitorContext{
		ctx:            ctx,
		cancel:         cancel,
		wg:             &sync.WaitGroup{},
		sensorData:     sensorData,
		startTime:      time.Now(),
		ozoneControlCh: make(chan OzoneCommand, 10),
		pumpControlCh:  make(chan PumpCommand, 10),
	}
}

// Start begins all monitoring goroutines
func (mc *MonitorContext) Start(sensors Sensors) {
	slog.Info("Starting monitor routines...")
	
	// Start temperature monitoring
	mc.wg.Add(1)
	go mc.monitorTemperatures(sensors)
	
	// Start ozone monitoring
	mc.wg.Add(1)
	go mc.monitorOzone(sensors)
	
	// Start pump power monitoring
	mc.wg.Add(1)
	go mc.monitorPumpPower(sensors)
	
	// Start leak monitoring
	mc.wg.Add(1)
	go mc.monitorLeaks(sensors)
	
	slog.Info("Monitor routines started")
}

// Stop gracefully shuts down monitoring and ensures ozone is OFF
func (mc *MonitorContext) Stop(sensors Sensors) {
	slog.Info("Stopping monitor routines...")
	
	// Ensure ozone is turned OFF before shutdown
	mc.sensorData.RLock()
	ozoneRunning := mc.sensorData.Ozone.Running
	mc.sensorData.RUnlock()
	
	if ozoneRunning {
		slog.Info("Ensuring ozone is OFF before shutdown...")
		if err := sensors.TurnOzoneOff(); err != nil {
			slog.Error("Failed to turn ozone OFF during shutdown", "error", err)
		} else {
			slog.Info("Ozone confirmed OFF during shutdown")
		}
	}
	
	mc.cancel()
	mc.wg.Wait()
	close(mc.ozoneControlCh)
	close(mc.pumpControlCh)
	slog.Info("Monitor routines stopped")
}

// GetCurrentState returns a copy of the current sensor data
func (mc *MonitorContext) GetCurrentState() SystemStatus {
	mc.sensorData.RLock()
	defer mc.sensorData.RUnlock()
	
	uptime := time.Since(mc.startTime).String()
	
	return SystemStatus{
		Temperature: mc.sensorData.Temperature,
		Ozone:       mc.sensorData.Ozone,
		Pump:        mc.sensorData.Pump,
		Leak:        mc.sensorData.Leak,
		LastUpdated: mc.sensorData.LastUpdated,
		Uptime:      uptime,
	}
}

// ControlOzone sends ozone control commands
func (mc *MonitorContext) ControlOzone(command OzoneCommand) {
	select {
	case mc.ozoneControlCh <- command:
	default:
		slog.Warn("Ozone control channel is full, dropping command")
	}
}

// ControlPump sends pump control commands
func (mc *MonitorContext) ControlPump(command PumpCommand) {
	select {
	case mc.pumpControlCh <- command:
	default:
		slog.Warn("Pump control channel is full, dropping command")
	}
}

func (mc *MonitorContext) monitorTemperatures(sensors Sensors) {
	defer mc.wg.Done()
	
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	
	slog.Info("Temperature monitoring started")
	
	for {
		select {
		case <-mc.ctx.Done():
			slog.Info("Temperature monitoring stopped")
			return
		case <-ticker.C:
			waterTemp, roomTemp, err := sensors.ReadTemperatures()
			
			mc.sensorData.Lock()
			mc.sensorData.Temperature = TemperatureData{
				WaterTemp: waterTemp,
				RoomTemp:  roomTemp,
				Timestamp: time.Now(),
			}
			if err != nil {
				mc.sensorData.Temperature.Error = err.Error()
				slog.Error("Temperature read error", "error", err)
			} else {
				mc.sensorData.Temperature.Error = ""
			}
			mc.sensorData.LastUpdated = time.Now()
			mc.sensorData.Unlock()
		}
	}
}

func (mc *MonitorContext) monitorOzone(sensors Sensors) {
	defer mc.wg.Done()
	
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	
	var ozoneStartTime time.Time
	var ozoneDuration int
	var ozoneRunning bool
	
	// Ensure ozone is OFF at system startup
	slog.Info("Ensuring ozone is OFF at startup...")
	if err := sensors.TurnOzoneOff(); err != nil {
		slog.Warn("Failed to turn ozone OFF at startup", "error", err)
		mc.sensorData.Lock()
		mc.sensorData.Ozone.Error = "Failed to ensure ozone OFF at startup: " + err.Error()
		mc.sensorData.Unlock()
	} else {
		slog.Info("Ozone confirmed OFF at startup")
	}
	
	slog.Info("Ozone monitoring started")
	
	for {
		select {
		case <-mc.ctx.Done():
			slog.Info("Ozone monitoring stopped")
			return
		case command := <-mc.ozoneControlCh:
			switch command.Action {
			case "start":
				if !ozoneRunning {
					err := sensors.TurnOzoneOn()
					if err != nil {
						slog.Error("Failed to turn ozone on", "error", err)
						mc.sensorData.Lock()
						mc.sensorData.Ozone.Error = err.Error()
						mc.sensorData.Unlock()
					} else {
						ozoneRunning = true
						ozoneStartTime = time.Now()
						ozoneDuration = command.Duration
						slog.Info("Ozone started", "duration_minutes", command.Duration)
					}
				}
			case "stop":
				if ozoneRunning {
					err := sensors.TurnOzoneOff()
					if err != nil {
						slog.Error("Failed to turn ozone off", "error", err)
						mc.sensorData.Lock()
						mc.sensorData.Ozone.Error = err.Error()
						mc.sensorData.Unlock()
					} else {
						ozoneRunning = false
						slog.Info("Ozone stopped")
					}
				}
			}
		case <-ticker.C:
			// Check if ozone should auto-stop
			if ozoneRunning && time.Since(ozoneStartTime) >= time.Duration(ozoneDuration)*time.Minute {
				err := sensors.TurnOzoneOff()
				if err != nil {
					slog.Error("Failed to auto-stop ozone", "error", err)
				} else {
					ozoneRunning = false
					slog.Info("Ozone auto-stopped after duration")
				}
			}
			
			// Update ozone state
			var secondsLeft float64
			if ozoneRunning {
				elapsed := time.Since(ozoneStartTime)
				duration := time.Duration(ozoneDuration) * time.Minute
				secondsLeft = (duration - elapsed).Seconds()
				if secondsLeft < 0 {
					secondsLeft = 0
				}
			}
			
			mc.sensorData.Lock()
			mc.sensorData.Ozone = OzoneData{
				Running:     ozoneRunning,
				StartTime:   ozoneStartTime,
				Duration:    ozoneDuration,
				SecondsLeft: secondsLeft,
			}
			mc.sensorData.LastUpdated = time.Now()
			mc.sensorData.Unlock()
		}
	}
}

func (mc *MonitorContext) monitorPumpPower(sensors Sensors) {
	defer mc.wg.Done()
	
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	
	slog.Info("Pump power monitoring started")
	
	for {
		select {
		case <-mc.ctx.Done():
			slog.Info("Pump power monitoring stopped")
			return
		case command := <-mc.pumpControlCh:
			switch command.Action {
			case "on":
				err := sensors.TurnPumpOn()
				if err != nil {
					slog.Error("Failed to turn pump on", "error", err)
					mc.sensorData.Lock()
					mc.sensorData.Pump.Error = err.Error()
					mc.sensorData.Unlock()
				} else {
					slog.Info("Pump turned on")
				}
			case "off":
				err := sensors.TurnPumpOff()
				if err != nil {
					slog.Error("Failed to turn pump off", "error", err)
					mc.sensorData.Lock()
					mc.sensorData.Pump.Error = err.Error()
					mc.sensorData.Unlock()
				} else {
					slog.Info("Pump turned off")
				}
			}
		case <-ticker.C:
			powerOn, current, voltage, power, err := sensors.ReadPumpPower()
			
			mc.sensorData.Lock()
			mc.sensorData.Pump = PumpData{
				PowerOn:   powerOn,
				Current:   current,
				Voltage:   voltage,
				Power:     power,
				Timestamp: time.Now(),
			}
			if err != nil {
				mc.sensorData.Pump.Error = err.Error()
				slog.Error("Pump power read error", "error", err)
			} else {
				mc.sensorData.Pump.Error = ""
			}
			mc.sensorData.LastUpdated = time.Now()
			mc.sensorData.Unlock()
		}
	}
}

func (mc *MonitorContext) monitorLeaks(sensors Sensors) {
	defer mc.wg.Done()
	
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	
	slog.Info("Leak monitoring started")
	
	for {
		select {
		case <-mc.ctx.Done():
			slog.Info("Leak monitoring stopped")
			return
		case <-ticker.C:
			detected, location, err := sensors.ReadLeakSensor()
			
			mc.sensorData.Lock()
			mc.sensorData.Leak = LeakData{
				Detected:  detected,
				Location:  location,
				Timestamp: time.Now(),
			}
			if err != nil {
				mc.sensorData.Leak.Error = err.Error()
				slog.Error("Leak sensor read error", "error", err)
			} else {
				mc.sensorData.Leak.Error = ""
			}
			mc.sensorData.LastUpdated = time.Now()
			mc.sensorData.Unlock()
			
			// Log leak detection/clearing
			if detected {
				slog.Warn("LEAK DETECTED", "location", location)
			}
		}
	}
}