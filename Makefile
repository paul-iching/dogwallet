APP_NAME      := DogWallet
BIN_NAME      := dogwallet
BUNDLE_ID     := com.dogwallet.native
MAIN_PKG      := ./cmd/wallet
DIST_DIR      := dist
VERSION       ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "v1.0.0")
BUILD_TIME    := $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

LDFLAGS_BASE  := -s -w -X 'main.Version=$(VERSION)' -X 'main.BuildTime=$(BUILD_TIME)'
LDFLAGS_WIN   := $(LDFLAGS_BASE) -H=windowsgui

.PHONY: all clean dev test build-macos build-windows build-linux checksums

all: clean build-macos build-windows build-linux checksums

dev:
	go run $(MAIN_PKG)

test:
	go test -v -race ./...

clean:
	rm -rf $(DIST_DIR)

build-macos:
	@chmod +x scripts/build_release.sh
	@APP_NAME=$(APP_NAME) BIN_NAME=$(BIN_NAME) BUNDLE_ID=$(BUNDLE_ID) VERSION=$(VERSION) \
		./scripts/build_release.sh macos

build-windows:
	@chmod +x scripts/build_release.sh
	@APP_NAME=$(APP_NAME) BIN_NAME=$(BIN_NAME) BUNDLE_ID=$(BUNDLE_ID) VERSION=$(VERSION) \
		./scripts/build_release.sh windows

build-linux:
	@chmod +x scripts/build_release.sh
	@APP_NAME=$(APP_NAME) BIN_NAME=$(BIN_NAME) BUNDLE_ID=$(BUNDLE_ID) VERSION=$(VERSION) \
		./scripts/build_release.sh linux

checksums:
	@cd $(DIST_DIR) && shasum -a 256 *.zip *.tar.gz > SHA256SUMS.txt 2>/dev/null || sha256sum *.zip *.tar.gz > SHA256SUMS.txt
	@echo "==> 校验和已生成: $(DIST_DIR)/SHA256SUMS.txt"

.PHONY: release-check
release-check:
	go mod verify
	go vet -mod=readonly ./...
	go test -mod=readonly -count=1 -race ./...
	CGO_ENABLED=0 go build -mod=readonly -trimpath -o /dev/null $(MAIN_PKG)
