class Ticketcove < Formula
  desc "Unified Kanban board & menu-bar companion for Jira and ServiceNow"
  homepage "https://github.com/diver80/ticketcove"
  version "0.1.0"
  license "MIT"

  on_macos do
    if Hardware::CPU.arm?
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-darwin-arm64"
      sha256 "REPLACE_WITH_DARWIN_ARM64_SHA256"
    else
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-darwin-amd64"
      sha256 "REPLACE_WITH_DARWIN_AMD64_SHA256"
    end
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-linux-arm64"
      sha256 "REPLACE_WITH_LINUX_ARM64_SHA256"
    else
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-linux-amd64"
      sha256 "REPLACE_WITH_LINUX_AMD64_SHA256"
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
