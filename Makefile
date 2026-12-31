BINARY := tunnelx
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "0.1.0-dev")
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildDate=$(DATE)

.PHONY: all build install install-termux test test-race vet fmt lint build-all clean

all: build

build:
	go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/tunnelx

install: build
	@mkdir -p "$(HOME)/.local/bin"
	@cp bin/$(BINARY) "$(HOME)/.local/bin/$(BINARY)"
	@echo "Installed to $(HOME)/.local/bin/$(BINARY)"
	@command -v $(BINARY) >/dev/null 2>&1 || echo "Note: add $(HOME)/.local/bin to your PATH to run '$(BINARY)' directly."

install-termux:
	go install -ldflags="$(LDFLAGS) -checklinkname=0" ./cmd/tunnelx

test:
	go test ./...

test-race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -s -w cmd internal

build-all:
	VERSION=$(VERSION) COMMIT=$(COMMIT) DATE=$(DATE) ./scripts/build-all.sh

clean:
	rm -rf bin dist
