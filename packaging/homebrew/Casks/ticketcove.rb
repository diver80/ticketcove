cask "ticketcove" do
  version "0.1.1"
  sha256 "a9c2238e1c27866e328c5c3f750cceddb3b71e4883ef4adc68e721b7d4b4790e"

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
