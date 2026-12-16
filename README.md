# TicketCove

One native desktop & Android workspace for tickets across multiple **Jira** (Cloud & Data Center) and **ServiceNow** instances, built in Go on [mygo](https://mygo.run) in the visual family of [MailCove](https://github.com/diver80/mailcove).

🌐 **Website (EN / DE):** [diver80.github.io/ticketcove](https://diver80.github.io/ticketcove/)

## Features

- **Unified Kanban Board:** Open / WIP / Done columns across all configured sources, with colored source filter chips, instant search, and sorting (source order, updated, priority, status).
- **Flexible Authentication per Source:**
  - **Jira API Token** (Cloud Basic Auth or Data Center Bearer PAT) directly over Go HTTP, or
  - **Browser Session** (Jira or ServiceNow) inside a persistent per-source web view (`mygo.NewSession`) — SSO & MFA supported without needing an OAuth client.
- **Per-Instance Menu Bar Icons & Flyout:** Each source gets its own color-coded beacon icon + active ticket count in the menu bar (toggleable per source). Clicking an icon opens a compact quick-access flyout pre-filtered to that instance; **`⌥⌘J`** toggles the flyout globally from any app.
- **Embedded Ticket View:** Opens tickets inline with Jira navigation headers stripped (optional) and one-click **Copy key**, **Copy link**, **Copy branch**, and **Open ↗** actions.
- **Changes & Comments Tab:** Tracks Jira status/field changes, new/edited comments, `@mentions`, and tickets entering/leaving your filter — works for both API-token and browser-session Jira sources, with unread badges and desktop notifications.
- **Atlassian Cloud Live Status:** Built-in status monitor for Jira Software, JSM, Confluence, Bitbucket, Migrations, Analytics, Rovo, and Rovo Dev.
- **MailCove & Omarchy Themes:** Includes all 24 MailCove palettes (*Diver*, *Diver Light*, *Tokyo Night*, *Catppuccin Mocha/Latte*, *Nord*, *Gruvbox*, *Kanagawa*, *Rosé Pine*, *Everforest*, *Osaka Jade*, …) plus *Auto (System / Omarchy)* and *Omarchy Live* (`colors.toml`).
- **Encrypted LAN QR Config Sync:** One-shot, 3-minute AES-256-GCM transfer (`ticketcove-pair://`) over your local Wi-Fi to move sources, API tokens, and themes between Desktop and Android (including live in-app camera QR scanner on mobile).
- **Zero-Friction Migration:** On first launch without an existing `ticketcove/config.json`, TicketCove reads `~/.jira-quick-access/config.json` (read-only) to import your existing Jira instances and preferences.

## Installation

### Homebrew (macOS & Linux)

```sh
# macOS App Bundle (recommended — menu bar icons, notifications, Dock icon)
brew install --cask diver80/tap/ticketcove

# CLI / Linux binary
brew install diver80/tap/ticketcove
```

### Android (Obtainium)

Releases built with `./build.sh --android` attach a signed APK that [Obtainium](https://github.com/ImranR98/Obtainium) installs and updates directly from GitHub:

1. Install Obtainium from its [releases page](https://github.com/ImranR98/Obtainium/releases).
2. Tap **Add App**, enter `https://github.com/diver80/ticketcove`, tap **Add**, then **Install**.
3. Obtainium automatically checks GitHub Releases for updates.

### Local Build & Install

```sh
# Build macOS .app bundle and install to /Applications/TicketCove.app
./build.sh install

# Full multi-platform build (macOS Universal .dmg/.zip + Linux/Windows binaries)
./build.sh --universal

# Cut a release, upload to GitHub Releases and update diver80/homebrew-tap
./release.sh --push-tap
```

## Verify

```sh
go vet ./... && go test -race -count=1 ./...
```
