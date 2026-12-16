class Ticketcove < Formula
  desc "Unified Kanban board & menu-bar companion for Jira and ServiceNow"
  homepage "https://github.com/diver80/ticketcove"
  version "0.1.0"
  license "MIT"

  on_macos do
    if Hardware::CPU.arm?
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-darwin-arm64"
      sha256 "7400b259554c96894eb4c9d094893f9d35819bc0e176666c80e48b62132a58a5"
    else
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-darwin-amd64"
      sha256 "e19c13561e921be10ec11e54af037d8badc5213fd981647a7588109bfa52a501"
    end
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-linux-arm64"
      sha256 "2bd20e54ebb9084f9057313880ad826af627dced977c56c9fa5fa89d8815d80c"
    else
      url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-linux-amd64"
      sha256 "9d76169eaef318ce69b280b7208532f0566c0cfb9f8c523dee4628038963c756"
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
