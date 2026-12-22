SHELL := /bin/bash
MAKEFLAGS += -s

# Resolve the directory of THIS Makefile (works with `make -C` and `make -f`)
MAKEFILE_PATH := $(abspath $(lastword $(MAKEFILE_LIST)))
PROJECT_DIR   := $(abspath $(dir $(MAKEFILE_PATH)))

GO            ?= go
BINARY        ?= subtitle-tools
PKG_MAIN      := $(PROJECT_DIR)/cmd/$(BINARY)
BUILD_DIR     := $(PROJECT_DIR)/bin
COVERAGE_OUT  ?= coverage.out
INTERNAL_CLI_PATH := $(PROJECT_DIR)/internal/cli
CLI_TESTDATA_DIR  := $(INTERNAL_CLI_PATH)/testdata
LOCAL_DIR         := $(PROJECT_DIR)/_local

.PHONY: help
help:
	@echo "Targets:"
	@echo "  tidy                     - go mod tidy"
	@echo "  fmt                      - go fmt ./..."
	@echo "  test                     - run all unit tests (writes $(COVERAGE_OUT))"
	@echo "  test-cli-regression       - run CLI regression fixtures (optional CMD=fix|convert)"
	@echo "  test-cli-cases            - list available CLI regression cases (optional CMD=...)"
	@echo "  test-cli-case             - run a single CLI case (CASE=cmd/name, CMD=... CASE=..., or fzf)"
	@echo "  test-cli-update-expected  - regenerate CLI expected fixtures (optional CMD=... or CASE=...)"
	@echo "  build                    - build $(BINARY) into $(BUILD_DIR)/"
	@echo "  build-windows            - build Windows amd64 .exe"
	@echo "  build-windows-arm64      - build Windows arm64 .exe"
	@echo "  build-all                - build for linux, windows, and macOS"
	@echo "  version                  - print $(BINARY) version"
	@echo "  release-tag              - create and push annotated tag (VERSION=x.y.z)"
	@echo "  clean                    - remove $(BUILD_DIR) and $(COVERAGE_OUT)"
	@echo "  fix-local-copy           - copy .srt files to _local/srt/source/<timestamp> (SRC=...)"
	@echo "  fix-local-run            - run fix on a source snapshot (SOURCE=... or fzf, ARGS=...)"

.PHONY: tidy
tidy:
	$(GO) mod tidy

.PHONY: fmt
fmt:
	$(GO) fmt ./...

.PHONY: test
test:
	$(GO) test -coverprofile=$(COVERAGE_OUT) ./...

# Runs CLI regression fixtures without updating expected outputs.
# Usage: make test-cli-regression
#        make test-cli-regression CMD=convert
.PHONY: test-cli-regression
test-cli-regression:
	@CMD_NAME="$(CMD)"; \
	if [ -n "$$CMD_NAME" ]; then \
		$(GO) test "$(INTERNAL_CLI_PATH)" -run "^Test(?i:$$CMD_NAME)CLI_RegressionCases$$"; \
	else \
		$(GO) test "$(INTERNAL_CLI_PATH)" -run "^Test.*CLI_RegressionCases$$"; \
	fi

# Lists available CLI regression cases as <cmd>/<case>.
# Usage: make test-cli-cases
#        make test-cli-cases CMD=fix
.PHONY: test-cli-cases
test-cli-cases:
	@CMD_NAME="$(CMD)"; \
	echo "Available CLI regression cases:"; \
	for dir in "$(CLI_TESTDATA_DIR)"/*/cases/*; do \
		[ -d "$$dir" ] || continue; \
		case_name="$$(basename "$$dir")"; \
		cmd_name="$$(basename "$$(dirname "$$(dirname "$$dir")")")"; \
		if [ -n "$$CMD_NAME" ] && [ "$$cmd_name" != "$$CMD_NAME" ]; then \
			continue; \
		fi; \
		echo "$$cmd_name/$$case_name"; \
	done | sort

# Runs a single CLI regression case.
# Usage: make test-cli-case CASE=fix/strip-hi-safe-inplace
#        make test-cli-case CMD=convert CASE=op-ed-fx-and-signs-auto
# If CASE is empty and fzf is installed, an interactive selector is shown.
.PHONY: test-cli-case
test-cli-case:
	@CMD_NAME="$(CMD)"; \
	CASE_NAME="$(CASE)"; \
	list_cases() { \
		for dir in "$(CLI_TESTDATA_DIR)"/*/cases/*; do \
			[ -d "$$dir" ] || continue; \
			c="$$(basename "$$dir")"; \
			m="$$(basename "$$(dirname "$$(dirname "$$dir")")")"; \
			if [ -n "$$CMD_NAME" ] && [ "$$m" != "$$CMD_NAME" ]; then continue; fi; \
			echo "$$m/$$c"; \
		done | sort; \
	}; \
	if [ -z "$$CASE_NAME" ] && command -v fzf >/dev/null 2>&1; then \
		CASE_NAME="$$(list_cases | fzf --prompt='CLI case> ' --height=40% --reverse --border --exit-0)"; \
	fi; \
	if [ -z "$$CASE_NAME" ]; then \
		echo "CASE is required (e.g. CASE=fix/strip-hi-safe-inplace or CMD=convert CASE=op-ed-fx-and-signs-auto)"; \
		echo ""; \
		echo "Available cases:"; \
		list_cases; \
		echo ""; \
		echo "Tip: install fzf or pass CASE explicitly."; \
		exit 1; \
	fi; \
	if [[ "$$CASE_NAME" == */* ]]; then \
		CMD_NAME="$${CASE_NAME%%/*}"; \
		CASE_NAME="$${CASE_NAME#*/}"; \
	fi; \
	if [ -z "$$CMD_NAME" ]; then \
		echo "CMD is required when CASE does not include <cmd>/ prefix (e.g. CASE=fix/$$CASE_NAME)"; \
		exit 1; \
	fi; \
	echo "Running CLI regression case: $$CMD_NAME/$$CASE_NAME"; \
	$(GO) test "$(INTERNAL_CLI_PATH)" -run "^Test(?i:$$CMD_NAME)CLI_RegressionCases/$$CASE_NAME$$"

# Regenerates expected outputs for CLI regression fixtures.
# Usage: make test-cli-update-expected
#        make test-cli-update-expected CMD=convert
#        make test-cli-update-expected CASE=convert/op-ed-fx-and-signs-auto
.PHONY: test-cli-update-expected
test-cli-update-expected:
	@CMD_NAME="$(CMD)"; \
	CASE_NAME="$(CASE)"; \
	if [[ "$$CASE_NAME" == */* ]]; then \
		CMD_NAME="$${CASE_NAME%%/*}"; \
		CASE_NAME="$${CASE_NAME#*/}"; \
	fi; \
	if [ -n "$$CASE_NAME" ] && [ -z "$$CMD_NAME" ]; then \
		echo "CMD is required when CASE does not include <cmd>/ prefix (e.g. CASE=convert/$$CASE_NAME)"; \
		exit 1; \
	fi; \
	if [ -n "$$CASE_NAME" ] && [ -n "$$CMD_NAME" ]; then \
		UPDATE_CLI_GOLDEN=1 $(GO) test "$(INTERNAL_CLI_PATH)" -run "^Test(?i:$$CMD_NAME)CLI_RegressionCases/$$CASE_NAME$$"; \
	elif [ -n "$$CMD_NAME" ]; then \
		UPDATE_CLI_GOLDEN=1 $(GO) test "$(INTERNAL_CLI_PATH)" -run "^Test(?i:$$CMD_NAME)CLI_RegressionCases$$"; \
	else \
		UPDATE_CLI_GOLDEN=1 $(GO) test "$(INTERNAL_CLI_PATH)" -run "^Test.*CLI_RegressionCases$$"; \
	fi

.PHONY: build
build:
	mkdir -p $(BUILD_DIR)
	$(GO) build -trimpath -ldflags="-s -w" -o $(BUILD_DIR)/$(BINARY) $(PKG_MAIN)

.PHONY: build-windows
build-windows:
	mkdir -p $(BUILD_DIR)
	GOOS=windows GOARCH=amd64 $(GO) build -trimpath -ldflags="-s -w" -o $(BUILD_DIR)/$(BINARY).exe $(PKG_MAIN)

.PHONY: build-windows-arm64
build-windows-arm64:
	mkdir -p $(BUILD_DIR)
	GOOS=windows GOARCH=arm64 $(GO) build -trimpath -ldflags="-s -w" -o $(BUILD_DIR)/$(BINARY)-arm64.exe $(PKG_MAIN)

.PHONY: build-all
build-all: build build-windows build-windows-arm64
	mkdir -p $(BUILD_DIR)
	GOOS=darwin GOARCH=amd64 $(GO) build -trimpath -ldflags="-s -w" -o $(BUILD_DIR)/$(BINARY)-macos-amd64 $(PKG_MAIN)
	GOOS=darwin GOARCH=arm64 $(GO) build -trimpath -ldflags="-s -w" -o $(BUILD_DIR)/$(BINARY)-macos-arm64 $(PKG_MAIN)

.PHONY: version
version:
	@$(GO) run $(PKG_MAIN) --version

# Usage: make release-tag VERSION=1.2.3
.PHONY: release-tag
release-tag:
	@test -n "$(VERSION)" || (echo "VERSION is required (e.g. VERSION=1.2.3)" && exit 1)
	git tag -a "v$(VERSION)" -m "Release v$(VERSION)"
	git push origin "v$(VERSION)"

.PHONY: clean
clean:
	rm -rf $(BUILD_DIR) $(COVERAGE_OUT)

# Local fix workflow (uses LOCAL_DIR / _local/).
# Copies all .srt files from SRC into a timestamped snapshot directory.
# Usage: make fix-local-copy SRC=/path/to/subtitles
.PHONY: fix-local-copy
fix-local-copy:
	@SRC_DIR="$(SRC)"; \
	if [ -z "$$SRC_DIR" ]; then \
		echo "SRC is required (e.g. SRC=/path/to/subtitles)"; \
		exit 1; \
	fi; \
	if [ ! -d "$$SRC_DIR" ]; then \
		echo "SRC must be an existing directory: $$SRC_DIR"; \
		exit 1; \
	fi; \
	SRC_ABS="$$(cd "$$SRC_DIR" && pwd)"; \
	TIMESTAMP="$$(date +%Y%m%d%H%M%S)"; \
	DEST="$(LOCAL_DIR)/srt/source/$$TIMESTAMP"; \
	COUNT=0; \
	while IFS= read -r -d '' f; do \
		rel="$${f#$$SRC_ABS/}"; \
		mkdir -p "$$DEST/$$(dirname "$$rel")"; \
		cp "$$f" "$$DEST/$$rel"; \
		COUNT=$$((COUNT + 1)); \
	done < <(find "$$SRC_ABS" -type f -name '*.srt' -print0); \
	if [ "$$COUNT" -eq 0 ]; then \
		echo "No .srt files found under $$SRC_ABS"; \
		exit 1; \
	fi; \
	echo "Copied $$COUNT .srt file(s) to $$DEST"

# Runs fix on all .srt files under a source directory with mirrored output layout.
# Usage: make fix-local-run
#        make fix-local-run SOURCE=/path/to/source
#        make fix-local-run ARGS="--strip-hi --dry-run"
.PHONY: fix-local-run
fix-local-run: build
	@SOURCE_DIR="$(SOURCE)"; \
	if [ -z "$$SOURCE_DIR" ]; then \
		if command -v fzf >/dev/null 2>&1; then \
			SOURCE_NAME="$$(find "$(LOCAL_DIR)/srt/source" -mindepth 1 -maxdepth 1 -type d -exec basename {} \; 2>/dev/null | sort -r | fzf --prompt='Fix source> ' --height=40% --reverse --border --exit-0)"; \
			if [ -n "$$SOURCE_NAME" ]; then \
				SOURCE_DIR="$(LOCAL_DIR)/srt/source/$$SOURCE_NAME"; \
			fi; \
		fi; \
	fi; \
	if [ -z "$$SOURCE_DIR" ]; then \
		echo "SOURCE is required (e.g. SOURCE=$(LOCAL_DIR)/srt/source/20260720123000)"; \
		echo ""; \
		echo "Available snapshots:"; \
		find "$(LOCAL_DIR)/srt/source" -mindepth 1 -maxdepth 1 -type d -exec basename {} \; 2>/dev/null | sort -r; \
		echo ""; \
		echo "Tip: install fzf or pass SOURCE explicitly."; \
		exit 1; \
	fi; \
	if [ ! -d "$$SOURCE_DIR" ]; then \
		echo "SOURCE must be an existing directory: $$SOURCE_DIR"; \
		exit 1; \
	fi; \
	SOURCE_DIR="$$(cd "$$SOURCE_DIR" && pwd)"; \
	SOURCE_NAME="$$(basename "$$SOURCE_DIR")"; \
	OUTPUT_BASE="$(LOCAL_DIR)/srt/output/$$SOURCE_NAME"; \
	OUTPUT_DIR="$$OUTPUT_BASE"; \
	idx=0; \
	while [ -e "$$OUTPUT_DIR" ]; do \
		idx=$$((idx + 1)); \
		OUTPUT_DIR="$${OUTPUT_BASE}_$$idx"; \
	done; \
	mkdir -p "$$OUTPUT_DIR"; \
	LOG_FILE="$$OUTPUT_DIR/fix.log"; \
	: > "$$LOG_FILE"; \
	echo "=== fix-local-run $$(date -Iseconds) ===" | tee -a "$$LOG_FILE"; \
	echo "source: $$SOURCE_DIR" | tee -a "$$LOG_FILE"; \
	echo "args: --skip-backup --strip-style $(ARGS)" | tee -a "$$LOG_FILE"; \
	echo "" | tee -a "$$LOG_FILE"; \
	COUNT=0; \
	while IFS= read -r -d '' f; do \
		rel="$${f#$$SOURCE_DIR/}"; \
		out="$$OUTPUT_DIR/$$rel"; \
		mkdir -p "$$(dirname "$$out")"; \
		echo ">> $$rel" | tee -a "$$LOG_FILE"; \
		"$(BUILD_DIR)/$(BINARY)" fix -v --skip-backup --strip-style -o "$$out" $(ARGS) "$$f" 2>&1 | tee -a "$$LOG_FILE"; \
		echo "" | tee -a "$$LOG_FILE"; \
		COUNT=$$((COUNT + 1)); \
	done < <(find "$$SOURCE_DIR" -type f -name '*.srt' -print0); \
	if [ "$$COUNT" -eq 0 ]; then \
		echo "No .srt files found under $$SOURCE_DIR"; \
		exit 1; \
	fi; \
	show_path() { local f="$$1"; echo -n "$$f" ; if command -v wslpath >/dev/null 2>&1; then printf ' -> %s' $$(wslpath -w "$$f"); fi }; \
	echo "Processed $$COUNT .srt file(s)" | tee -a "$$LOG_FILE"; \
	echo "  source: $$(show_path "$$SOURCE_DIR")" | tee -a "$$LOG_FILE"; \
	echo "  output: $$(show_path "$$OUTPUT_DIR")" | tee -a "$$LOG_FILE"; \
	echo "  log:    $$(show_path "$$LOG_FILE")" | tee -a "$$LOG_FILE"

# =============================================================================
# Optional local targets (not tracked by git).
# Place `Makefile.local` next to this Makefile (same directory) for personal tasks.
# If the file does not exist, this include is silently ignored.
# =============================================================================
-include $(PROJECT_DIR)/Makefile.local