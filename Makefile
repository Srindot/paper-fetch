BINARY := fetchpaper
# Per-user by default. For a system-wide install:  sudo make install PREFIX=/usr/local
PREFIX ?= $(HOME)/.local
DESTDIR ?=

.PHONY: build test test-extension install install-system uninstall clean cross

build:
	go build -o $(BINARY) ./cmd/fetchpaper

test:
	go test ./...

# The extension's pure logic, checked without a browser. Needs gjs
# (gjs-console); anything touching chrome.* or the DOM is not covered.
test-extension:
	@command -v gjs >/dev/null && gjs extension/check.js || \
		echo "gjs not installed; skipping extension checks"

install: build
	install -D -m755 $(BINARY) $(DESTDIR)$(PREFIX)/bin/$(BINARY)
	@echo "Installed to $(DESTDIR)$(PREFIX)/bin/$(BINARY)"
	@command -v $(BINARY) >/dev/null || echo "Add $(DESTDIR)$(PREFIX)/bin to your PATH"
	@# A copy earlier in PATH would shadow what was just installed, which is how
	@# a stale build survives an upgrade without anyone noticing.
	@found="$$(command -v $(BINARY) 2>/dev/null)"; \
	if [ -n "$$found" ] && [ "$$found" != "$(DESTDIR)$(PREFIX)/bin/$(BINARY)" ]; then \
		echo "warning: $$found comes first in PATH and will be used instead"; \
	fi

# Replaces any older install, including the legacy shell script.
#
# Deliberately does not depend on `build`: this target is run under sudo, and
# compiling as root leaves root-owned files in the repo and the Go build cache.
#   make build && sudo make install-system
install-system:
	@test -x $(BINARY) || { echo "run 'make build' first, as yourself — not under sudo"; exit 1; }
	install -D -m755 $(BINARY) /usr/local/bin/$(BINARY)
	@echo "Installed to /usr/local/bin/$(BINARY)"

uninstall:
	rm -f $(DESTDIR)$(PREFIX)/bin/$(BINARY)
	@echo "Removed $(DESTDIR)$(PREFIX)/bin/$(BINARY)"

# One codebase, both platforms. This is what replaces the duplicated
# shell and PowerShell implementations.
cross:
	GOOS=linux   GOARCH=amd64 go build -o dist/$(BINARY)-linux-amd64 ./cmd/fetchpaper
	GOOS=darwin  GOARCH=arm64 go build -o dist/$(BINARY)-darwin-arm64 ./cmd/fetchpaper
	GOOS=windows GOARCH=amd64 go build -o dist/$(BINARY)-windows-amd64.exe ./cmd/fetchpaper

clean:
	rm -f $(BINARY)
	rm -rf dist
