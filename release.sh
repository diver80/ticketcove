#!/usr/bin/env bash
# Publishes the version in ./VERSION: builds and tests, tags, pushes, creates the
# GitHub release with Desktop binaries, macOS Universal .dmg/.zip (Homebrew Cask),
# and signed Android .apk (Obtainium), then updates diver80/homebrew-tap.
set -euo pipefail

ROOT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT_DIR"
VERSION="$(cat VERSION)"
TAG="v$VERSION"
REPO="diver80/ticketcove"
PUSH_TAP=false

for arg in "$@"; do
  case "$arg" in
    --push-tap) PUSH_TAP=true ;;
    -h|--help)
      echo "Usage: ./release.sh [--push-tap]"
      echo "  --push-tap  Automatically commit & push Casks/ticketcove.rb and Formula/ticketcove.rb to diver80/homebrew-tap"
      exit 0
      ;;
    *) echo "Unknown option: $arg" >&2; exit 1 ;;
  esac
done

if [[ -n "$(git status --porcelain)" ]]; then
  echo "Working tree not clean – commit first." >&2
  exit 1
fi
if [[ "$(git rev-parse --abbrev-ref HEAD)" != "main" ]]; then
  echo "Releases are cut from main." >&2
  exit 1
fi
if git rev-parse "$TAG" >/dev/null 2>&1; then
  echo "Tag $TAG exists already – bump VERSION and mygo.json." >&2
  exit 1
fi

BUILD_FLAGS=(--universal)
if [[ -f "$ROOT_DIR/.signing/android-release.jks" ]] && \
   [[ -n "${ANDROID_NDK_HOME:-}" || -d "${ANDROID_HOME:-$HOME/Library/Android/sdk}/ndk" || -d "$HOME/Android/Sdk/ndk" ]]; then
  BUILD_FLAGS+=(--android)
fi

VERSION="$VERSION" ./build.sh "${BUILD_FLAGS[@]}"

git tag -a "$TAG" -m "TicketCove $VERSION"
git push origin main "$TAG"

shopt -s nullglob
ASSETS=(
  dist/ticketcove-*
  dist/TicketCove-*.zip
  dist/*.dmg
  dist/android/*.apk
  dist/android/*.aab
  dist/android/*/*.apk
  dist/android/*/*.aab
  dist/packages/*/*
  dist/SHA256SUMS.txt
)
shopt -u nullglob

gh release create "$TAG" "${ASSETS[@]}" \
  --repo "$REPO" \
  --title "TicketCove $VERSION" \
  --generate-notes

TAP_FLAGS=()
if [[ "$PUSH_TAP" == "true" ]]; then
  TAP_FLAGS+=(--push)
fi
./scripts/update-homebrew-tap.sh "$VERSION" "${TAP_FLAGS[@]}"
