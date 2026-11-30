.DEFAULT_GOAL := help

GO ?= go

# Only a complete v-prefixed SemVer tag on HEAD identifies a release.
SEMVER_AWK = \
	/^(v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*))(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$$/ { \
		split($$0, metadata, /[+]/); pos = index(metadata[1], "-"); \
		if (pos) { \
			n = split(substr(metadata[1], pos + 1), parts, "."); \
			for (i = 1; i <= n; i++) \
				if (parts[i] ~ /^0[0-9]+$$/) next; \
		} \
		print \
	}
VERSION ?= $(shell git tag --points-at HEAD --sort=-version:refname 2>/dev/null | LC_ALL=C awk '$(SEMVER_AWK)' | head -n 1)
export VERSION

.PHONY: version-tag check-version
version-tag: ## Print the selected release tag, if HEAD is tagged
	@printf '%s\n' "$$VERSION"

check-version: ## Check that VERSION is a v-prefixed semantic version
	@valid=$$(printf '%s\n' "$$VERSION" | LC_ALL=C awk '$(SEMVER_AWK)'); \
	if [ -z "$$VERSION" ] || [ "$$valid" != "$$VERSION" ]; then \
		echo "invalid semantic version tag: $$VERSION" >&2; exit 1; \
	fi

TEST_FORMAT ?= pkgname

define build
	@if [ -n "$$VERSION" ]; then $(MAKE) --no-print-directory check-version; fi
	@mkdir -p build
	$(eval TAGS := $(shell echo -n "$(4)" | tr ' ' ','))
	@set -e; \
	if [ -n "$$VERSION" ]; then \
		url="https://github.com/malivvan/rumo/releases/download/$$VERSION/$(5)"; \
		serial=$$(uuidgen --sha1 --namespace @url --name "$$url"); \
		version_flag="-X github.com/malivvan/rumo.version=$${VERSION#v}"; \
	else \
		serial=$$(uuidgen --random); version_flag=""; \
	fi; \
	echo "$(5) [$(TAGS)]"; \
	CGO_ENABLED=0 GOOS=$(1) GOARCH=$(2) GOFLAGS=-tags="$(TAGS)" cyclonedx-gomod app -json -packages -licenses -serial="$$serial" -output build/$(5).json -main ./cmd > /dev/null 2>&1; \
	CGO_ENABLED=0 GOOS=$(1) GOARCH=$(2) go build -trimpath -tags="$(TAGS)" -ldflags="$(3) $$version_flag -buildid=$$serial" -o build/$(5) ./cmd
endef

.PHONY: install/build
install/build: ## Install build dependencies
	@go install github.com/CycloneDX/cyclonedx-gomod/cmd/cyclonedx-gomod@latest

.PHONY: install/test
install/test: ## Install test dependencies
	@go install gotest.tools/gotestsum@latest

.PHONY: install/lint
install/lint: ## Install lint dependencies
	@go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest

.PHONY: install
install: install/build install/test install/lint ## Install all dependencies

.PHONY: vet
vet: ## Run go vet
	@go vet ./...

.PHONY: fmt-check
fmt-check: ## Fail if any Go file is not gofmt-formatted
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then \
		echo "not gofmt-formatted:"; echo "$$out"; exit 1; \
	fi

.PHONY: deps-check
deps-check: ## Fail if go.mod/go.sum are not tidy
	@go mod tidy && git diff --exit-code -- go.mod go.sum

.PHONY: lint
lint: fmt-check vet ## Run linters (gofmt, go vet, golangci-lint when installed)
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run ./...; \
	else \
		echo "golangci-lint not installed; skipping (run: make install/lint)"; \
	fi

.PHONY: test
COVERAGE_FILE ?= build/coverage.out

test: stdlib ## Run tests and write a coverage profile to $(COVERAGE_FILE)
	@mkdir -p $(dir $(COVERAGE_FILE))
	@gotestsum --format $(TEST_FORMAT) --format-hide-empty-pkg --hide-summary skipped --raw-command -- go test -json -race -cover -covermode=atomic -coverprofile=$(COVERAGE_FILE) ./...
	@go run ./cmd vm/testing/cli/test.rumo > /dev/null 2>&1 || (echo "END TO END TEST FAILED" && exit 1)

# Benchmarks are written so their numbers can be read next to tengo's and the
# other Go-embeddable interpreters: the same workloads (fib(35), fibt(35), a
# million-step loop, a closure call, a routine start, a channel round trip) over
# the same public API an embedder uses. The release job renders this output into
# the release body, and CI writes the table to the job summary.
BENCH ?= .
BENCH_TIME ?= 200ms
BENCH_COUNT ?= 1
BENCH_PKGS ?= ./...

.PHONY: bench
bench: ## Run benchmarks (BENCH=Fib to filter, BENCH_COUNT=n for statistics)
	@set -e; \
	output=$$(mktemp); trap 'rm -f "$$output"' EXIT; \
	if ! $(GO) test -run='^$$' -bench='$(BENCH)' -benchmem -benchtime=$(BENCH_TIME) -count=$(BENCH_COUNT) $(BENCH_PKGS) >"$$output" 2>&1; then \
		cat "$$output"; exit 1; \
	fi; \
	awk '/^pkg: / { pkg = $$2; shown = 0; next } \
		/^Benchmark/ { if (!shown) print pkg; print; shown = 1 }' "$$output"

# report turns a `make bench` capture into a Markdown table with the
# columns an embedder actually compares on: nanoseconds per operation for
# ordering, microseconds for reading, operations per second for throughput, and
# the allocation figures that decide whether a workload is GC-bound. CI writes it
# to the job summary and the release workflow pastes it into the release body.
BENCH_FILE ?= bench.txt
BENCH_MD ?= bench.md

.PHONY: report
report: ## Render $(BENCH_FILE) as a Markdown table in $(BENCH_MD)
	@set -e; \
	{ \
		echo 'Benchmarks'; \
		echo; \
		printf 'Measured with %s on %s/%s.\n\n' \
			"$$($(GO) env GOVERSION)" "$$($(GO) env GOOS)" "$$($(GO) env GOARCH)"; \
		echo '| Benchmark | ns/op | µs/op | ops/sec | B/op | allocs/op |'; \
		echo '|:--|--:|--:|--:|--:|--:|'; \
		awk '/^Benchmark/ { \
			name = $$1; sub(/-[0-9]+$$/, "", name); \
			ns = $$(NF-5); b = $$(NF-3); allocs = $$(NF-1); \
			printf "| `%s` | %s | %.2f | %.0f | %s | %s |\n", \
				name, ns, ns / 1000, 1000000000 / ns, b, allocs; \
		}' "$(BENCH_FILE)"; \
		echo; \
		echo 'Workload definitions and what each benchmark measures: see the'; \
		echo 'benchmark blocks in the package test files.'; \
	} > "$(BENCH_MD)"
	@if [ "$(BENCH_MD)" != /dev/stdout ]; then cat "$(BENCH_MD)"; fi

.PHONY: fmt
fmt: ## Format code
	@go fmt ./...

.PHONY: build
build: clean ## Build the project for the current platform
	$(call build,$(shell go env GOOS),$(shell go env GOARCH),,,rumo$(if $(filter windows,$(shell go env GOOS)),.exe))

.PHONY: preview
preview: clean ## Build the project for the current platform with optimizations
	$(call build,$(shell go env GOOS),$(shell go env GOARCH),-s -w,,rumo$(if $(filter windows,$(shell go env GOOS)),.exe))

# Single source for the release matrix; CI renders it with `make targets`.
#
# There is no windows/arm entry: go tool dist list has not shipped that pair
# since Go 1.27, so any build of it fails. Use `make cross` to check that the
# included Go targets still compile.
RELEASE_TARGETS ?= linux/386 linux/amd64 linux/arm linux/arm64 \
	darwin/amd64 darwin/arm64 \
	windows/amd64 windows/386 windows/arm64 \
	wasip1/wasm

.PHONY: targets
targets: ## Print the release target list (one goos/goarch per line)
	@printf '%s\n' $(RELEASE_TARGETS)

# `make cross` builds the included pairs and test-compiles a representative
# cross-section. CI uses `cross-build` in a matrix to run the builds in parallel.
#
# Android, iOS, illumos, AIX, DragonFly, Solaris and plan9 are excluded from
# cross-builds, along with selected Linux and NetBSD architectures.
#
# /bin/true is what `go test -exec` runs instead of the test binary: the tests
# are compiled and linked, never executed. That needs a POSIX shell and
# /bin/true, so `cross` runs on Linux and macOS, not on Windows.
CROSS_SKIP_TARGETS ?=
override CROSS_EXCLUDED_TARGETS := \
	android/% ios/% illumos/% aix/% dragonfly/% solaris/% plan9/% \
	linux/loong64 linux/mips linux/mips64 linux/mips64le linux/mipsle \
	linux/ppc64 linux/ppc64le linux/s390x netbsd/amd64 netbsd/arm64
CROSS_TARGETS = $(filter-out $(CROSS_EXCLUDED_TARGETS) $(CROSS_SKIP_TARGETS),$(shell $(GO) tool dist list))

CROSS_TEST_TARGETS := \
	linux/386 linux/amd64 linux/arm linux/arm64 linux/riscv64 \
	darwin/amd64 darwin/arm64 windows/386 windows/amd64 windows/arm64 \
	freebsd/amd64 openbsd/amd64 \
	js/wasm wasip1/wasm

# cross-quick keeps the legs where a portability break shows up first: the
# 32-bit hosts, Windows and both wasm environments.
CROSS_QUICK_TARGETS := linux/386 linux/arm linux/riscv64 \
	windows/386 darwin/arm64 js/wasm wasip1/wasm

.PHONY: cross-targets cross-build
cross-targets: ## Print included Go targets (one goos/goarch per line)
	@printf '%s\n' $(CROSS_TARGETS)

cross-build: ## Build a single included target (CROSS_TARGET=goos/goarch)
	@set -eu; \
	target="$${CROSS_TARGET:-}"; \
	case " $(CROSS_TARGETS) " in *" $$target "*) ;; \
		*) echo "cross: target '$$target' is not included" >&2; exit 1;; \
	esac; \
	printf 'build %-18s ' "$$target"; \
	if ! out="$$(GOOS=$${target%%/*} GOARCH=$${target#*/} CGO_ENABLED=0 $(GO) build ./... 2>&1)"; then \
		echo failed; echo "cross: the build failed for $$target:" >&2; echo "$$out" >&2; exit 1; \
	fi; \
	echo ok

define test-cross
	@set -eu; \
	for target in $(1); do \
		printf 'test-compile %-18s ' "$$target"; \
		if ! out="$$(GOOS=$${target%%/*} GOARCH=$${target#*/} $(GO) test -exec=/bin/true -count=1 ./... 2>&1)"; then \
			echo failed; echo "cross: the test files do not compile for $$target:" >&2; echo "$$out" >&2; exit 1; \
		fi; \
		echo ok; \
	done; \
	echo "cross: the test files compile on every listed target"
endef

.PHONY: cross
cross: ## Build included dist targets and test-compile the cross-section (slow)
	@set -eu; for target in $(CROSS_TARGETS); do \
		$(MAKE) --no-print-directory cross-build CROSS_TARGET="$$target"; \
	done
	$(call test-cross,$(CROSS_TEST_TARGETS))

.PHONY: cross-quick
cross-quick: ## Fast portability check: test-compile a few representative targets
	$(call test-cross,$(CROSS_QUICK_TARGETS))

.PHONY: release-one
release-one: # Internal: build one release target (GOOS, GOARCH, OUT)
	$(call build,$(GOOS),$(GOARCH),-s -w,,$(OUT))

.PHONY: release
release: clean ## Build the project for every target in RELEASE_TARGETS
	@set -e; for target in $(RELEASE_TARGETS); do \
		goos=$${target%%/*}; goarch=$${target#*/}; \
		out="rumo_$${goos}_$${goarch}"; \
		if [ "$$goos" = "windows" ]; then out="$$out.exe"; fi; \
		$(MAKE) --no-print-directory release-one GOOS=$$goos GOARCH=$$goarch OUT=$$out; \
	done

.PHONY: info
info: ## Show information about the dependencies
	@goda cut -h - "github.com/malivvan/rumo/...:all" | grep --color=never github.com/malivvan/rumo | sort && echo
	@goda cut -h - "github.com/malivvan/rumo/...:all" | grep -v github.com/malivvan/rumo | sort && echo
	@goda cut -h - -std "github.com/malivvan/rumo/...:all" | grep -v github.com | grep -v golang.org | sort

.PHONY: stdlib
stdlib: ## Generates standard library
	@go run ./std

.PHONY: wasm
wasm: ## Build the js/wasm runtime + web bundle into build/web/
	@if [ -n "$$VERSION" ]; then $(MAKE) --no-print-directory check-version; fi
	@mkdir -p build/web
	@rm -f build/web/coi-serviceworker.js build/web/coisw.js build/web/wasm_exec.js
	@version_flag=""; if [ -n "$$VERSION" ]; then version_flag="-X github.com/malivvan/rumo.version=$${VERSION#v}"; fi; \
		CGO_ENABLED=0 GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w $$version_flag" -o build/web/rumo.wasm ./cmd
	@install -m 0644 "$(shell go env GOROOT)/lib/wasm/wasm_exec.js" build/web/exec.js
	@set -- $$(cksum build/web/rumo.wasm build/web/exec.js cmd/web/index.html cmd/web/rumo.js cmd/web/worker.js cmd/web/sw.js | cksum); \
		sed -e "s/__RUMO_BUILD__/$$1-$$2/g" \
		    -e "s/__RUMO_RELEASE__/$${VERSION:-devel}/g" \
		    cmd/web/index.html > build/web/index.html
	@install -m 0644 cmd/web/rumo.js build/web/rumo.js
	@install -m 0644 cmd/web/worker.js build/web/worker.js
	@install -m 0644 cmd/web/sw.js build/web/sw.js
	@echo "build/web/ ready ($$(du -h build/web/rumo.wasm | cut -f1) wasm) - run 'make serve' to launch a local server"

JS_SERVE_PORT ?= 8080

.PHONY: serve
serve: wasm ## Build then serve build/web/ at http://localhost:$(JS_SERVE_PORT)
	@echo "serving build/web/ at http://localhost:$(JS_SERVE_PORT) (Ctrl-C to stop)"
	@cd build/web && python3 -m http.server $(JS_SERVE_PORT)

.PHONY: docs
docs: ## Generate documentation bundle and release notes
	@mkdir -p build/docs/res build/docs/cmd
	@cp README.md AGENTS.md LICENSE go.mod build/docs/
	@cp res/logo-dark.png res/logo-light.png build/docs/res/
	@cp cmd/README.md build/docs/CLI.md
	@cp cmd/README.md build/docs/cmd/README.md
	@for f in std/*/README.md; do \
		name=$$(basename $$(dirname $$f)); \
		mkdir -p "build/docs/std/$$name"; \
		cp "$$f" "build/docs/std/$$name/README.md"; \
		cp "$$f" "build/docs/STD-$$name.md"; \
	done
	@printf '# rumo %s\n\nSee the bundled documentation in this directory.\n' "$$VERSION" > build/release.md
	@echo "build/docs/ and build/release.md ready"

.PHONY: clean
clean: ## Clean build artifacts
	@rm -rf ./build

.PHONY: syntax/vscode
syntax/vscode: ## Build the VSCode syntax highlighting extension
	@echo "rumo_vscode.vsix"
	@mkdir -p ./bin && rm -f ./bin/rumo_vscode.vsix vm/syntax/vscode/rumo-1.0.0.vsix
	@cd vm/syntax/vscode && vsce package | tail -n +3 | head -n -1 && mv rumo-1.0.0.vsix ../../../bin/rumo_vscode.vsix

.PHONY: syntax/vim
syntax/vim: ## Build the Vim syntax highlighting extension
	@echo "rumo_vim.zip"
	@mkdir -p ./bin && rm -f ./bin/rumo_vim.zip
	@cd vm/syntax/vim && zip -r ../../../bin/rumo_vim.zip . && echo

.PHONY: syntax/nvim
syntax/nvim: ## Build the Neovim syntax highlighting extension
	@echo "rumo_nvim.zip"
	@mkdir -p ./bin && rm -f ./bin/rumo_nvim.zip
	@cd vm/syntax/nvim && zip -r ../../../bin/rumo_nvim.zip . && echo

syntax: syntax/vscode syntax/vim syntax/nvim ## Build syntax highlighting extensions

.PHONY: help
help: ## Shows this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-30s\033[0m %s\n", $$1, $$2}'