GO ?= go
BINARY ?= bin/docmost-bridge
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS := -s -w \
	-X github.com/lucasmenendez/docmost-ce-bridge/internal/version.Version=$(VERSION) \
	-X github.com/lucasmenendez/docmost-ce-bridge/internal/version.Commit=$(COMMIT)

.PHONY: all build test race vet fmt fmtcheck lint tidy run docker openapi clean

all: build

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/docmost-bridge

test:
	$(GO) test ./...

race:
	$(GO) test -race -shuffle=on ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w .

fmtcheck:
	test -z "$$(gofmt -l .)"

lint: fmtcheck vet

tidy:
	$(GO) mod tidy

run:
	$(GO) run ./cmd/docmost-bridge serve

docker:
	docker build --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) -t docmost-bridge:local .

openapi:
	cp internal/server/rest/openapi.yaml docs/openapi.yaml

clean:
	rm -rf bin coverage.out
