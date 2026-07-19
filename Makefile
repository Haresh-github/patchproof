# PatchProof developer Makefile.
#
# Targets deliberately do not swallow failing commands: no "-" prefixes,
# no "|| true", and no redirecting stderr to /dev/null. A red "make check"
# or "make ci" run must fail the shell (non-zero exit code).

BINARY      := patchproof
CMD_PACKAGE := ./cmd/patchproof
GO          ?= go

# Release metadata. Overridden by the release workflow, e.g.:
#   make build VERSION=0.1.0 COMMIT=abc1234 BUILD_DATE=2026-07-19T00:00:00Z
VERSION    ?= dev
COMMIT     ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

LDFLAGS := -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildDate=$(BUILD_DATE)

.PHONY: fmt vet test build check benchmark clean

## fmt: reformat all Go source files in place with gofmt.
fmt:
	gofmt -w .

## vet: run go vet across the module.
vet:
	$(GO) vet ./...

## test: run the full Go test suite.
test:
	$(GO) test ./...

## build: build the patchproof CLI into bin/, with release metadata injected.
build:
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(BINARY) $(CMD_PACKAGE)

## check: formatting validation (non-mutating) + vet + test + build.
## This is the target CI and contributors should run before opening a PR.
check:
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		echo "gofmt check failed for:"; \
		echo "$$unformatted"; \
		echo "run 'make fmt' to fix"; \
		exit 1; \
	fi
	$(MAKE) vet
	$(MAKE) test
	$(MAKE) build

## benchmark: build the CLI, then run the reproducible benchmark suite.
## Requires Docker and the patchproof/go-observer:local image (see
## images/go-observer/Dockerfile and benchmarks/README.md).
benchmark: build
	./bin/$(BINARY) benchmark \
		--manifest benchmarks/manifest.json \
		--image patchproof/go-observer:local \
		--output benchmark-results.json \
		--report benchmark-report.md

## clean: remove local build output and common scratch files.
clean:
	rm -rf bin/ dist/
	rm -f $(BINARY) *.sigstore.json patchproof-evidence.json patchproof-sarif.json patchproof.sarif
	rm -f benchmark-results.json benchmark-report.md
