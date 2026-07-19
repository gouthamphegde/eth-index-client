.PHONY: run build test fmt vet lint tidy clean migrate-up migrate-down migrate-version

BIN      := bin/indexer
PKG      := ./...
CMD      := ./cmd/indexer
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo v0.0.0-dev)
LDFLAGS  := -ldflags "-X main.version=$(VERSION)"

run:
	go run $(LDFLAGS) $(CMD)

build:
	@mkdir -p bin
	go build $(LDFLAGS) -o $(BIN) $(CMD)

test:
	go test -race -count=1 $(PKG)

fmt:
	gofmt -s -w .

vet:
	go vet $(PKG)

tidy:
	go mod tidy

clean:
	rm -rf bin dist coverage.out coverage.html

migrate-up:
	go run $(CMD) migrate up

migrate-down:
	go run $(CMD) migrate down

migrate-version:
	go run $(CMD) migrate version
