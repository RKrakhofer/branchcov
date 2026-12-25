BINARY   = branchcov
MODULE   = github.com/rkrakhofer/branchcov
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

GOFLAGS  = -trimpath -ldflags="-s -w -X main.version=$(VERSION)"

.PHONY: all build linux windows linux-arm64 test cover clean

all: build

build:
	go build $(GOFLAGS) -o $(BINARY) .

linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build $(GOFLAGS) -o $(BINARY) .

windows:
	GOOS=windows GOARCH=amd64 go build $(GOFLAGS) -o $(BINARY).exe .

linux-arm64:
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build $(GOFLAGS) -o $(BINARY)-linux-arm64 .

test:
	go test ./... -count=1 -covermode=atomic -coverprofile=coverage.out

# Branch coverage report of branchcov itself (C0 + C1).
# Builds the binary first: "|| true" below would otherwise hide a missing
# binary and the target would silently produce no report.
cover: build test
	./$(BINARY) coverage.out . || true

clean:
	rm -f $(BINARY) $(BINARY).exe $(BINARY)-linux-arm64 coverage.out coverage.txt
