.PHONY: build install dist test lint fmt tidy clean

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null)
PKG     := github.com/zq-xu/zq-stack/cmd/zqstack/app
# -s -w strips the symbol table and DWARF info: the binary embeds every
# helm chart and the Helm SDK, so size matters.
LDFLAGS := -s -w -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT)
BINDIR  ?= /usr/local/bin
PLATFORMS ?= darwin/amd64 darwin/arm64 linux/amd64 linux/arm64

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/zqstack ./cmd/zqstack

# Install to $(BINDIR) (default /usr/local/bin). If it is not writable, run
# `sudo make install`, or choose another directory: `make install BINDIR=~/.local/bin`.
install:
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINDIR)/zqstack ./cmd/zqstack

# Cross-compile release archives into dist/: zqstack_<version>_<os>_<arch>.tar.gz
# plus checksums.txt. Override the targets with PLATFORMS="linux/amd64".
dist:
	rm -rf dist
	mkdir -p dist
	@set -e; for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		name=zqstack_$(VERSION)_$${os}_$${arch}; \
		echo "==> $$name"; \
		mkdir -p dist/$$name; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o dist/$$name/zqstack ./cmd/zqstack; \
		cp LICENSE dist/$$name/; \
		tar -czf dist/$$name.tar.gz -C dist $$name; \
		rm -rf dist/$$name; \
	done
	cd dist && if command -v sha256sum >/dev/null 2>&1; then sha256sum *.tar.gz; else shasum -a 256 *.tar.gz; fi > checksums.txt

test:
	go test -race ./...

lint:
	go vet ./...
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then echo "gofmt needed (run 'make fmt'):"; echo "$$unformatted"; exit 1; fi

fmt:
	gofmt -w .

tidy:
	go mod tidy

clean:
	rm -rf bin dist
