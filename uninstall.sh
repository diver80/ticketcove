#!/usr/bin/env bash
set -euo pipefail

PURGE=false
for arg in "$@"; do
  case "$arg" in
    --purge) PURGE=true ;;
    -h|--help)
      echo "Usage: ./uninstall.sh [--purge]"
      echo "  (default)  Removes TicketCove.app and CLI binary, keeping config & changelog."
      echo "  --purge    Also deletes config.json, changelog.json, and caches."
      exit 0
      ;;
    *)
      echo "Unknown option: $arg" >&2
      exit 1
      ;;
  esac
done

PREFIX="${TICKETCOVE_PREFIX:-$HOME/.local/bin}"
APP_DIR="${TICKETCOVE_APP_DIR:-/Applications}"

echo "==> Removing TicketCove..."
rm -f "$PREFIX/ticketcove"
rm -rf "$APP_DIR/TicketCove.app" "$HOME/Applications/TicketCove.app"

if [[ "$PURGE" == "true" ]]; then
  echo "==> Removing config, changelog and caches (--purge)..."
  rm -rf \
    "$HOME/Library/Application Support/ticketcove" \
    "$HOME/Library/Caches/ticketcove" \
    "$HOME/Library/Preferences/dev.ticketcove.app.plist" \
    "$HOME/.config/ticketcove" \
    "$HOME/.local/share/ticketcove"
else
  echo "Note: user config & changelog were kept. Run './uninstall.sh --purge' to remove them."
fi

echo "TicketCove removed."
