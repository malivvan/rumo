.DEFAULT_GOAL := help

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

.PHONY: install
install: install/build install/test ## Install all dependencies

.PHONY: lint
lint: ## Run linters
	@go vet ./...

.PHONY: test
COVERAGE_FILE ?= build/coverage.out

test: stdlib ## Run tests and write a coverage profile to $(COVERAGE_FILE)
	@mkdir -p $(dir $(COVERAGE_FILE))
	@gotestsum --format $(TEST_FORMAT) --format-hide-empty-pkg --hide-summary skipped --raw-command -- go test -json -race -cover -covermode=atomic -coverprofile=$(COVERAGE_FILE) ./...
	@go run ./cmd vm/testing/cli/test.rumo > /dev/null 2>&1 || (echo "END TO END TEST FAILED" && exit 1)

.PHONY: fmt
fmt: ## Format code
	@go fmt ./...

.PHONY: build
build: clean ## Build the project for the current platform
	$(call build,$(shell go env GOOS),$(shell go env GOARCH),,)

.PHONY: preview
preview: clean ## Build the project for the current platform with optimizations
	$(call build,$(shell go env GOOS),$(shell go env GOARCH),-s -w,)

.PHONY: release
release: clean ## Build the project for all platforms with optimizations
	$(call build,linux,386,-s -w,,rumo_linux_386)
	$(call build,linux,amd64,-s -w,,rumo_linux_amd64)
	$(call build,linux,arm,-s -w,,rumo_linux_arm)
	$(call build,linux,arm64,-s -w,,rumo_linux_arm64)
	$(call build,darwin,amd64,-s -w,,rumo_darwin_amd64)
	$(call build,darwin,arm64,-s -w,,rumo_darwin_arm64)
	$(call build,windows,amd64,-s -w,,rumo_windows_amd64.exe)
	$(call build,windows,386,-s -w,,rumo_windows_386.exe)
	$(call build,windows,arm,-s -w,,rumo_windows_arm.exe)
	$(call build,windows,arm64,-s -w,,rumo_windows_arm64.exe)
	$(call build,wasip1,wasm,-s -w,,rumo_wasip1.wasm)

.PHONY: info
info: ## Show information about the dependencies
	@goda cut -h - "github.com/malivvan/rumo/...:all" | grep --color=never github.com/malivvan/rumo | sort && echo
	@goda cut -h - "github.com/malivvan/rumo/...:all" | grep -v github.com/malivvan/rumo | sort && echo
	@goda cut -h - -std "github.com/malivvan/rumo/...:all" | grep -v github.com | grep -v golang.org | sort

.PHONY: stdlib
stdlib: ## Generates standard library
	@go run ./std

.PHONY: js
js: ## Build the js/wasm runtime + web bundle into build/web/
	@mkdir -p build/web
	@CGO_ENABLED=0 GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o build/web/rumo.wasm ./cmd
	@install -m 0644 "$(shell go env GOROOT)/lib/wasm/wasm_exec.js" build/web/wasm_exec.js
	@install -m 0644 cmd/web/index.html build/web/index.html
	@install -m 0644 cmd/web/rumo.js build/web/rumo.js
	@install -m 0644 cmd/web/worker.js build/web/worker.js
	@echo "build/web/ ready ($$(du -h build/web/rumo.wasm | cut -f1) wasm) — run 'make serve/js' to launch a local server"

JS_SERVE_PORT ?= 8080

.PHONY: serve/js
serve/js: js ## Build then serve build/web/ at http://localhost:$(JS_SERVE_PORT)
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