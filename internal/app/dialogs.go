package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/diver80/ticketcove/internal/source"
)

func (a *App) sourceDialog() {
	ui.Dialog(a.addOpen, func(ui.Element) {
		ui.Text(func() string {
			if a.editingID.Get() != "" {
				return "Edit source"
			}
			return "Add source"
		}).Style(heading)

		ui.Field("Name", func() {
			ui.TextInput(a.fName).Placeholder("Customer A")
		})
		ui.Field("System", func() {
			ui.Select(a.fKind, []string{labelJira, labelServiceNow}).OnChange(func() {
				if a.fKind.Peek() == labelServiceNow {
					a.fAccess.Set(labelSession)
				}
			})
		})
		ui.Show(func() bool { return a.fKind.Get() == labelJira }, func() {
			ui.Field("Access", func() {
				ui.Select(a.fAccess, []string{labelToken, labelSession})
			})
		})
		ui.Field("Base URL", func() {
			ui.TextInput(a.fURL).Placeholder("https://example.atlassian.net")
		})

		ui.Show(func() bool {
			return a.fKind.Get() == labelJira && a.fAccess.Get() == labelToken
		}, func() {
			ui.Field("Email (Cloud only; empty for Data Center PAT)", func() {
				ui.TextInput(a.fEmail).Placeholder("you@company.com")
			})
			ui.Field("API Token", func() {
				ui.TextInput(a.fToken).Password(true).Placeholder("ATATT… or Personal Access Token")
			})
		})

		ui.Field("Filter", func() {
			ui.TextInput(a.fQuery).Placeholder("JQL or encoded query; empty = my tickets")
		})
		ui.Show(func() bool { return a.fKind.Get() == labelServiceNow }, func() {
			ui.Field("Table", func() {
				ui.TextInput(a.fTable).Placeholder(source.DefaultTable)
			})
		})

		// Accent color swatches.
		ui.Field("Accent Color", func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				for _, hex := range source.ColorPalette {
					hex := hex
					ui.Box().Focusable().Role(ui.RoleButton).
						Style(s.Dynamic(func() s.Attr {
							bw := float32(1)
							bc := s.Palette.Border
							if a.fColor.Get() == hex {
								bw = 2.5
								bc = s.Palette.Text
							}
							return s.Of(s.Width(22), s.Height(22), s.Radius(11), s.Background(s.Hex(hex)), s.BorderWidth(bw), s.BorderColor(bc))
						})).
						OnClick(func() { a.fColor.Set(hex) })
				}
				ui.TextInput(a.fColor).Style(s.Width(90))
			})
		})

		ui.Row().Style(s.Gap(16)).Children(func() {
			ui.Checkbox(a.fShowTray, "Show in menu bar")
			ui.Show(func() bool { return a.fKind.Get() == labelJira }, func() {
				ui.Checkbox(a.fChangesOn, "Track changes & comments")
			})
		})

		ui.Show(func() bool { return a.fAccess.Get() == labelSession || a.fKind.Get() == labelServiceNow }, func() {
			ui.Text("Browser session: sign in once in the built-in browser; cookies stay inside the web view.").Style(muted, s.FontSize(11))
		})

		ui.Show(func() bool { return a.fErr.Get() != "" }, func() {
			ui.Text(a.fErr).Style(s.TextColor(s.Palette.Danger), s.FontSize(12))
		})

		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return a.editingID.Get() != "" }, func() {
				ui.Button("Delete").OnClick(func() {
					it := a.itemByIDPeek(a.editingID.Peek())
					a.addOpen.Set(false)
					a.remove(it)
				})
			})
			ui.Spacer()
			ui.Button("Cancel").OnClick(func() { a.addOpen.Set(false) })
			ui.PrimaryButton(func() string {
				if a.editingID.Get() != "" {
					return "Save changes"
				}
				if a.fAccess.Get() == labelSession || a.fKind.Get() == labelServiceNow {
					return "Add and sign in"
				}
				return "Add source"
			}).OnClick(a.submitAdd)
		})
	})
}

func (a *App) settingsDialog() {
	ui.Dialog(a.settingsOpen, func(ui.Element) {
		ui.Text("Settings").Style(heading)

		ui.Field("Theme", func() {
			ui.Select(a.sTheme, themeChoiceLabels()).OnChange(func() {
				// Live preview while picking a theme.
				a.settings.ThemeMode, a.settings.ThemePreset = parseThemeLabel(a.sTheme.Peek())
				a.applyTheme()
			})
		})
		ui.Field("Poll interval (seconds)", func() {
			ui.TextInput(a.sPoll).Placeholder("300")
		})
		ui.Field("Git branch prefix", func() {
			ui.TextInput(a.sBranchPrefix).Placeholder("feature/")
		})
		ui.Field("Default ticket order", func() {
			ui.Select(a.sSortMode, []string{sortLabelSource, sortLabelUpdated, sortLabelPriority, sortLabelStatus})
		})

		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.Checkbox(a.sHideJiraHeader, "Hide Jira navigation header in embedded ticket view")
			ui.Checkbox(a.sGlobalHotKey, "Global hotkey (⌥⌘J) opens quick flyout")
			ui.Checkbox(a.sNotifications, "Desktop notifications (new tickets, status changes, @mentions)")
			ui.Checkbox(a.sStatusCheck, "Monitor Atlassian Cloud live status")
			ui.Checkbox(a.sLaunchAtLogin, "Launch TicketCove at login")
		})

		ui.Divider()

		a.lanQRSettingsSection()

		ui.Divider()

		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button("Import from Jira Quick Access").OnClick(a.importFromQuickAccess)
			ui.Spacer()
		})

		ui.Show(func() bool { return a.sErr.Get() != "" }, func() {
			ui.Text(a.sErr).Style(s.TextColor(s.Palette.Danger), s.FontSize(12))
		})

		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("Cancel").OnClick(func() {
				a.stopLANQR()
				a.settingsOpen.Set(false)
			})
			ui.PrimaryButton("Save").OnClick(func() {
				a.stopLANQR()
				a.submitSettings()
			})
		})
	})
}
