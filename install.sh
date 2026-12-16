#!/usr/bin/env bash
set -euo pipefail

# Standalone installer for TicketCove (macOS & Linux).

ROOT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
PREFIX="${TICKETCOVE_PREFIX:-$HOME/.local/bin}"
BIN_PATH="$PREFIX/ticketcove"
APP_DIR="${TICKETCOVE_APP_DIR:-/Applications}"
APP_PATH="$APP_DIR/TicketCove.app"
VERSION="$(cat "$ROOT_DIR/VERSION" 2>/dev/null || echo "0.1.0")"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

if [[ "$OS" == "darwin" ]]; then
  PREBUILT_APP=""
  if [[ -d "$ROOT_DIR/dist/TicketCove.app" ]]; then
    PREBUILT_APP="$ROOT_DIR/dist/TicketCove.app"
  elif command -v go >/dev/null 2>&1; then
    exec "$ROOT_DIR/build.sh" install --skip-tests
  fi
  if [[ -n "$PREBUILT_APP" ]]; then
    echo "==> Installing macOS app: $PREBUILT_APP -> $APP_PATH"
    mkdir -p "$APP_DIR"
    rm -rf "$APP_PATH"
    cp -R "$PREBUILT_APP" "$APP_PATH"
    xattr -dr com.apple.quarantine "$APP_PATH" 2>/dev/null || true
  else
    echo "Neither dist/TicketCove.app nor Go found." >&2
    exit 1
  fi
else
  mkdir -p "$PREFIX"
  PREBUILT="$ROOT_DIR/dist/ticketcove-${OS}-${ARCH}"
  if [[ -x "$PREBUILT" ]]; then
    echo "==> Installing binary: $PREBUILT -> $BIN_PATH"
    rm -f "$BIN_PATH"
    cp "$PREBUILT" "$BIN_PATH"
    chmod +x "$BIN_PATH"
  elif command -v go >/dev/null 2>&1; then
    echo "==> Building ticketcove ($VERSION) locally to $BIN_PATH..."
    rm -f "$BIN_PATH"
    (cd "$ROOT_DIR" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o "$BIN_PATH" ./cmd/ticketcove)
  else
    echo "Neither prebuilt binary ($PREBUILT) nor Go found." >&2
    exit 1
  fi
fi

echo ""
echo "Done! Launch TicketCove:"
if [[ "$OS" == "darwin" ]]; then
  echo "  open \"$APP_PATH\""
else
  echo "  $BIN_PATH"
fi
echo "To remove anytime: ./uninstall.sh"
