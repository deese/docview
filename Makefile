# docview - build helpers (mirrors .github/workflows/release.yml)

WAILS_VERSION := v3.1.0
SRC_DIR       := src
FRONTEND_DIR  := $(SRC_DIR)/frontend
DIST_STAMP    := $(FRONTEND_DIR)/dist/index.html
SYSO          := $(SRC_DIR)/wails_windows_amd64.syso
WIN_ASSETS    := $(SRC_DIR)/build/windows
BUILD_FLAGS   := -tags production -trimpath -ldflags "-s -w -H windowsgui"
TDV_FLAGS     := -trimpath -ldflags "-s -w"
EXE           := $(if $(filter Windows_NT,$(OS)),.exe,)
FRONTEND_SRCS := $(shell find $(FRONTEND_DIR)/src $(FRONTEND_DIR)/index.html \
                   $(FRONTEND_DIR)/package.json $(FRONTEND_DIR)/vite.config.ts -type f 2>/dev/null)

.DEFAULT_GOAL := help
.PHONY: help deps wails-cli bindings frontend check vet test fmt lint syso build tdv tdv-linux ci clean

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

deps: ## Install frontend dependencies (npm ci)
	cd $(FRONTEND_DIR) && npm ci

wails-cli: ## Install the pinned Wails v3 CLI (wails3)
	go install github.com/wailsapp/wails/v3/cmd/wails3@$(WAILS_VERSION)

bindings: ## Regenerate the frontend bindings after changing bound Go methods
	cd $(SRC_DIR) && wails3 generate bindings -ts -d frontend/bindings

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

$(SYSO): $(WIN_ASSETS)/icon.ico $(WIN_ASSETS)/wails.exe.manifest $(WIN_ASSETS)/info.json
	cd $(SRC_DIR) && wails3 generate syso -arch amd64 -icon build/windows/icon.ico \
		-manifest build/windows/wails.exe.manifest -info build/windows/info.json -out wails_windows_amd64.syso

syso: $(SYSO) ## Generate the Windows icon, manifest and version resource

build: $(DIST_STAMP) $(SYSO) ## Release build (same flags as CI) -> src/build/bin/docview.exe
	cd $(SRC_DIR) && go build $(BUILD_FLAGS) -o build/bin/docview.exe .

tdv: ## Build the terminal interface for this OS -> src/build/bin/tdv
	cd $(SRC_DIR) && CGO_ENABLED=0 go build $(TDV_FLAGS) -o build/bin/tdv$(EXE) ./cmd/tdv

tdv-linux: ## Cross-compile the terminal interface for Linux amd64 -> src/build/bin/tdv-linux-amd64
	cd $(SRC_DIR) && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build $(TDV_FLAGS) -o build/bin/tdv-linux-amd64 ./cmd/tdv

ci: deps check vet test build ## Full pipeline as in the release workflow

clean: ## Remove build artifacts
	rm -rf $(FRONTEND_DIR)/dist $(SRC_DIR)/build/bin $(SYSO) dist
