GO ?= go
VERSION := 0.0.10
BINARY := zapretify-openwrt-v$(VERSION)-linux-arm64
OUTPUT := dist/$(BINARY)

.PHONY: build test clean

build:
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -trimpath -ldflags="-s -w -buildid=" -o "$(OUTPUT)" ./cmd/zapretify-openwrt

test:
	$(GO) test -short ./...

clean:
	rm -rf dist
