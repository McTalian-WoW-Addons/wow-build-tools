# Define the output directory and binary name
# Local builds land outside dist/ so they don't drift the binary CI commits there on release.
OUTPUT_DIR := .local-dist
BINARY_NAME := wow-build-tools

# Install location for `make install` (binary lands in $(PREFIX)/bin)
PREFIX ?= $(HOME)/.local
# Optional Windows-side install dir for `make release` (WSL), e.g.
#   make release WINDOWS_BIN_DIR=/mnt/c/Users/<user>/bin
WINDOWS_BIN_DIR ?=

# Build for the host only
build:
	mkdir -p $(OUTPUT_DIR)
	go build -o $(OUTPUT_DIR)/$(BINARY_NAME)

# Cross-compile the Windows binary
build-windows:
	mkdir -p $(OUTPUT_DIR)
	GOARCH=amd64 GOOS=windows go build -o $(OUTPUT_DIR)/$(BINARY_NAME).exe

# Define the clean command
clean:
	rm -rf $(OUTPUT_DIR)

# Define the run command
run: build
	./$(OUTPUT_DIR)/$(BINARY_NAME)

# Install the host build to $(PREFIX)/bin, plus a `wbt` short-name symlink
install: build
	mkdir -p $(PREFIX)/bin
	install -m 755 $(OUTPUT_DIR)/$(BINARY_NAME) $(PREFIX)/bin/$(BINARY_NAME)
	ln -sf $(BINARY_NAME) $(PREFIX)/bin/wbt
	@echo "Installed $(PREFIX)/bin/$(BINARY_NAME) (and wbt symlink)"
	@case ":$$PATH:" in *":$(PREFIX)/bin:"*) ;; *) echo "Note: $(PREFIX)/bin is not on your PATH";; esac

# install, plus the Windows binary when WINDOWS_BIN_DIR is set (WSL)
release: install
ifneq ($(WINDOWS_BIN_DIR),)
release: build-windows
	@cp -f $(OUTPUT_DIR)/$(BINARY_NAME).exe $(WINDOWS_BIN_DIR)/$(BINARY_NAME).exe
	@echo "Installed $(WINDOWS_BIN_DIR)/$(BINARY_NAME).exe"
endif

tools:
	@echo "Installing Go tools..."
	@cat go.tools | xargs -n1 go install -v
	@echo "Checking for jq (required by scripts/test.sh)..."
	@if command -v jq >/dev/null 2>&1; then \
		echo "✓ jq is already installed"; \
		echo "✓ Tools installed"; \
	else \
		echo "✗ jq not found on PATH."; \
		echo "  jq is required by scripts/test.sh."; \
		echo "  Please install jq using your package manager, for example:"; \
		echo "    macOS (Homebrew):   brew install jq"; \
		echo "    Debian/Ubuntu:      sudo apt-get update && sudo apt-get install -y jq"; \
		echo "    Fedora/RHEL/CentOS: sudo dnf install -y jq"; \
		echo "    Arch Linux:         sudo pacman -S jq"; \
		echo "    Windows (choco):    choco install jq"; \
		echo "    Windows (scoop):    scoop install jq"; \
		exit 1; \
	fi

CC_THRESHOLD = 10

test:
	@CC_THRESHOLD=$(CC_THRESHOLD) ./scripts/test.sh

# Define the default target
.PHONY: all build build-windows install release clean run tools test
all: build
