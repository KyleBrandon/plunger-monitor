.PHONY: build test run clean dev lint fmt tidy deps health

# Build variables
BINARY_NAME=plunger-monitor
BUILD_DIR=./bin
MAIN_FILE=.

# Default target
all: build

# Build the binary
build:
	@echo "Building $(BINARY_NAME)..."
	@mkdir -p $(BUILD_DIR)
	@go build -o $(BUILD_DIR)/$(BINARY_NAME) $(MAIN_FILE)
	@echo "Build complete: $(BUILD_DIR)/$(BINARY_NAME)"

# Run tests
test:
	@echo "Running tests..."
	@go test ./...

# Run the application from source
dev:
	@echo "Running in development mode..."
	@go run $(MAIN_FILE)

# Run the built binary
run: build
	@echo "Running $(BINARY_NAME)..."
	@$(BUILD_DIR)/$(BINARY_NAME)

# Clean build artifacts
clean:
	@echo "Cleaning build artifacts..."
	@rm -rf $(BUILD_DIR)
	@go clean

# Format code
fmt:
	@echo "Formatting code..."
	@go fmt ./...

# Lint code (requires golangci-lint)
lint:
	@echo "Linting code..."
	@golangci-lint run

# Tidy dependencies
tidy:
	@echo "Tidying dependencies..."
	@go mod tidy

# Download dependencies
deps:
	@echo "Downloading dependencies..."
	@go mod download

# Health check the running server
health:
	@echo "Checking server health..."
	@curl -s http://localhost:8080/health | jq .

# Install development tools
install-tools:
	@echo "Installing development tools..."
	@go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest

# Build for production (with optimizations)
build-prod:
	@echo "Building for production..."
	@mkdir -p $(BUILD_DIR)
	@CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -ldflags '-s -w' -o $(BUILD_DIR)/$(BINARY_NAME) $(MAIN_FILE)
	@echo "Production build complete: $(BUILD_DIR)/$(BINARY_NAME)"

# Build for Raspberry Pi (ARM)
build-arm:
	@echo "Building for ARM (Raspberry Pi)..."
	@mkdir -p $(BUILD_DIR)
	@GOOS=linux GOARCH=arm GOARM=7 go build -o $(BUILD_DIR)/$(BINARY_NAME)-arm $(MAIN_FILE)
	@echo "ARM build complete: $(BUILD_DIR)/$(BINARY_NAME)-arm"

# Build for ARM64 (Raspberry Pi 4)
build-arm64:
	@echo "Building for ARM64 (Raspberry Pi 4)..."
	@mkdir -p $(BUILD_DIR)
	@GOOS=linux GOARCH=arm64 go build -o $(BUILD_DIR)/$(BINARY_NAME)-arm64 $(MAIN_FILE)
	@echo "ARM64 build complete: $(BUILD_DIR)/$(BINARY_NAME)-arm64"

# Start server in background and show status
start:
	@echo "Starting server in background..."
	@nohup $(BUILD_DIR)/$(BINARY_NAME) > server.log 2>&1 &
	@echo "Server started. Check server.log for output."
	@sleep 2
	@make health

# Stop the background server
stop:
	@echo "Stopping server..."
	@pkill -f $(BINARY_NAME) || echo "Server not running"

# Show help
help:
	@echo "Available targets:"
	@echo "  build       - Build the binary"
	@echo "  build-prod  - Build optimized binary for production"
	@echo "  build-arm   - Build for Raspberry Pi (ARM)"
	@echo "  build-arm64 - Build for Raspberry Pi 4 (ARM64)"
	@echo "  test        - Run tests"
	@echo "  dev         - Run in development mode"
	@echo "  run         - Build and run the binary"
	@echo "  start       - Start server in background"
	@echo "  stop        - Stop background server"
	@echo "  clean       - Clean build artifacts"
	@echo "  fmt         - Format code"
	@echo "  lint        - Lint code (requires golangci-lint)"
	@echo "  tidy        - Tidy dependencies"
	@echo "  deps        - Download dependencies"
	@echo "  health      - Check server health"
	@echo "  install-tools - Install development tools"
	@echo "  help        - Show this help"