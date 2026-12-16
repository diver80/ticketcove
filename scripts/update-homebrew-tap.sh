#!/usr/bin/env bash
# Renders packaging/homebrew/{Casks,Formula}/ticketcove.rb from dist/SHA256SUMS.txt
# and optionally commits & pushes them to diver80/homebrew-tap.
set -euo pipefail

ROOT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${1:-$(cat "$ROOT_DIR/VERSION")}"
PUSH=false
for arg in "${@:2}"; do
  case "$arg" in
    --push) PUSH=true ;;
  esac
done

SUMS="$ROOT_DIR/dist/SHA256SUMS.txt"
sha_of() {
  local name="$1"
  if [[ -f "$SUMS" ]]; then
    awk -v f="$name" '$2 == f {print $1; exit}' "$SUMS"
  fi
}

DMG_NAME="ticketcove-${VERSION}.dmg"
SHA_DMG="$(sha_of "$DMG_NAME")"
if [[ -z "$SHA_DMG" && -f "$ROOT_DIR/dist/$DMG_NAME" ]]; then
  SHA_DMG="$(shasum -a 256 "$ROOT_DIR/dist/$DMG_NAME" | awk '{print $1}')"
fi
SHA_DMG="${SHA_DMG:-REPLACE_WITH_DMG_SHA256}"

SHA_DARWIN_ARM64="${SHA_DARWIN_ARM64:-$(sha_of "ticketcove-darwin-arm64")}"
SHA_DARWIN_AMD64="${SHA_DARWIN_AMD64:-$(sha_of "ticketcove-darwin-amd64")}"
SHA_LINUX_ARM64="${SHA_LINUX_ARM64:-$(sha_of "ticketcove-linux-arm64")}"
SHA_LINUX_AMD64="${SHA_LINUX_AMD64:-$(sha_of "ticketcove-linux-amd64")}"

SHA_DARWIN_ARM64="${SHA_DARWIN_ARM64:-REPLACE_WITH_DARWIN_ARM64_SHA256}"
SHA_DARWIN_AMD64="${SHA_DARWIN_AMD64:-REPLACE_WITH_DARWIN_AMD64_SHA256}"
SHA_LINUX_ARM64="${SHA_LINUX_ARM64:-REPLACE_WITH_LINUX_ARM64_SHA256}"
SHA_LINUX_AMD64="${SHA_LINUX_AMD64:-REPLACE_WITH_LINUX_AMD64_SHA256}"

mkdir -p "$ROOT_DIR/packaging/homebrew/Casks" "$ROOT_DIR/packaging/homebrew/Formula"

cat > "$ROOT_DIR/packaging/homebrew/Casks/ticketcove.rb" <<EOF
cask "ticketcove" do
  version "${VERSION}"
  sha256 "${SHA_DMG}"

  url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-#{version}.dmg"
  name "TicketCove"
  desc "Unified Kanban board & menu-bar companion for Jira and ServiceNow"
  homepage "https://diver80.github.io/ticketcove/"

  depends_on macos: :ventura

  app "TicketCove.app"
  binary "#{appdir}/TicketCove.app/Contents/MacOS/TicketCove", target: "ticketcove"

  postflight_steps do
    run "/usr/bin/xattr",
        args:           ["-dr", "com.apple.quarantine", "{{appdir}}/TicketCove.app"],
        writable_paths: ["TicketCove.app"],
        writable_base:  :appdir,
        must_succeed:   false
  end

  zap trash: [
    "~/Library/Application Support/ticketcove",
    "~/Library/Caches/ticketcove",
    "~/Library/Preferences/dev.ticketcove.app.plist",
  ]

  caveats <<~EOS
    TicketCove is ad-hoc signed (not notarized). If macOS still blocks the first launch, run:
      xattr -dr com.apple.quarantine /Applications/TicketCove.app
  EOS
end
EOF

cat > "$ROOT_DIR/packaging/homebrew/Formula/ticketcove.rb" <<EOF
class Ticketcove < Formula
  desc "Unified Kanban board & menu-bar companion for Jira and ServiceNow"
  homepage "https://diver80.github.io/ticketcove/"
  version "${VERSION}"
  license "MIT"

  on_macos do
    if Hardware::CPU.arm?
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-darwin-arm64"
      sha256 "${SHA_DARWIN_ARM64}"
    else
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-darwin-amd64"
      sha256 "${SHA_DARWIN_AMD64}"
    end
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-linux-arm64"
      sha256 "${SHA_LINUX_ARM64}"
    else
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-linux-amd64"
      sha256 "${SHA_LINUX_AMD64}"
    end
  end

  def install
    bin.install Dir["ticketcove-*"].first => "ticketcove"
  end

  def caveats
    if OS.mac?
      <<~EOS
        For the macOS TicketCove.app bundle (menu bar icons, notifications, Dock icon),
        prefer the Homebrew Cask instead:
          brew install --cask diver80/tap/ticketcove
      EOS
    end
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/ticketcove --version")
  end
end
EOF

echo "==> Rendered Homebrew Cask & Formula under packaging/homebrew/"

if [[ "$PUSH" == "true" ]]; then
  TMP_TAP="$(mktemp -d)"
  trap 'rm -rf "$TMP_TAP"' EXIT
  gh repo clone diver80/homebrew-tap "$TMP_TAP" -- --depth=1
  cp "$ROOT_DIR/packaging/homebrew/Casks/ticketcove.rb" "$TMP_TAP/Casks/ticketcove.rb"
  cp "$ROOT_DIR/packaging/homebrew/Formula/ticketcove.rb" "$TMP_TAP/Formula/ticketcove.rb"
  (
    cd "$TMP_TAP"
    git add Casks/ticketcove.rb Formula/ticketcove.rb
    if git diff --cached --quiet; then
      echo "==> diver80/homebrew-tap already up to date."
    else
      git commit -m "ticketcove ${VERSION}"
      git push origin main
      echo "==> Pushed ticketcove ${VERSION} to diver80/homebrew-tap."
    fi
  )
fi
