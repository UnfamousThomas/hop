BINARY  ?= hop
BIN_DIR ?= bin
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build install test vet fmt lint check clean

## build: compile ./cmd/hop into $(BIN_DIR)/$(BINARY)
build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$(BINARY) ./cmd/hop

## install: install hop into $GOBIN (or $GOPATH/bin)
install:
	go install -trimpath -ldflags "$(LDFLAGS)" ./cmd/hop

## test: run all tests with the race detector
test:
	go test -race -cover ./...

vet:
	go vet ./...

## fmt: format all Go files
fmt:
	gofmt -l -w .

## lint: run golangci-lint (https://golangci-lint.run)
lint:
	golangci-lint run

## check: what CI runs
check: vet test
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)

clean:
	rm -rf $(BIN_DIR)
