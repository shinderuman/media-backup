BINDIR ?= $(HOME)/.local/bin
BINARY := $(BINDIR)/media-backup
.DEFAULT_GOAL := build

.PHONY: build test

build:
	mkdir -p "$(BINDIR)"
	go build -o "$(BINARY)" ./cmd/media-backup

test:
	go test ./...
	go vet ./...
