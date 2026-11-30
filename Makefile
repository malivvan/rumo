.DEFAULT_GOAL := help

GO ?= go

ifeq ($(shell git status --porcelain),)
	VERSION = $(shell git describe --tags --abbrev=0)
endif

TEST_FORMAT ?= pkgname

define build
	@mkdir -p build
	$(eval TAGS := $(shell echo -n "$(4)" | tr ' ' ','))
	$(eval URL := $(shell if [ -z "$(VERSION)" ]; then echo -n "" ; else echo -n https://github.com/malivvan/rumo/releases/download/$(VERSION)/$(5); fi))
	$(eval SERIAL := $(shell if [ -z "$(VERSION)" ]; then uuidgen --random ; else uuidgen --sha1 --namespace @url --name $(URL); fi))
	@echo "$(5) [$(TAGS)]"
	@CGO_ENABLED=0 GOOS=$(1) GOARCH=$(2) GOFLAGS=-tags="$(TAGS)" cyclonedx-gomod app -json -packages -licenses -serial=$(SERIAL) -output build/$(5).json -main ./cmd > /dev/null 2>&1
	@CGO_ENABLED=0 GOOS=$(1) GOARCH=$(2) go build -trimpath -tags="$(TAGS)" -ldflags="$(3) -buildid=$(SERIAL)" -o build/$(5) ./cmd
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
	@cat "$(BENCH_MD)"

.PHONY: fmt
fmt: ## Format code
	@go fmt ./...

.PHONY: build
build: clean ## Build the project for the current platform
	$(call build,$(shell go env GOOS),$(shell go env GOARCH),,)

.PHONY: preview
preview: clean ## Build the project for the current platform with optimizations
	$(call build,$(shell go env GOOS),$(shell go env GOARCH),-s -w,)

# Single source for the release matrix. The CI workflow mirrors this list and
# fails when the two drift apart; `make targets` prints it for rendering.
#
# There is no windows/arm entry: go tool dist list has not shipped that pair
# since Go 1.27, so any build of it fails. Use `make cross` to prove that every
# target Go does support still compiles.
RELEASE_TARGETS ?= linux/386 linux/amd64 linux/arm linux/arm64 \
	darwin/amd64 darwin/arm64 \
	windows/amd64 windows/386 windows/arm64 \
	wasip1/wasm

.PHONY: targets
targets: ## Print the release target list (one goos/goarch per line)
	@printf '%s\n' $(RELEASE_TARGETS)

# Broad target testing. The runtime is pure Go and the standard modules reach
# for the syscall package, so every target Go supports must keep compiling.
# `make cross` builds every package for every pair in `go tool dist list`, then
# compiles (never runs) the test files on a representative cross-section: both
# byte orders, the 32-bit hosts, Windows, the BSDs, aix and both wasm
# environments. `cross-quick` skips the full sweep for a fast local check.
#
# plan9 is excluded: std/sys maps Unix errno values through the syscall package,
# which exposes none of those constants on plan9.
#
# Android and iOS link the runtime through cgo, so the Go tool refuses to build
# a main package for them with CGO_ENABLED=0 ("requires external (cgo)
# linking"); there the recipe builds the non-main packages only, which is what
# the module ships for those platforms.
#
# /bin/true is what `go test -exec` runs instead of the test binary: the tests
# are compiled and linked, never executed. That needs a POSIX shell and
# /bin/true, so `cross` runs on Linux and macOS, not on Windows.
CROSS_SKIP_TARGETS ?= plan9/386 plan9/amd64 plan9/arm

CROSS_TEST_TARGETS := \
	linux/386 linux/amd64 linux/arm linux/arm64 linux/mips linux/mipsle \
	linux/mips64 linux/ppc64 linux/ppc64le linux/riscv64 linux/s390x \
	darwin/amd64 darwin/arm64 windows/386 windows/amd64 windows/arm64 \
	freebsd/amd64 openbsd/amd64 netbsd/arm64 solaris/amd64 illumos/amd64 \
	js/wasm wasip1/wasm aix/ppc64

# cross-quick keeps the legs where a portability break shows up first: the
# 32-bit hosts, a big-endian host, Windows and both wasm environments.
CROSS_QUICK_TARGETS := linux/386 linux/arm linux/mips linux/s390x linux/riscv64 \
	windows/386 darwin/arm64 js/wasm wasip1/wasm

define run-cross
	@set -eu; \
	quick=$(1); \
	test_targets="$(CROSS_TEST_TARGETS)"; \
	if [ "$$quick" -eq 0 ]; then \
		nonmain="$$($(GO) list -f '{{if ne .Name "main"}}{{.ImportPath}}{{end}}' ./...)"; \
		count=0; \
		skipped=0; \
		for target in $$($(GO) tool dist list); do \
			case " $(CROSS_SKIP_TARGETS) " in *" $$target "*) \
				printf 'build %-18s skipped (this module does not support it)\n' "$$target"; \
				skipped=$$((skipped + 1)); continue;; \
			esac; \
			count=$$((count + 1)); \
			printf 'build %-18s ' "$$target"; \
			case "$$target" in \
			android/*|ios/*) \
				packages="$$nonmain"; note="ok (library; main packages need a cgo toolchain)" ;; \
			*) \
				packages="./..."; note="ok" ;; \
			esac; \
			if ! out="$$(GOOS=$${target%%/*} GOARCH=$${target#*/} CGO_ENABLED=0 $(GO) build $$packages 2>&1)"; then \
				echo failed; echo "cross: the build failed for $$target:" >&2; echo "$$out" >&2; exit 1; \
			fi; \
			echo "$$note"; \
		done; \
		echo "cross: $$count targets build ($$skipped skipped)"; \
	else \
		test_targets="$(CROSS_QUICK_TARGETS)"; \
	fi; \
	for target in $$test_targets; do \
		printf 'test-compile %-18s ' "$$target"; \
		if ! out="$$(GOOS=$${target%%/*} GOARCH=$${target#*/} $(GO) test -exec=/bin/true -count=1 ./... 2>&1)"; then \
			echo failed; echo "cross: the test files do not compile for $$target:" >&2; echo "$$out" >&2; exit 1; \
		fi; \
		echo ok; \
	done; \
	echo "cross: the test files compile on every listed target"
endef

.PHONY: cross
cross: ## Build every dist target and test-compile the cross-section (slow)
	$(call run-cross,0)

.PHONY: cross-quick
cross-quick: ## Fast portability check: test-compile a few representative targets
	$(call run-cross,1)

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
	@mkdir -p build/web
	@CGO_ENABLED=0 GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o build/web/rumo.wasm ./cmd
	@install -m 0644 "$(shell go env GOROOT)/lib/wasm/wasm_exec.js" build/web/wasm_exec.js
	@install -m 0644 cmd/web/index.html build/web/index.html
	@install -m 0644 cmd/web/rumo.js build/web/rumo.js
	@install -m 0644 cmd/web/worker.js build/web/worker.js
	@echo "build/web/ ready ($$(du -h build/web/rumo.wasm | cut -f1) wasm) - run 'make serve' to launch a local server"

JS_SERVE_PORT ?= 8080

.PHONY: serve
serve: wasm ## Build then serve build/web/ at http://localhost:$(JS_SERVE_PORT)
	@echo "serving build/web/ at http://localhost:$(JS_SERVE_PORT) (Ctrl-C to stop)"
	@cd build/web && python3 -m http.server $(JS_SERVE_PORT)

.PHONY: docs
docs: ## Generate documentation bundle and release notes
	@mkdir -p build/docs
	@cp README.md AGENTS.md build/docs/
	@cp cmd/README.md build/docs/CLI.md
	@for f in std/*/README.md; do \
		name=$$(basename $$(dirname $$f)); \
		cp "$$f" "build/docs/STD-$$name.md"; \
	done
	@printf '# rumo %s\n\nSee the bundled documentation in this directory.\n' "$(VERSION)" > build/release.md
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