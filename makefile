WEB_DIR = ./web/default
API_DIR = .
BINARY ?= creative-server
DEV_WEB_DEFAULT_PORT ?= 5173

.PHONY: all build-web build-api start-api dev-api dev-web test

all: build-web build-api

build-web:
	@echo "Building web frontend..."
	@cd ./web && bun install --frozen-lockfile
	@cd $(WEB_DIR) && DISABLE_ESLINT_PLUGIN='true' VITE_REACT_APP_VERSION=$(cat ../../VERSION) bun run build

build-api:
	@echo "Building api server ($(BINARY))..."
	@cd $(API_DIR) && go build -o $(BINARY)

start-api:
	@echo "Starting api server from source..."
	@cd $(API_DIR) && go run main.go

dev-api: start-api

dev-web:
	@echo "Starting web dev server on http://localhost:$(DEV_WEB_DEFAULT_PORT)"
	@cd ./web && bun install --filter ./default
	@cd $(WEB_DIR) && bun run dev -- --host 0.0.0.0 --port $(DEV_WEB_DEFAULT_PORT)

test:
	@echo "Running backend tests..."
	@cd $(API_DIR) && go test -count=1 ./...
	@echo "Running frontend tests..."
	@cd $(WEB_DIR) && bun test
