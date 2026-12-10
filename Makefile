BINARY  := llmcap
PKG     := ./cmd/llmcap
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
GOFLAGS := -trimpath
PLATFORMS := darwin/arm64 darwin/amd64 linux/amd64 linux/arm64

export CGO_ENABLED=0

.PHONY: all build test vet cross clean run

all: vet test build

build:
	go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o bin/$(BINARY) $(PKG)

test:
	go test ./...

vet:
	go vet ./...

cross:
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		out=bin/$(BINARY)-$$os-$$arch; \
		echo "building $$out"; \
		GOOS=$$os GOARCH=$$arch go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o $$out $(PKG) || exit 1; \
	done

run: build
	./bin/$(BINARY)

clean:
	rm -rf bin dist
