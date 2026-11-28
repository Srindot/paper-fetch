#!/usr/bin/env bash
# Installs fetchpaper. Works from any directory, under bash or zsh.

set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)
SRC="$SCRIPT_DIR/fetchpaper.sh"

if [ ! -f "$SRC" ]; then
    echo "❌ Could not find fetchpaper.sh next to this installer ($SCRIPT_DIR)."
    exit 1
fi

# --- Dependency check ---
MISSING=""
for cmd in wget curl jq file pdftotext exiftool; do
    command -v "$cmd" >/dev/null 2>&1 || MISSING="$MISSING $cmd"
done
if [ -n "$MISSING" ]; then
    echo "⚠️  Missing required commands:$MISSING"
    echo "    Debian/Ubuntu: sudo apt install -y wget curl jq file poppler-utils libimage-exiftool-perl"
    echo "    Fedora:        sudo dnf install -y wget curl jq file poppler-utils perl-Image-ExifTool"
    echo "    Arch:          sudo pacman -S --needed wget curl jq file poppler perl-image-exiftool"
    echo
fi

# --- Pick an install directory ---
# Prefer /usr/local/bin; fall back to ~/.local/bin when sudo is unavailable.
if [ -w /usr/local/bin ]; then
    INSTALL_DIR="/usr/local/bin"
    SUDO=""
elif command -v sudo >/dev/null 2>&1; then
    INSTALL_DIR="/usr/local/bin"
    SUDO="sudo"
else
    INSTALL_DIR="$HOME/.local/bin"
    SUDO=""
    mkdir -p "$INSTALL_DIR"
fi

echo "Installing fetchpaper to $INSTALL_DIR ..."
$SUDO install -m 755 "$SRC" "$INSTALL_DIR/fetchpaper"

# --- Make sure the install dir is on PATH, for both bash and zsh ---
case ":$PATH:" in
    *":$INSTALL_DIR:"*) ON_PATH=1 ;;
    *) ON_PATH=0 ;;
esac

if [ "$ON_PATH" -eq 0 ]; then
    LINE="export PATH=\"$INSTALL_DIR:\$PATH\""
    for RC in "$HOME/.bashrc" "$HOME/.zshrc"; do
        # Only touch an rc file that already exists, or that matches the current shell.
        if [ -f "$RC" ]; then
            if ! grep -Fqs "$INSTALL_DIR" "$RC"; then
                {
                    echo ""
                    echo "# Added by paper-fetch installer"
                    echo "$LINE"
                } >> "$RC"
                echo "→ Added $INSTALL_DIR to PATH in $RC"
            fi
        fi
    done
    echo "⚠️  Restart your shell (or run: $LINE) to pick up the change."
fi

echo "Done!! Try: fetchpaper https://arxiv.org/abs/2401.00001"
