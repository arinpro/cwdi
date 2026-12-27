# The same targets exist in every repo, so hooks, CI and humans only ever
# need `make check`. Run `make help` for the list.

SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

BIN        := bin/cwdi
PKG        := github.com/arinpro/cwdi
VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT     ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE       ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS    := -s -w -X $(PKG)/internal/version.version=$(VERSION) \
              -X $(PKG)/internal/version.commit=$(COMMIT) \
              -X $(PKG)/internal/version.date=$(DATE)
COVERAGE_MIN ?= 70

# Every tool version is pinned under tools/: Go tools in tools/go.mod (run
# with $(GOTOOL)), binaries in tools/versions.env.
GOTOOL := go tool -modfile=tools/go.mod

TOOLS := golangci-lint gitleaks

.PHONY: help
help: ## Show targets
	@awk 'BEGIN {FS = ":.*##"} /^[a-zA-Z_-]+:.*##/ {printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: setup
setup: ## Install the tools the targets need (macOS: Homebrew)
	@if command -v brew >/dev/null; then brew install golangci-lint gitleaks goreleaser syft cosign yq; fi
	go -C tools mod download
	@if git rev-parse --git-dir >/dev/null 2>&1; then git config core.hooksPath .githooks && echo "git hooks enabled (.githooks)"; fi

.PHONY: hooks
hooks: ## Enable the repo's git hooks (pre-commit: gofmt + gitleaks on staged changes)
	git config core.hooksPath .githooks

.PHONY: tools
tools:
	@missing=0; for t in $(TOOLS); do command -v $$t >/dev/null || { echo "missing: $$t (run: make setup)"; missing=1; }; done; exit $$missing
	@scripts/tool_versions.sh

.PHONY: fmt
fmt: ## Format code
	gofmt -w .
	$(GOTOOL) goimports -w .

.PHONY: fmt-check
fmt-check:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "needs gofmt:"; echo "$$out"; exit 1; fi

.PHONY: lint
lint: tools ## Lint (golangci-lint, go mod tidy)
	golangci-lint run
	go mod tidy -diff

.PHONY: test
test: ## Run tests with the race detector
	go test -race -count=1 ./...

.PHONY: cover
cover: ## Tests with coverage; fails under COVERAGE_MIN
	go test -race -count=1 -covermode=atomic -coverprofile=coverage.out ./...
	@total=$$(go tool cover -func=coverage.out | awk '/^total:/ {sub("%","",$$3); print $$3}'); \
	echo "coverage: $$total% (min $(COVERAGE_MIN)%)"; \
	awk -v t="$$total" -v m="$(COVERAGE_MIN)" 'BEGIN { exit (t + 0 < m + 0) }'

.PHONY: fuzz
fuzz: ## Fuzz every Fuzz target for FUZZTIME (default 30s)
	@for pkg in $$(go list ./...); do \
	  for f in $$(go test -list '^Fuzz' $$pkg | grep '^Fuzz' || true); do \
	    echo "fuzz $$pkg $$f"; go test -run '^$$' -fuzz "^$$f\$$" -fuzztime $${FUZZTIME:-30s} $$pkg; \
	  done; \
	done

.PHONY: bench
bench: ## Run benchmarks (6 runs each, for stable numbers)
	go test -run '^$$' -bench . -benchmem -count 6 ./... | tee bench.txt

BASE ?= main
.PHONY: bench-compare
bench-compare: ## Compare benchmarks against BASE (default main) with benchstat
	@tmp=$$(mktemp -d); trap 'git worktree remove --force "$$tmp/base" >/dev/null 2>&1; rm -rf "$$tmp"' EXIT; \
	git worktree add -q --detach "$$tmp/base" $(BASE); \
	echo "== $(BASE)"; (cd "$$tmp/base" && go test -run '^$$' -bench . -benchmem -count 6 ./... > "$$tmp/old.txt"); \
	echo "== working tree"; go test -run '^$$' -bench . -benchmem -count 6 ./... > "$$tmp/new.txt"; \
	$(GOTOOL) benchstat "$$tmp/old.txt" "$$tmp/new.txt"

.PHONY: vuln
vuln: ## Check dependencies for known vulnerabilities (govulncheck from tools/go.mod)
	$(GOTOOL) govulncheck ./...

.PHONY: secrets
secrets: tools ## Scan the working tree for secrets
	gitleaks dir . --no-banner --redact

.PHONY: build
build: ## Build the binary into bin/
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/cwdi

.PHONY: test-integration
test-integration: ## Integration tests: the race-built binary, and AWS Emulator tests (ADR 0012)
	# -p 1: each emulator test owns the fixed endpoint ports while it runs.
	go test -race -count=1 -p 1 -timeout 15m -tags integration ./test/integration/... ./internal/aws/...

.PHONY: emulator-image
emulator-image: ## Build the pinned AWS Emulator image the integration tests use without a local install
	. tools/versions.env && docker build -f tools/emulator.Dockerfile \
	  --build-arg AWS_EMULATOR_VERSION=$$AWS_EMULATOR_VERSION \
	  --build-arg AWS_EMULATOR_RPM_DIGEST_AMD=$$AWS_EMULATOR_RPM_DIGEST_AMD \
	  --build-arg AWS_EMULATOR_RPM_DIGEST_ARM=$$AWS_EMULATOR_RPM_DIGEST_ARM \
	  --build-arg AWS_EMULATOR_SIGNER_FINGERPRINT=$$AWS_EMULATOR_SIGNER_FINGERPRINT \
	  -t cwdi-aws-emulator:$$AWS_EMULATOR_VERSION tools

.PHONY: smoke
smoke: build ## Run the real binary: flags, exit codes, output
	scripts/smoke.sh $(BIN)

.PHONY: release-check
release-check: ## Validate the release config and build a full snapshot release into dist/ (needs goreleaser, syft and Homebrew)
	goreleaser check
	goreleaser release --snapshot --clean --skip=sign
	scripts/release_contents.sh
	scripts/release_notes.sh
	scripts/publish_cask_test.sh
	@echo "Snapshot artifacts in dist/. Nothing was published or signed."

.PHONY: notices
notices: ## Write THIRD_PARTY_NOTICES (releases do this automatically)
	scripts/notices.sh

.PHONY: licenses
licenses: ## Check dependency licences against the policy (ADR 0003); tests the policy first
	scripts/licenses_test.sh
	scripts/licenses.sh

.PHONY: pins-check
pins-check: ## Check actions and tools are pinned (SHA/version/digest), lint workflows
	scripts/pins_test.sh

.PHONY: run
run: ## Run locally (pass flags with ARGS="--window 15m")
	go run ./cmd/cwdi $(ARGS)

.PHONY: check-fast
check-fast: fmt-check ## Quick gate while working: format, vet, lint on changes vs BASE, race tests
	go vet ./...
	@command -v golangci-lint >/dev/null || { echo "missing: golangci-lint (run: make setup)"; exit 1; }
	@if git rev-parse --verify --quiet $(BASE) >/dev/null; then golangci-lint run --new-from-rev=$(BASE); else golangci-lint run; fi
	go test -race -count=1 ./...

# Shell that runs on developer machines, including sandboxed ones.
SHELL_FILES = $(wildcard scripts/*.sh .githooks/*)

.PHONY: shell-check
shell-check: ## No here-docs or here-strings in scripts (they fail in sandboxed macOS shells)
	@# macOS /bin/bash 3.2 writes here-doc and here-string temp files where
	@# a sandbox may forbid, so these scripts fail in sandboxed shells. Use
	@# cmd < <(printf '%s\n' "$$x"): a pipe, safe with pipefail and grep -q,
	@# and loops stay in the current shell. Comments are checked too. Known
	@# limit: a here-doc after a ((...)) shift on the same line isn't caught.
	@! grep -nE '(^|[^<])<<<([^<]|$$)' $(SHELL_FILES) \
	  || { echo "shell-check: here-string above; use cmd < <(printf ...) instead"; exit 1; }
	@! { grep -nE '<<-?[[:space:]]*.?[A-Za-z_]+' $(SHELL_FILES) | grep -vE '\(\([^)]*<<'; } \
	  || { echo "shell-check: here-doc above; use cmd < <(printf ...) instead"; exit 1; }

.PHONY: check
check: fmt-check lint cover vuln secrets build pins-check licenses shell-check ## Everything CI checks; must pass before a PR

.PHONY: clean
clean: ## Remove build output
	rm -rf bin coverage.out dist bench.txt
