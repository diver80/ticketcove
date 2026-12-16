#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
DIST_DIR="$ROOT_DIR/dist"
VERSION="${VERSION:-$(cat "$ROOT_DIR/VERSION")}"
MYGO_VERSION="${MYGO_VERSION:-$(cd "$ROOT_DIR" && go list -m -f '{{.Version}}' github.com/egoist/mygo 2>/dev/null || true)}"
MYGO_VERSION="${MYGO_VERSION:-v1.0.0-beta.13}"

BUILD_PACKAGES=false
BUILD_UNIVERSAL=false
BUILD_ANDROID=false
SKIP_TESTS=false
INSTALL_LOCAL=false

usage() {
  cat <<EOF
TicketCove Multi-Platform Build Script (mygo ${MYGO_VERSION})

Usage: ./build.sh [install] [options]
  install        Build native macOS app bundle and install directly to /Applications
  --packages     Build platform installers/packages via mygo build
                 (macOS .dmg, Linux .tar.gz/.deb/.rpm/PKGBUILD, Windows .exe)
  --universal    Build macOS Universal binary (darwin/universal .app + .dmg)
  --android      Build Android APK/AAB (android/arm64) for Obtainium via mygo build
  --skip-tests   Skip 'go test ./...'
  -h, --help     Show this help
EOF
}

for arg in "$@"; do
  case "$arg" in
    install)      INSTALL_LOCAL=true ;;
    --packages)   BUILD_PACKAGES=true ;;
    --universal)  BUILD_UNIVERSAL=true ;;
    --android)    BUILD_ANDROID=true ;;
    --skip-tests) SKIP_TESTS=true ;;
    -h|--help)    usage; exit 0 ;;
    *)
      echo "Unknown option: $arg" >&2
      usage >&2
      exit 1
      ;;
  esac
done

if [[ "$SKIP_TESTS" != "true" ]]; then
  echo "==> Running Go unit tests..."
  (cd "$ROOT_DIR" && go test ./...)
fi

# Fast path: build host macOS .app and install to /Applications
if [[ "$INSTALL_LOCAL" == "true" ]]; then
  if [[ "$(uname -s)" != "Darwin" ]]; then
    exec "$ROOT_DIR/install.sh"
  fi
  HOST_ARCH="$(uname -m)"
  case "$HOST_ARCH" in
    x86_64|amd64) HOST_ARCH="amd64" ;;
    arm64|aarch64) HOST_ARCH="arm64" ;;
  esac
  MAC_PLATFORM="darwin/${HOST_ARCH}"
  MAC_OUT_SUB="darwin-${HOST_ARCH}"
  rm -rf "$DIST_DIR/TicketCove.app" "$DIST_DIR/${MAC_OUT_SUB}"
  mkdir -p "$DIST_DIR"

  echo "==> Building TicketCove.app (${MAC_PLATFORM}, v${VERSION}) via mygo@${MYGO_VERSION}..."
  (cd "$ROOT_DIR" && MYGO_LDFLAGS="-X main.version=${VERSION}" \
    go run "github.com/egoist/mygo/cmd/mygo@${MYGO_VERSION}" build \
      -platform "${MAC_PLATFORM}" -skip-dmg -o "$DIST_DIR")

  cp -R "$DIST_DIR/${MAC_OUT_SUB}/TicketCove.app" "$DIST_DIR/TicketCove.app"
  rm -rf "$DIST_DIR/${MAC_OUT_SUB}"

  APP_VERSION="$("$DIST_DIR/TicketCove.app/Contents/MacOS/TicketCove" --version 2>/dev/null || true)"
  if [[ "$APP_VERSION" != "ticketcove ${VERSION}" ]]; then
    echo "TicketCove.app reports '$APP_VERSION', expected 'ticketcove ${VERSION}'" >&2
    exit 1
  fi

  APP_DIR="${TICKETCOVE_APP_DIR:-/Applications}"
  APP_PATH="$APP_DIR/TicketCove.app"
  echo "==> Installing to $APP_PATH..."
  mkdir -p "$APP_DIR"
  rm -rf "$APP_PATH"
  cp -R "$DIST_DIR/TicketCove.app" "$APP_PATH"
  xattr -dr com.apple.quarantine "$APP_PATH" 2>/dev/null || true
  echo "==> Installed: $APP_PATH ($APP_VERSION)"
  exit 0
fi

rm -rf "$DIST_DIR"
mkdir -p "$DIST_DIR"

TARGETS=(
  "darwin/arm64"
  "darwin/amd64"
  "linux/amd64"
  "linux/arm64"
  "windows/amd64"
  "windows/arm64"
)

echo "==> Cross-compiling TicketCove ($VERSION) for Desktop platforms..."
for target in "${TARGETS[@]}"; do
  GOOS="${target%/*}"
  GOARCH="${target#*/}"
  EXE=""
  if [[ "$GOOS" == "windows" ]]; then
    EXE=".exe"
  fi
  OUT_NAME="ticketcove-${GOOS}-${GOARCH}${EXE}"
  echo "  - building $OUT_NAME"
  (cd "$ROOT_DIR" && CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" \
    -o "$DIST_DIR/$OUT_NAME" ./cmd/ticketcove)
done

if [[ "$(uname -s)" == "Darwin" ]]; then
  HOST_ARCH="$(uname -m)"
  case "$HOST_ARCH" in
    x86_64|amd64) HOST_ARCH="amd64" ;;
    arm64|aarch64) HOST_ARCH="arm64" ;;
  esac

  MAC_PLATFORM="darwin/${HOST_ARCH}"
  MAC_OUT_SUB="darwin-${HOST_ARCH}"
  DMG_FLAG="-skip-dmg"
  if [[ "$BUILD_UNIVERSAL" == "true" ]]; then
    MAC_PLATFORM="darwin/universal"
    MAC_OUT_SUB="darwin-universal"
    DMG_FLAG=""
  elif [[ "$BUILD_PACKAGES" == "true" ]]; then
    DMG_FLAG=""
  fi

  echo "==> Building macOS .app bundle (${MAC_PLATFORM}) via mygo@${MYGO_VERSION}..."
  (cd "$ROOT_DIR" && MYGO_LDFLAGS="-X main.version=${VERSION}" \
    go run "github.com/egoist/mygo/cmd/mygo@${MYGO_VERSION}" build \
      -platform "${MAC_PLATFORM}" ${DMG_FLAG} -o "$DIST_DIR")

  rm -rf "$DIST_DIR/TicketCove.app"
  cp -R "$DIST_DIR/${MAC_OUT_SUB}/TicketCove.app" "$DIST_DIR/TicketCove.app"
  if compgen -G "$DIST_DIR/${MAC_OUT_SUB}/*.dmg" >/dev/null 2>&1; then
    mv "$DIST_DIR/${MAC_OUT_SUB}"/*.dmg "$DIST_DIR/"
  fi
  rm -rf "$DIST_DIR/${MAC_OUT_SUB}"

  APP_VERSION="$("$DIST_DIR/TicketCove.app/Contents/MacOS/TicketCove" --version 2>/dev/null || true)"
  if [[ "$APP_VERSION" != "ticketcove ${VERSION}" ]]; then
    echo "TicketCove.app reports '$APP_VERSION', expected 'ticketcove ${VERSION}'" >&2
    exit 1
  fi
  (cd "$DIST_DIR" && ditto -c -k --keepParent TicketCove.app "TicketCove-${MAC_OUT_SUB}.zip")
fi

if [[ "$BUILD_PACKAGES" == "true" ]]; then
  echo "==> Building Linux (.tar.gz/.deb/.rpm/PKGBUILD) & Windows packages via mygo@${MYGO_VERSION}..."
  (cd "$ROOT_DIR" && MYGO_LDFLAGS="-X main.version=${VERSION}" \
    go run "github.com/egoist/mygo/cmd/mygo@${MYGO_VERSION}" build \
      -platform "linux/amd64,linux/arm64,windows/amd64,windows/arm64" -skip-installer -o "$DIST_DIR/packages")
fi

if [[ "$BUILD_ANDROID" == "true" ]]; then
  DEFAULT_ANDROID_SDK="$HOME/Android/Sdk"
  if [[ "$(uname -s)" == "Darwin" ]]; then
    DEFAULT_ANDROID_SDK="$HOME/Library/Android/sdk"
  fi
  ANDROID_SDK="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-$DEFAULT_ANDROID_SDK}}"
  NDK_DIR="${ANDROID_NDK_HOME:-${ANDROID_NDK_ROOT:-}}"
  if [[ -z "$NDK_DIR" && -d "$ANDROID_SDK/ndk" ]]; then
    NDK_DIR="$(ls -1d "$ANDROID_SDK"/ndk/* 2>/dev/null | sort -V | tail -n 1 || true)"
  fi
  if [[ -z "$NDK_DIR" || ! -d "$NDK_DIR" ]]; then
    echo "ERROR: Android NDK not found (SDK: ${ANDROID_SDK})." >&2
    exit 1
  fi
  KEYSTORE="$ROOT_DIR/.signing/android-release.jks"
  if [[ ! -f "$KEYSTORE" ]]; then
    echo "ERROR: Android release keystore missing: $KEYSTORE" >&2
    echo "Create or symlink a keystore there so Obtainium updates keep a consistent signature." >&2
    exit 1
  fi
  if [[ -z "${MYGO_ANDROID_KEYSTORE_PASSWORD:-}" ]] && command -v security >/dev/null 2>&1; then
    MYGO_ANDROID_KEYSTORE_PASSWORD="$(security find-generic-password -s ticketcove-android-keystore -w 2>/dev/null || security find-generic-password -s mailcove-android-keystore -w 2>/dev/null || true)"
  fi
  if [[ -z "${MYGO_ANDROID_KEYSTORE_PASSWORD:-}" ]]; then
    echo "ERROR: set MYGO_ANDROID_KEYSTORE_PASSWORD (or Keychain item ticketcove-android-keystore / mailcove-android-keystore)." >&2
    exit 1
  fi
  export MYGO_ANDROID_KEYSTORE_PASSWORD
  echo "==> Building Android (${ANDROID_PLATFORMS:-android/arm64}) via mygo@${MYGO_VERSION}..."
  (cd "$ROOT_DIR" && ANDROID_NDK_HOME="$NDK_DIR" MYGO_LDFLAGS="-X main.version=${VERSION}" \
    go run "github.com/egoist/mygo/cmd/mygo@${MYGO_VERSION}" build \
      -platform "${ANDROID_PLATFORMS:-android/arm64}" -o "$DIST_DIR/android")
fi

echo "==> Writing SHA256 checksums..."
shopt -s nullglob
ASSETS=()
for f in "$DIST_DIR"/ticketcove-* "$DIST_DIR"/TicketCove-*.zip; do
  [[ -f "$f" ]] && ASSETS+=("$(basename "$f")")
done
for sub in packages android; do
  if [[ -d "$DIST_DIR/$sub" ]]; then
    while IFS= read -r -d '' f; do
      ASSETS+=("${f#"$DIST_DIR"/}")
    done < <(find "$DIST_DIR/$sub" -type f -print0 | sort -z)
  fi
done
shopt -u nullglob
if [[ ${#ASSETS[@]} -gt 0 ]]; then
  if command -v shasum >/dev/null 2>&1; then
    (cd "$DIST_DIR" && shasum -a 256 "${ASSETS[@]}" > SHA256SUMS.txt)
  elif command -v sha256sum >/dev/null 2>&1; then
    (cd "$DIST_DIR" && sha256sum "${ASSETS[@]}" > SHA256SUMS.txt)
  fi
fi

echo "==> Build complete:"
ls -lh "$DIST_DIR"
