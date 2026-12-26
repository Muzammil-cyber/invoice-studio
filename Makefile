# Invoice Studio — developer tasks. Run `make help` for a list.
SHELL := /bin/sh
API := apps/api
BIN := $(API)/bin/invoice-studio
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
DEV_DATABASE_URL ?= postgres://invoice:invoice@127.0.0.1:5432/invoice_studio?sslmode=disable
LDFLAGS := -s -w -X invoice-studio/api/internal/httpapi.Version=$(VERSION)

.PHONY: db db-stop sqlc fonts e2e help setup dev dev-api dev-web gen gen-check test test-api test-web lint fmt typecheck build embed-web docker clean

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

db: ## Start PostgreSQL for development (127.0.0.1:5432)
	docker compose -f deploy/docker-compose.dev.yml up -d --wait

db-stop: ## Stop the development database (data is kept)
	docker compose -f deploy/docker-compose.dev.yml stop

dev: db ## Run the database, API (:8080) and web dev server (:5173)
	@$(MAKE) -j2 dev-api dev-web

dev-api: ## Run the API server
	cd $(API) && DATABASE_URL="$(DEV_DATABASE_URL)" TYPST_BIN=../../.tools/bin/typst FONT_DIR=../../fonts DATA_DIR=../../data go run ./cmd/invoice-studio serve

dev-web: ## Run the Vite dev server (proxies /api to :8080)
	pnpm dev:web

sqlc: ## Regenerate Go database code from db/queries/*.sql
	cd $(API) && go tool sqlc generate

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
