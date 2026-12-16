# Common developer tasks. Run `make help` to list them.

BINARY  := bin/hero
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
# The release signing public key (docs/upgrade.md); empty for local builds.
RELEASE_KEY ?=
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.releaseKey=$(RELEASE_KEY)

.PHONY: help build test lint fmt check clean

help: ## Show this help
	@grep -E '^[a-z]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "} {printf "  %-8s %s\n", $$1, $$2}'

build: ## Build the hero binary into ./bin
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/hero

test: ## Run all tests with the race detector
	go test -race ./...

lint: ## Run vet and golangci-lint
	go vet ./...
	golangci-lint run

fmt: ## Format all Go code
	gofmt -w .

check: ## Everything CI runs: format check, lint, tests
	@test -z "$$(gofmt -l .)" || (echo "Run 'make fmt':"; gofmt -l .; exit 1)
	$(MAKE) lint
	$(MAKE) test

clean: ## Remove build output
	rm -rf bin dist
