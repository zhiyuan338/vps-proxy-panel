TAGS    := with_quic,with_utls,badlinkname,tfogo_checklinkname0
VERSION ?= dev
LDFLAGS := -s -w -checklinkname=0 -X main.version=$(VERSION)

.PHONY: web build test dev linux

web:
	cd web && npm ci && npm run build

build:
	go build -tags "$(TAGS)" -ldflags "$(LDFLAGS)" -o dist/vpsp ./cmd/vpsp

linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -tags "$(TAGS)" -ldflags "$(LDFLAGS)" -o dist/vpsp-linux-amd64 ./cmd/vpsp
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -tags "$(TAGS)" -ldflags "$(LDFLAGS)" -o dist/vpsp-linux-arm64 ./cmd/vpsp

test:
	go test -tags "$(TAGS),with_clash_api" -ldflags "-checklinkname=0" ./...
