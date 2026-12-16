class Ticketcove < Formula
  desc "Unified Kanban board & menu-bar companion for Jira and ServiceNow"
  homepage "https://diver80.github.io/ticketcove/"
  version "0.1.1"
  license "MIT"

  on_macos do
    if Hardware::CPU.arm?
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-darwin-arm64"
      sha256 "4c428f0c2173ac4cdc41d35941950a73ecfba813f2e3400f9a92b107de01b24b"
    else
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-darwin-amd64"
      sha256 "79fed49974883308ed18c4bb193c1f665136ed032e486e93e487817947c94842"
    end
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-linux-arm64"
      sha256 "274cd8ef2a742671ba3401d01bd40fc79df5fdd6b81a634dc849fb6e5b7a34f1"
    else
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-linux-amd64"
      sha256 "8e94f9745c664a70f9c366a1d290ed9b9e3bf777a6343b4bd867115254ceec8a"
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
