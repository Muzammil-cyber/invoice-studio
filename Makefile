# Invoice Studio — developer tasks. Run `make help` for a list.
SHELL := /bin/sh
API := apps/api
BIN := $(API)/bin/invoice-studio
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X invoice-studio/api/internal/httpapi.Version=$(VERSION)

.PHONY: fonts e2e help setup dev dev-api dev-web gen gen-check test test-api test-web lint fmt typecheck build embed-web docker clean

help: ## Show this help
	@awk 'BEGIN {FS = ":.*##"} /^[a-zA-Z_-]+:.*##/ {printf "  \033[1m%-12s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

setup: ## Install the pinned Typst binary, fonts and JS dependencies
	scripts/fetch-typst.sh
	scripts/fetch-fonts.sh
	pnpm install
	pnpm --filter web exec playwright install --only-shell chromium
	cd $(API) && go mod download

fonts: ## Download any missing fonts listed in fonts/fonts.lock
	scripts/fetch-fonts.sh

dev: ## Run the API (:8080) and the web dev server (:5173) together
	@$(MAKE) -j2 dev-api dev-web

dev-api: ## Run the API server
	cd $(API) && TYPST_BIN=../../.tools/bin/typst FONT_DIR=../../fonts DATA_DIR=../../data go run ./cmd/invoice-studio serve

dev-web: ## Run the Vite dev server (proxies /api to :8080)
	pnpm dev:web

gen: ## Regenerate the TypeScript API client from the Go API
	pnpm gen:api

gen-check: gen ## Fail if the generated client is out of date
	git diff --exit-code -- packages/api-client || (echo "Generated API client is stale: run 'make gen' and commit." && exit 1)

test: test-api test-web ## Run all tests

test-api:
	cd $(API) && go test ./...

test-web:
	pnpm test

e2e: build ## Build the binary, then run browser tests in Playwright's Chromium
	pnpm e2e

lint: ## Lint Go and TypeScript
	cd $(API) && go vet ./...
	pnpm lint

fmt: ## Format Go and TypeScript
	cd $(API) && gofmt -w .
	pnpm format

typecheck: ## Typecheck TypeScript
	pnpm typecheck

embed-web: ## Build the web app and copy it into the Go binary's embed folder
	pnpm build:web
	find $(API)/internal/webui/dist -mindepth 1 ! -name README.md -delete
	cp -R apps/web/dist/. $(API)/internal/webui/dist/

build: embed-web ## Build the single binary (web app embedded) into apps/api/bin
	cd $(API) && CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/invoice-studio ./cmd/invoice-studio
	@echo "built $(BIN) ($(VERSION))"

docker: ## Build the Docker image
	docker build -f deploy/Dockerfile --build-arg VERSION=$(VERSION) -t invoice-studio:$(VERSION) -t invoice-studio:latest .

clean: ## Remove build output
	rm -rf $(API)/bin apps/web/dist .out
	find $(API)/internal/webui/dist -mindepth 1 ! -name README.md -delete
