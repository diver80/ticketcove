package app

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/diver80/ticketcove/internal/jira"
	"github.com/diver80/ticketcove/internal/source"
	"github.com/diver80/ticketcove/internal/status"
)

var (
	fill         = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))
	sidebarStyle = s.Of(s.Width(248), s.Padding(14, 10), s.Gap(4), s.Background(s.Palette.Surface), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border))
	srcRow       = s.Of(s.Padding(7, 10), s.Radius(8), s.Gap(3), s.Hover(s.Background(s.Palette.Border)))
	srcRowOn     = s.Of(srcRow, s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))
	toolbarStyle = s.Of(s.Padding(10, 14), s.Gap(8), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))
	paneStyle    = s.Of(s.Grow(1), s.MinHeight(0), s.Padding(12, 14, 14, 14), s.Gap(10))
	boardRow     = s.Of(s.Grow(1), s.MinHeight(0), s.Gap(10), s.Align(s.Stretch))
	boardCol     = s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(10), s.Gap(8), s.Radius(10), s.Background(s.Palette.Surface))
	cardStyle    = s.Of(s.Padding(9, 10), s.Gap(4), s.Radius(8), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Hover(s.BorderColor(s.Palette.Accent)))
	webPageStyle = s.Of(s.Grow(1), s.Radius(10), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	muted        = s.TextColor(s.Palette.TextMuted)
	small        = s.Of(s.FontSize(11), muted, s.SingleLine(true))
	heading      = s.Of(s.FontSize(15), s.FontWeight(s.Bold))
	colTitle     = s.Of(s.FontSize(12), s.FontWeight(s.Bold), muted)
	cardKey      = s.Of(s.FontSize(11), s.FontWeight(s.Bold), s.SingleLine(true))
	cardTitle    = s.Of(s.FontSize(12.5))
	chipBase     = s.Of(s.Padding(4, 9), s.Radius(999), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Gap(6), s.Align(s.Center))
	chipActive   = s.Of(chipBase, s.Background(s.Palette.Surface))
	chipHidden   = s.Of(chipBase, s.TextColor(s.Palette.TextMuted))
)

func kindLabel(k source.Kind) string {
	if k == source.KindServiceNow {
		return labelServiceNow
	}
	return labelJira
}

func accessShort(src source.Source) string {
	if src.Kind == source.KindServiceNow {
		return "ServiceNow"
	}
	if src.Access == source.AccessToken {
		return "Jira · Token"
	}
	return "Jira · Session"
}

func colorDot(hex string, size float32) ui.Element {
	return ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.Background(s.Hex(hex)), s.NoShrink(true))
}

func statusColor(ind status.Indicator) s.Color {
	switch ind {
	case status.IndicatorMinor:
		return s.Palette.Warning
	case status.IndicatorMajor, status.IndicatorCritical:
		return s.Palette.Danger
	case status.IndicatorMaintenance:
		return s.Palette.Accent
	default:
		return s.Palette.Success
	}
}

func indicatorHex(ind status.Indicator) string {
	switch ind {
	case status.IndicatorMinor:
		return "#f59e0b"
	case status.IndicatorMajor, status.IndicatorCritical:
		return "#ef4444"
	case status.IndicatorMaintenance:
		return "#38bdf8"
	default:
		return "#10b981"
	}
}

// view builds the main window.
func (a *App) view() {
	c := ui.Current()
	ui.Effect(func() {
		if th := a.uiTheme.Get(); th != nil {
			c.SetTheme(th)
		}
		c.Root().Style(s.Background(s.Palette.Background))
	})
	ui.Row().Style(fill).Children(func() {
		a.sidebarView()
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Show(func() bool {
				return len(a.items.Get()) > 0 || a.mode.Get() == modeStatus
			}, a.mainView, func() {
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
					ui.Text("No source yet").Style(heading)
					ui.Text("Add a Jira (API token or browser session) or ServiceNow instance.").Style(muted)
					ui.Row().Style(s.Gap(8)).Children(func() {
						ui.PrimaryButton("Add source").OnClick(a.openAddDialog)
						ui.Button("Atlassian Status").OnClick(func() {
							a.mode.Set(modeStatus)
							a.refreshStatus()
						})
					})
				})
			})
		})
	})
	a.sourceDialog()
	a.settingsDialog()
	a.pairLinkDialog()
}

func (a *App) sidebarView() {
	ui.Column().Style(sidebarStyle).Children(func() {
		ui.Row().Style(s.Padding(0, 10, 8, 10), s.Align(s.Center)).Children(func() {
			ui.Text("TicketCove").Style(heading, s.Grow(1))
			ui.Button("+").OnClick(a.openAddDialog)
		})

		// "All Sources" merged view row (shown whenever >= 1 source exists).
		ui.Show(func() bool { return len(a.items.Get()) > 0 }, func() {
			ui.Row().Focusable().Role(ui.RoleButton).
				Style(s.Dynamic(func() s.Attr {
					if a.selected.Get() == selectedAll && a.mode.Get() != modeStatus {
						return srcRowOn
					}
					return srcRow
				}), s.Align(s.Center), s.Gap(8)).
				OnClick(func() {
					a.selected.Set(selectedAll)
					if a.mode.Peek() == modeStatus || a.mode.Peek() == modeTicket {
						a.mode.Set(modeBoard)
					}
				}).
				Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
						ui.Text("All Sources").Style(s.FontWeight(s.Bold), s.SingleLine(true))
						ui.Text(func() string {
							return fmt.Sprintf("%d tickets · %d sources", a.totalTicketCount(), len(a.items.Get()))
						}).Style(s.FontSize(11), s.SingleLine(true))
					})
					ui.Show(func() bool { return a.unreadChanges(selectedAll) > 0 }, func() {
						ui.Badge(func() string { return itoa(a.unreadChanges(selectedAll)) })
					})
				})
		})

		// Per-source list.
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
				ui.For(a.items, func(it *item) string { return it.src.ID }, func(it *item) {
					ui.Row().Focusable().Role(ui.RoleButton).
						Style(s.Dynamic(func() s.Attr {
							if a.selected.Get() == it.src.ID && a.mode.Get() != modeStatus {
								return srcRowOn
							}
							return srcRow
						}), s.Align(s.Center), s.Gap(8)).
						OnClick(func() {
							a.selected.Set(it.src.ID)
							if a.mode.Peek() == modeStatus {
								a.mode.Set(modeBoard)
							}
						}).
						Children(func() {
							colorDot(it.src.EffectiveColor(), 9)
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
								ui.Text(it.src.Name).Style(s.FontWeight(s.Bold), s.SingleLine(true))
								ui.Text(func() string {
									return accessShort(it.src) + " · " + it.status.Get()
								}).Style(s.FontSize(11), s.SingleLine(true))
							})
							ui.Show(func() bool { return a.unreadChanges(it.src.ID) > 0 }, func() {
								ui.Badge(func() string { return itoa(a.unreadChanges(it.src.ID)) })
							})
						})
				})
			})
		})

		ui.Divider()

		// Atlassian Cloud Status compact pill.
		ui.Row().Focusable().Role(ui.RoleButton).
			Style(s.Dynamic(func() s.Attr {
				if a.mode.Get() == modeStatus {
					return srcRowOn
				}
				return srcRow
			}), s.Align(s.Center), s.Gap(8)).
			OnClick(func() {
				a.mode.Set(modeStatus)
				if a.statusReport.Peek().LastChecked.IsZero() {
					a.refreshStatus()
				}
			}).
			Children(func() {
				ui.Dynamic(func() {
					rep := a.statusReport.Get()
					colorDot(indicatorHex(rep.OverallIndicator), 9)
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
					ui.Text("Atlassian Status").Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true))
					ui.Text(func() string {
						rep := a.statusReport.Get()
						if len(rep.ActiveIncidents) > 0 {
							return fmt.Sprintf("%d active incident(s)", len(rep.ActiveIncidents))
						}
						return rep.OverallText
					}).Style(s.FontSize(10.5), s.SingleLine(true))
				})
			})

		ui.Show(func() bool { return a.notice.Get() != "" }, func() {
			ui.Text(a.notice).Style(s.FontSize(11), muted)
		})

		ui.Row().Style(s.Gap(6)).Children(func() {
			ui.Button("Add source").Style(s.Grow(1)).OnClick(a.openAddDialog)
			ui.Button("Settings").OnClick(a.openSettingsDialog)
		})
	})
}

func (a *App) mainView() {
	// Top toolbar.
	ui.Row().Style(toolbarStyle).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(func() string {
				if a.mode.Get() == modeStatus {
					return "Atlassian Cloud Status"
				}
				if it := a.current(); it != nil {
					return it.src.Name
				}
				return "All Sources"
			}).Style(heading, s.SingleLine(true))
			ui.Text(func() string {
				if a.mode.Get() == modeStatus {
					rep := a.statusReport.Get()
					if !rep.LastChecked.IsZero() {
						return fmt.Sprintf("%s · checked %s", rep.OverallText, rep.LastChecked.Format("15:04"))
					}
					return rep.OverallText
				}
				if it := a.current(); it != nil {
					return it.status.Get()
				}
				return fmt.Sprintf("%d tickets across %d source(s)", a.totalTicketCount(), len(a.items.Get()))
			}).Style(small)
		})

		ui.Show(func() bool {
			if a.mode.Get() == modeStatus {
				return a.statusBusy.Get()
			}
			for _, it := range a.visibleItems() {
				if it.busy.Get() {
					return true
				}
			}
			return false
		}, func() { ui.Spinner() })

		// View switcher.
		ui.Segmented(a.mode, "Board", "Changes", "Ticket", "Status").OnChange(func() {
			if a.mode.Peek() == modeChanges {
				a.markVisibleChangesRead()
			} else if a.mode.Peek() == modeStatus && a.statusReport.Peek().LastChecked.IsZero() {
				a.refreshStatus()
			}
		})

		ui.Button("Refresh").OnClick(func() {
			if a.mode.Peek() == modeStatus {
				a.refreshStatus()
				return
			}
			if it := a.current(); it != nil {
				a.refresh(it)
				return
			}
			a.refreshAll()
		})

		ui.Show(func() bool { return a.current() != nil && a.mode.Get() != modeStatus }, func() {
			ui.Button("Edit").OnClick(func() { a.openEditDialog(a.current()) })
			ui.Show(func() bool {
				it := a.current()
				return it != nil && it.src.Access == source.AccessSession
			}, func() {
				ui.Button("Sign in").OnClick(func() { a.signIn(a.current()) })
			})
		})
	})

	// Main content area.
	ui.Column().Style(paneStyle).Children(func() {
		// Board view.
		a.boardPane()
		// Changes view.
		a.changesPane()
		// Ticket embedded web view (kept mounted so session pages stay alive).
		a.ticketPane()
		// Atlassian Status view.
		a.statusPane()
	})
}

func (a *App) boardPane() {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(10)).
		Hidden(func() bool { return a.mode.Get() != modeBoard }).
		Children(func() {
			// Search, Sort and Source filter chips bar.
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.SearchField(a.search).Placeholder("Filter tickets by key, title, status…").Style(s.Width(280))
				ui.Select(a.sortMode, []string{sortLabelSource, sortLabelUpdated, sortLabelPriority, sortLabelStatus}).
					OnChange(func() {
						a.settings.SortMode = sortLabelToMode(a.sortMode.Peek())
						a.save()
					})
				ui.Show(func() bool { return a.selected.Get() == selectedAll && len(a.items.Get()) > 1 }, func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.For(a.items, func(it *item) string { return it.src.ID }, func(it *item) {
							ui.Row().Focusable().Role(ui.RoleButton).
								Style(s.Dynamic(func() s.Attr {
									if a.hiddenSources.Get()[it.src.ID] {
										return chipHidden
									}
									return chipActive
								})).
								OnClick(func() { a.toggleSourceChip(it.src.ID) }).
								Children(func() {
									colorDot(it.src.EffectiveColor(), 8)
									ui.Text(it.src.Name).Style(s.FontSize(11.5), s.SingleLine(true))
								})
						})
					})
				})
				ui.Spacer()
			})

			// 3 Kanban columns.
			ui.Row().Style(boardRow).Children(func() {
				for _, col := range source.Columns {
					col := col
					ui.Column().Style(boardCol).Children(func() {
						ui.Text(func() string {
							return col.String() + "  " + itoa(len(a.filteredColumn(col)))
						}).Style(colTitle)
						ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
								ui.For(func() []source.Ticket { return a.filteredColumn(col) },
									func(t source.Ticket) string { return t.SourceID + ":" + t.Key },
									func(t source.Ticket) { a.cardView(t) })
							})
						})
					})
				}
			})
		})
}

func (a *App) cardView(t source.Ticket) {
	ui.Column().Focusable().Role(ui.RoleButton).Style(cardStyle).
		OnClick(func() { a.openTicket(nil, t) }).
		Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				if t.SourceColor != "" {
					colorDot(t.SourceColor, 7)
				}
				ui.Text(t.Key).Style(cardKey).OnClick(func() {
					a.showTicketChanges(t.Key)
				})
				if a.selected.Get() == selectedAll && t.SourceName != "" {
					ui.Text(t.SourceName).Style(small)
				}
				ui.Spacer()
				if t.Priority != "" {
					ui.Text(t.Priority).Style(small)
				}
			})
			ui.Text(t.Title).Style(cardTitle)
			meta := t.Status
			if t.Waiting {
				meta += " · waiting"
			}
			if t.Type != "" {
				meta = t.Type + " · " + meta
			}
			if !t.Updated.IsZero() {
				meta += " · " + relTime(t.Updated, a.now())
			}
			ui.Text(meta).Style(small)
		})
}

func (a *App) changesPane() {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(10)).
		Hidden(func() bool { return a.mode.Get() != modeChanges }).
		Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Checkbox(a.changesHideOwn, "Hide mine").OnChange(func() {
					a.settings.ChangesHideOwn = a.changesHideOwn.Peek()
					a.save()
				})
				ui.Show(func() bool { return a.changesTicketFilter.Get() != "" }, func() {
					ui.Button(func() string {
						return "Ticket: " + a.changesTicketFilter.Get() + " ×"
					}).OnClick(func() { a.changesTicketFilter.Set("") })
				})
				ui.Spacer()
				ui.Button("Mark all read").OnClick(a.markVisibleChangesRead)
			})

			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Show(func() bool { return len(a.visibleChanges()) > 0 }, func() {
						ui.For(a.visibleChanges, func(e jira.ChangeEntry) string { return e.SourceID + ":" + e.ID }, func(e jira.ChangeEntry) {
							a.changeRowView(e)
						})
					}, func() {
						ui.Column().Style(s.Padding(24), s.Align(s.Center), s.Gap(4)).Children(func() {
							ui.Text("No changes recorded yet").Style(heading)
							ui.Text("Status updates, field changes, comments and @mentions appear here after each refresh.").Style(muted)
						})
					})
				})
			})
		})
}

func (a *App) changeRowView(e jira.ChangeEntry) {
	readMap := a.changelog.ReadAt()
	unread := jira.IsUnread(e, readMap[e.SourceID])
	srcColor := source.ColorPalette[0]
	srcName := ""
	if it := a.itemByIDPeek(e.SourceID); it != nil {
		srcColor = it.src.EffectiveColor()
		srcName = it.src.Name
	}

	rowStyle := cardStyle
	if e.Mentioned {
		rowStyle = s.Of(cardStyle, s.BorderColor(s.Palette.Warning))
	}

	ui.Column().Focusable().Role(ui.RoleButton).Style(rowStyle).
		OnClick(func() { a.openChangeEntry(e) }).
		Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				if unread {
					colorDot("#f59e0b", 7)
				}
				colorDot(srcColor, 7)
				ui.Text(e.IssueKey).Style(cardKey).OnClick(func() {
					a.changesTicketFilter.Set(e.IssueKey)
				})
				if srcName != "" {
					ui.Text(srcName).Style(small)
				}
				if e.Mentioned {
					ui.Badge("@mention")
				}
				ui.Spacer()
				if e.Author != "" {
					ui.Text(e.Author).Style(small)
				}
				if !e.At.IsZero() {
					ui.Text(relTime(e.At, a.now())).Style(small)
				}
			})
			if e.Summary != "" {
				ui.Text(e.Summary).Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true))
			}
			ui.Text(e.SummaryLine()).Style(s.FontSize(12))
			if e.Text != "" {
				ui.Text(e.Text).Style(s.FontSize(11.5), muted)
			}
		})
}

func (a *App) ticketPane() {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(8)).
		Hidden(func() bool { return a.mode.Get() != modeTicket }).
		Children(func() {
			// Action header bar (Copy Key, Copy Link, Copy Branch, Open External, Back).
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(6, 10), s.Radius(8), s.Background(s.Palette.Surface)).Children(func() {
				ui.Button("← Board").OnClick(func() { a.mode.Set(modeBoard) })
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
					ui.Text(func() string {
						t := a.activeTicket.Get()
						if t.Key != "" {
							return t.Key + " · " + t.Title
						}
						if t.Title != "" {
							return t.Title
						}
						return "Select a ticket from the board"
					}).Style(s.FontSize(12.5), s.FontWeight(s.Bold), s.SingleLine(true))
					ui.Text(func() string { return a.activeTicketURL.Get() }).Style(small)
				})
				ui.Show(func() bool { return a.activeTicket.Get().Key != "" }, func() {
					ui.Button("Copy key").OnClick(func() { a.copyTicketKey(a.activeTicket.Peek()) })
					ui.Button("Copy link").OnClick(func() { a.copyTicketLink(a.activeTicket.Peek()) })
					ui.Button("Copy branch").OnClick(func() { a.copyTicketBranch(a.activeTicket.Peek()) })
				})
				ui.Show(func() bool { return a.activeTicketURL.Get() != "" }, func() {
					ui.Button("Open ↗").OnClick(func() { a.openExternal(a.activeTicketURL.Peek()) })
				})
			})

			// Keep every source's web view mounted; hide all except the active ticket's source.
			ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.For(a.items, func(it *item) string { return it.src.ID }, func(it *item) {
					if it.widget != nil {
						ui.WebView(it.widget).Style(webPageStyle).Hidden(func() bool {
							return a.mode.Get() != modeTicket || a.activeTicketSource.Get() != it.src.ID
						})
					}
				})
				ui.Show(func() bool {
					return a.activeTicketSource.Get() == ""
				}, func() {
					ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
						ui.Text("No ticket open").Style(heading)
						ui.Text("Click any card on the board or a change entry to open it here.").Style(muted)
					})
				})
			})
		})
}

func (a *App) statusPane() {
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).
		Hidden(func() bool { return a.mode.Get() != modeStatus }).
		Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				ui.Dynamic(func() {
					rep := a.statusReport.Get()

					// Overall status banner.
					ui.Row().Style(s.Padding(12, 14), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(statusColor(rep.OverallIndicator)), s.Align(s.Center), s.Gap(10)).Children(func() {
						colorDot(indicatorHex(rep.OverallIndicator), 12)
						ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
							ui.Text(rep.OverallText).Style(heading)
							if !rep.LastChecked.IsZero() {
								ui.Text("Last checked " + rep.LastChecked.Format("15:04:05")).Style(small)
							}
							if rep.Error != "" {
								ui.Text("Warning: "+rep.Error).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
							}
						})
						ui.Button("status.atlassian.com ↗").OnClick(func() {
							a.openExternal("https://status.atlassian.com")
						})
					})

					// Active incidents.
					if len(rep.ActiveIncidents) > 0 {
						ui.Text("Active Incidents").Style(colTitle)
						for _, inc := range rep.ActiveIncidents {
							inc := inc
							ui.Column().Style(s.Padding(10, 12), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Warning), s.Gap(4)).Children(func() {
								ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
									ui.Text(inc.Name).Style(s.FontSize(13), s.FontWeight(s.Bold), s.Grow(1))
									ui.Badge(strings.ToUpper(inc.Impact) + " · " + inc.Status)
									if inc.URL != "" {
										ui.Button("Details ↗").OnClick(func() { a.openExternal(inc.URL) })
									}
								})
								if inc.Body != "" {
									ui.Text(inc.Body).Style(s.FontSize(12), muted)
								}
							})
						}
					}

					// Monitored Atlassian services.
					if len(rep.Services) > 0 {
						ui.Text("Atlassian Cloud Services").Style(colTitle)
						for _, svc := range rep.Services {
							svc := svc
							ui.Column().Style(cardStyle).Children(func() {
								ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
									colorDot(indicatorHex(svc.Indicator), 9)
									ui.Text(svc.Name).Style(s.FontSize(13), s.FontWeight(s.Bold), s.Grow(1))
									ui.Text(svc.Description).Style(small)
									if svc.URL != "" {
										ui.Button("Open ↗").OnClick(func() { a.openExternal(svc.URL) })
									}
								})
								var degraded []string
								for _, c := range svc.Components {
									if c.Status != "" && c.Status != "operational" {
										degraded = append(degraded, c.Name+" ("+strings.ReplaceAll(c.Status, "_", " ")+")")
									}
								}
								if len(degraded) > 0 {
									ui.Text("Affected: "+strings.Join(degraded, ", ")).Style(s.FontSize(11.5), s.TextColor(s.Palette.Warning))
								}
							})
						}
					} else if rep.LastChecked.IsZero() {
						ui.Text("Click Refresh to query Atlassian Cloud service status.").Style(muted)
					}
				})
			})
		})
}

func relTime(t, now time.Time) string {
	d := now.Sub(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	default:
		return fmt.Sprintf("%dd ago", int(d/(24*time.Hour)))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [14]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
