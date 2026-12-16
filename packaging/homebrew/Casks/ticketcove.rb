cask "ticketcove" do
  version "0.1.0"
  sha256 "d2ffa32112f9ded9681cf5c5fbec5ddc92c365e6aa808e983005b4cc37021b50"

  url "https://github.com/diver80/ticketcove/releases/download/v#{version}/ticketcove-#{version}.dmg"
  name "TicketCove"
  desc "Unified Kanban board & menu-bar companion for Jira and ServiceNow"
  homepage "https://github.com/diver80/ticketcove"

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
