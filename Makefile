# goisam-tui: make help tells what there is.

GO      ?= go
BIN     := goisam-tui
SYSTEMS := linux darwin windows freebsd netbsd openbsd

.DEFAULT_GOAL := build
.PHONY: help build run install test cover fmt fmt-check vet systems tidy-check check

help: ## Show this help
	@awk -F ':.*## ' '/^[a-z-]+:.*## / { printf "  %-12s %s\n", $$1, $$2 }' $(firstword $(MAKEFILE_LIST))

build: ## Build the program in this folder (default)
	$(GO) build -o $(BIN)$(shell $(GO) env GOEXE) .

run: ## Run it: make run ARGS="-lang ca shop.db"
	@$(GO) run . $(ARGS)

install: ## Install it with go install
	$(GO) install .

test: ## Run the tests with the race detector
	$(GO) test -race ./...

cover: ## Show how much of each function the tests cover
	$(GO) test -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out

fmt: ## Format the code
	gofmt -w .

fmt-check: ## Fail if something is not formatted
	@files=$$(gofmt -l .); if [ -n "$$files" ]; then echo "Run make fmt on:"; echo "$$files"; exit 1; fi

vet: ## Look for mistakes in the code
	$(GO) vet ./...

systems: ## Check that it compiles on every system
	@for os in $(SYSTEMS); do echo "$$os"; GOOS=$$os $(GO) vet ./... || exit 1; done

tidy-check: ## Fail if go.mod or go.sum need go mod tidy
	$(GO) mod tidy -diff

check: fmt-check tidy-check vet systems test ## All the checks, before a push
