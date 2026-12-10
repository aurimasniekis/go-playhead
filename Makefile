SHELL := /bin/bash
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
GO ?= go
PNPM ?= pnpm
BIN := bin/playhead
GOLANGCI := $(GO) run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0

.PHONY: all web web-deps build build-go run test test-go test-web race lint golint vet typecheck check \
	gen gen-api gen-web gen-config e2e e2e-install docker site site-dev site-check site-shots

all: build

web-deps:
	cd web && $(PNPM) install --frozen-lockfile

web: web-deps
	cd web && $(PNPM) run build

build: web
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/playhead

# Go-only build using whatever UI is already in internal/webui/dist.
build-go:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/playhead

run: build-go
	$(BIN) serve

vet:
	$(GO) vet ./...

test-go:
	$(GO) test ./...

race:
	$(GO) test -race -count=1 ./...

golint:
	$(GOLANGCI) run ./...

typecheck:
	cd web && $(PNPM) run typecheck

lint: golint
	cd web && $(PNPM) run lint
	@test -z "$$(gofmt -l ./cmd ./internal ./migrations)" || (echo "gofmt needed:"; gofmt -l ./cmd ./internal ./migrations; exit 1)

test-web:
	cd web && $(PNPM) run test

test: test-go test-web

check: vet lint race typecheck test-web
	cd web && $(PNPM) run build

# Regenerate committed artefacts derived from code.
gen: gen-config gen-api gen-web

gen-config:
	$(GO) test ./internal/config -run TestExamplesInSync -update

gen-api:
	$(GO) run -ldflags "-X main.version=dev" ./cmd/playhead openapi > api/openapi.yaml

gen-web:
	cd web && $(PNPM) run gen:api

e2e-install:
	cd web && $(PNPM) exec playwright install chromium

e2e: build
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/fakespotify ./cmd/fakespotify
	cd web && $(PNPM) exec playwright test

docker:
	docker build -f deploy/Dockerfile -t ghcr.io/aurimasniekis/playhead:dev .

# The documentation website (site/, VitePress). It is built from docs/, README.md, CHANGELOG.md and
# api/openapi.yaml; the build fails on a dead link or a missing screenshot. Output: site/.vitepress/dist.
site:
	cd site && $(PNPM) install --frozen-lockfile && $(PNPM) run build

site-dev:
	cd site && $(PNPM) install --frozen-lockfile && $(PNPM) run dev

# The screenshot references alone, without a build.
site-check:
	cd site && $(PNPM) run check:shots

# Retake the screenshots in site/public/screenshots from the real web UI on the fake Spotify (needs bin/playhead,
# the web dependencies and Playwright's Chromium: make build web-deps e2e-install).
site-shots:
	node site/scripts/take-shots.mjs
