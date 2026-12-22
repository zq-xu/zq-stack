.PHONY: build install dist release test lint fmt tidy clean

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

# Create the next semver tag (vX.Y.Z) and push it to origin, which triggers the
# release workflow. BUMP=patch|minor|major (default patch); set TAG=vX.Y.Z to
# choose the version explicitly. Requires a clean tree on the current branch.
BUMP ?= patch
release:
	@set -e; \
	if [ -n "$$(git status --porcelain)" ]; then echo "working tree is not clean"; exit 1; fi; \
	git fetch --tags origin; \
	if [ -n "$(TAG)" ]; then next="$(TAG)"; else \
		last=$$(git tag --list 'v[0-9]*.[0-9]*.[0-9]*' --sort=-v:refname | head -n1); \
		last=$${last:-v0.0.0}; v=$${last#v}; \
		major=$${v%%.*}; rest=$${v#*.}; minor=$${rest%%.*}; patch=$${rest#*.}; \
		case "$(BUMP)" in \
			major) major=$$((major+1)); minor=0; patch=0;; \
			minor) minor=$$((minor+1)); patch=0;; \
			patch) patch=$$((patch+1));; \
			*) echo "BUMP must be patch, minor or major"; exit 1;; \
		esac; \
		next=v$$major.$$minor.$$patch; \
	fi; \
	echo "$$next" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$$' || { echo "invalid tag: $$next"; exit 1; }; \
	git push origin HEAD; \
	git tag -a "$$next" -m "Release $$next"; \
	git push origin "$$next"; \
	echo "released $$next"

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
