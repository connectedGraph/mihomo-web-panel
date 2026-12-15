BINARY := mihomo-panel
PKG := ./cmd/mihomo-panel
BUILD_DIR := /data/build/mihomo-web-panel
VERSION ?= dev
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo local)
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)

.PHONY: frontend build build-all test fmt vet lint clean snapshot

frontend:
	cd web && npm ci --no-audit --no-fund && npm run build

build:
	mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/$(BINARY) $(PKG)

build-all: frontend build

test:
	go test -race ./...

fmt:
	gofmt -w .

vet:
	go vet ./...

lint:
	golangci-lint run ./...

# 生成 GoReleaser 本地快照（需安装 goreleaser v2）
snapshot:
	goreleaser release --snapshot --clean

clean:
	rm -rf $(BUILD_DIR)
