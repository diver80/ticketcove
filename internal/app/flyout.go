package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/diver80/ticketcove/internal/source"
)

// flyoutView renders the compact menu-bar popover (triggered by clicking any
// instance's status bar icon or pressing the global hotkey ⌥⌘J).
func (a *App) flyoutView() {
	c := ui.Current()
	ui.Effect(func() {
		if th := a.uiTheme.Get(); th != nil {
			c.SetTheme(th)
		}
		if c.Vibrancy().Get() {
			c.Root().Style(s.Padding(12), s.Gap(8), s.Background(s.Transparent))
		} else {
			c.Root().Style(s.Padding(12), s.Gap(8), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(12))
		}
	})

	openMain := func(srcID string, mode int) {
		if srcID != "" {
			a.selected.Set(srcID)
		}
		a.mode.Set(mode)
		if mode == modeChanges {
			a.markVisibleChangesRead()
		}
		a.onHideFlyout()
		a.onShowMain()
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8)).Children(func() {
		// Header row: active source title + Refresh + Open Board.
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text(func() string {
					if id := a.flyoutSource.Get(); id != "" && id != selectedAll {
						if it := a.itemByID(id); it != nil {
							return it.src.Name
						}
					}
					return "TicketCove"
				}).Style(s.FontSize(14), s.FontWeight(s.Bold), s.SingleLine(true))
				ui.Text(func() string {
					if id := a.flyoutSource.Get(); id != "" && id != selectedAll {
						if it := a.itemByID(id); it != nil {
							return it.status.Get()
						}
					}
					return fmt.Sprintf("%d tickets · %d source(s)", a.totalTicketCount(), len(a.items.Get()))
				}).Style(small)
			})
			ui.Button("Refresh").OnClick(func() {
				if id := a.flyoutSource.Peek(); id != "" && id != selectedAll {
					if it := a.itemByIDPeek(id); it != nil {
						a.refresh(it)
						return
					}
				}
				a.refreshAll()
			})
			ui.PrimaryButton("Board ↗").OnClick(func() {
				openMain(a.flyoutSource.Peek(), modeBoard)
			})
		})

		// Instant search input.
		ui.SearchField(a.flyoutSearch).Placeholder("Search tickets…").Style(s.Width(s.Fill))

		// Source filter chips.
		ui.Show(func() bool { return len(a.items.Get()) > 1 }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center)).Children(func() {
				ui.Row().Focusable().Role(ui.RoleButton).
					Style(s.Dynamic(func() s.Attr {
						if a.flyoutSource.Get() == selectedAll {
							return srcRowOn
						}
						return chipActive
					}), s.Padding(3, 8), s.Radius(999)).
					OnClick(func() { a.flyoutSource.Set(selectedAll) }).
					Children(func() {
						ui.Text("All").Style(s.FontSize(11), s.SingleLine(true))
					})
				ui.For(a.items, func(it *item) string { return it.src.ID }, func(it *item) {
					ui.Row().Focusable().Role(ui.RoleButton).
						Style(s.Dynamic(func() s.Attr {
							if a.flyoutSource.Get() == it.src.ID {
								return srcRowOn
							}
							return chipActive
						}), s.Padding(3, 8), s.Radius(999), s.Gap(5), s.Align(s.Center)).
						OnClick(func() { a.flyoutSource.Set(it.src.ID) }).
						Children(func() {
							colorDot(it.src.EffectiveColor(), 7)
							ui.Text(it.src.Name).Style(s.FontSize(11), s.SingleLine(true))
						})
				})
			})
		})

		// Sign-in prompt when selected flyout source requires sign-in.
		ui.Show(func() bool {
			id := a.flyoutSource.Get()
			if id == "" || id == selectedAll {
				return false
			}
			it := a.itemByID(id)
			return it != nil && it.needLogin.Get()
		}, func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Warning), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text("Session expired — sign in required").Style(s.FontSize(12), s.Grow(1))
				ui.PrimaryButton("Sign in").OnClick(func() {
					it := a.itemByIDPeek(a.flyoutSource.Peek())
					a.onHideFlyout()
					a.onShowMain()
					a.signIn(it)
				})
			})
		})

		// Ticket list.
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
				ui.Show(func() bool { return len(a.flyoutTickets()) > 0 }, func() {
					ui.For(a.flyoutTickets, func(t source.Ticket) string { return t.SourceID + ":" + t.Key }, func(t source.Ticket) {
						a.flyoutTicketRow(t)
					})
				}, func() {
					ui.Column().Style(s.Padding(20), s.Align(s.Center), s.Gap(4)).Children(func() {
						ui.Text("No matching tickets").Style(s.FontSize(12.5), s.FontWeight(s.Bold))
						ui.Text("Add a source or adjust your search filter.").Style(small)
					})
				})
			})
		})

		// Footer: Changes + Atlassian Status quick links.
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Button(func() string {
				if n := a.unreadChanges(a.flyoutSource.Get()); n > 0 {
					return fmt.Sprintf("Changes (%d)", n)
				}
				return "Changes"
			}).OnClick(func() { openMain(a.flyoutSource.Peek(), modeChanges) })

			ui.Row().Focusable().Role(ui.RoleButton).
				Style(chipActive, s.Grow(1)).
				OnClick(func() { openMain("", modeStatus) }).
				Children(func() {
					ui.Dynamic(func() {
						colorDot(indicatorHex(a.statusReport.Get().OverallIndicator), 7)
					})
					ui.Text(func() string {
						rep := a.statusReport.Get()
						if len(rep.ActiveIncidents) > 0 {
							return fmt.Sprintf("Atlassian: %d incident(s)", len(rep.ActiveIncidents))
						}
						return "Atlassian: " + rep.OverallText
					}).Style(s.FontSize(11), s.SingleLine(true), s.Grow(1))
				})
		})
	})
}

func (a *App) flyoutTicketRow(t source.Ticket) {
	ui.Row().Focusable().Role(ui.RoleButton).
		Style(s.Width(s.Fill), s.Padding(7, 9), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Hover(s.BorderColor(s.Palette.Accent)), s.Gap(8), s.Align(s.Center)).
		OnClick(func() {
			a.onHideFlyout()
			a.onShowMain()
			a.openTicket(nil, t)
		}).
		Children(func() {
			colorDot(t.SourceColor, 8)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(t.Key).Style(cardKey)
					ui.Text(t.Column.String() + " · " + t.Status).Style(small)
				})
				ui.Text(t.Title).Style(s.FontSize(12), s.SingleLine(true))
			})
			ui.Button("Branch").OnClick(func() {
				a.copyTicketBranch(t)
			})
		})
}
