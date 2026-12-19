# nforename Makefile — canonical build, test, and lint wrappers.

.PHONY: help build run quick test test-fast clean lint lint-md fmt vet check release

VERSION=$(shell tr -d '[:space:]' < VERSION)
BINARY=bin/nforename
MAIN_PKG=./cmd/nforename
LDFLAGS=-s -w -X main.version=$(VERSION)
BUILD_FLAGS=-trimpath

.DEFAULT_GOAL := help

## help: Show this help message
help:
	@echo "Available targets:"
	@sed -n 's/^## //p' $(MAKEFILE_LIST) | while IFS=':' read -r target desc; do \
		printf "  %-15s %s\n" "$$(echo $$target | xargs)" "$$(echo $$desc | xargs)"; \
	done

## build: Build the CLI into bin/
build:
	@echo "Building $(BINARY)..."
	@mkdir -p bin
	go build $(BUILD_FLAGS) -ldflags "$(LDFLAGS)" -o $(BINARY) $(MAIN_PKG)
	@echo "✅ Built $(BINARY)"

## run: Build and run with optional ARGS
run: build
	./$(BINARY) $(ARGS)

## quick: Run the existing binary without rebuilding
quick:
	@test -f $(BINARY) || { echo "❌ Binary not found. Run 'make build' first."; exit 1; }
	./$(BINARY) $(ARGS)

## test: Run all tests with the race detector
test:
	go test -race ./...

## test-fast: Run tests without the race detector
test-fast:
	go test ./...

## clean: Remove build artifacts
clean:
	rm -rf bin/
	@echo "✅ Cleaned build artifacts"

## lint: Run all Go linters
lint:
	@echo "Running golangci-lint..."
	@which golangci-lint > /dev/null 2>&1 || { echo "❌ golangci-lint not found"; exit 1; }
	golangci-lint run ./...
	@echo "Running gocyclo..."
	@which gocyclo > /dev/null 2>&1 || { echo "❌ gocyclo not found"; exit 1; }
	@gocyclo -over 25 . > /dev/null 2>&1 || { echo "❌ gocyclo failed (complexity > 25)"; exit 1; }
	@echo "Running dupl..."
	@which dupl > /dev/null 2>&1 || { echo "❌ dupl not found"; exit 1; }
	@dupl -t 100 . > /dev/null 2>&1 || { echo "⚠️  dupl found clones (review output with: dupl -t 100 .)"; }
	@echo "✅ Lint passed"

## lint-md: Lint Markdown documentation
lint-md:
	@echo "Running markdownlint-cli2..."
	@if which markdownlint-cli2 > /dev/null 2>&1; then \
		markdownlint-cli2 "**/*.md" "!node_modules" "!vendor" "!bin" "!.opencode"; \
	else \
		npx --yes markdownlint-cli2 "**/*.md" "!node_modules" "!vendor" "!bin" "!.opencode"; \
	fi
	@echo "✅ Markdown lint passed"

## fmt: Format all Go code
fmt:
	@which gofumpt > /dev/null 2>&1 || { echo "❌ gofumpt not found"; exit 1; }
	gofumpt -w .
	@echo "✅ Formatted"

## vet: Run go vet
vet:
	go vet ./...

## check: Run vet, tests, and linters
check: vet test-fast lint
	@echo "✅ All checks passed"

## release: Run release.sh [patch|minor|major]
release:
	./scripts/release.sh $(BUMP)
