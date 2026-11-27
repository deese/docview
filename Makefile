# docview - build helpers (mirrors .github/workflows/release.yml)

WAILS_VERSION := v2.17.1
SRC_DIR       := src
FRONTEND_DIR  := $(SRC_DIR)/frontend
DIST_STAMP    := $(FRONTEND_DIR)/dist/index.html
FRONTEND_SRCS := $(shell find $(FRONTEND_DIR)/src $(FRONTEND_DIR)/index.html \
                   $(FRONTEND_DIR)/package.json $(FRONTEND_DIR)/vite.config.ts -type f 2>/dev/null)

.DEFAULT_GOAL := help
.PHONY: help deps wails-cli frontend check vet test fmt lint build dev ci clean

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

deps: ## Install frontend dependencies (npm ci)
	cd $(FRONTEND_DIR) && npm ci

wails-cli: ## Install the pinned Wails CLI
	go install github.com/wailsapp/wails/v2/cmd/wails@$(WAILS_VERSION)

# main.go embeds frontend/dist, so vet and test need it to exist
$(DIST_STAMP): $(FRONTEND_SRCS)
	cd $(FRONTEND_DIR) && npm run build

frontend: $(DIST_STAMP) ## Build the frontend (only if sources changed)

check: ## Type-check the frontend (svelte-check)
	cd $(FRONTEND_DIR) && npm run check

vet: $(DIST_STAMP) ## Run go vet
	cd $(SRC_DIR) && go vet ./...

test: $(DIST_STAMP) ## Run Go tests
	cd $(SRC_DIR) && go test ./...

fmt: ## Format Go code
	cd $(SRC_DIR) && go fmt ./...

lint: ## Run golangci-lint
	cd $(SRC_DIR) && golangci-lint run

build: ## Release build (same flags as CI) -> src/build/bin/docview.exe
	cd $(SRC_DIR) && wails build -s -clean -trimpath -ldflags "-s -w"

dev: ## Run the app in Wails live-dev mode
	cd $(SRC_DIR) && wails dev

ci: deps check vet test build ## Full pipeline as in the release workflow

clean: ## Remove build artifacts
	rm -rf $(FRONTEND_DIR)/dist $(SRC_DIR)/build/bin dist
