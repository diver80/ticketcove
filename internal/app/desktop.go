package app

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/camera"
	"github.com/egoist/mygo/ui"

	"github.com/diver80/ticketcove/internal/jira"
	"github.com/diver80/ticketcove/internal/lansync"
	"github.com/diver80/ticketcove/internal/servicenow"
	"github.com/diver80/ticketcove/internal/source"
	"github.com/diver80/ticketcove/internal/transport"
)

const globalHotKeyAccel = "Alt+CmdOrCtrl+J"

type trayEntry struct {
	sourceID string // "" for fallback main tray
	tray     *mygo.Tray
	flyout   *mygo.Window
}

type desktopShell struct {
	app         *App
	win         *mygo.Window
	views       map[*item]*mygo.WebView
	trays       map[string]*trayEntry // keyed by sourceID or "__fallback__"
	quitting    bool
	hotkeyBound bool
	pollResetCh chan struct{}
	mu          sync.Mutex
}

func isMobileOS() bool {
	return runtime.GOOS == "android" || runtime.GOOS == "ios"
}

// Run starts the desktop/mobile app and returns when it quits.
// jqaPath is the optional ~/.jira-quick-access/config.json path for first-run migration.
func Run(ctx context.Context, store source.Store, jqaPath string) error {
	mygo.App.SetName("TicketCove")
	isMobile := isMobileOS()
	a := newApp(store, jqaPath)
	sh := &desktopShell{
		app:         a,
		views:       map[*item]*mygo.WebView{},
		trays:       map[string]*trayEntry{},
		pollResetCh: make(chan struct{}, 1),
	}

	if !isMobile {
		mygo.App.SetMenu(sh.appMenu())
	}

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		sh.quitting = true
		a.stopLANQR()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		if !isMobile {
			mygo.GlobalShortcut.UnregisterAll()
			sh.destroyAllTrays()
		}
	})
	mygo.App.OnWindowAllClosed(func() {
		if len(sh.trays) == 0 {
			mygo.App.Quit()
		}
	})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows && sh.win != nil {
			sh.showMain()
		}
	})
	mygo.App.OnOpenURL(func(rawURL string) {
		if !lansync.IsPairingLink(rawURL) {
			return
		}
		if sh.win == nil || sh.win.IsDestroyed() {
			a.pendingPairURI = rawURL
			return
		}
		sh.win.Update(func() {
			sh.showMain()
			a.offerPairingLink(rawURL)
		})
	})
	mygo.App.OnNotificationClick(func(id string) {
		if sh.win != nil && !sh.win.IsDestroyed() {
			sh.win.Update(func() { a.handleNotificationClick(id) })
		}
	})

	mygo.App.WhenReady(func() {
		winOpts := mygo.WindowOptions{
			Title:    "TicketCove",
			StateKey: "ticketcove-main",
			Content:  ui.View(a.view),
		}
		if !isMobile {
			winOpts.Width = 1280
			winOpts.Height = 820
			winOpts.MinWidth = 860
			winOpts.MinHeight = 540
		}
		win := mygo.NewWindow(winOpts)
		sh.win = win
		if !isMobile {
			if icon := RenderAppIconPNG(256); len(icon) > 0 {
				_ = win.SetIcon(icon)
			}
		} else {
			qrHost := newMygoCameraQRHost(win)
			a.liveQRHost = qrHost
			mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
				qrHost.Stop()
			})
		}
		win.OnClose(func(e *mygo.CloseEvent) {
			// Keep running in the menu bar when closed normally.
			if !sh.quitting && len(sh.trays) > 0 {
				e.PreventDefault()
				win.Hide()
			}
		})

		a.post = win.Update
		a.onShowMain = sh.showMain
		a.onHideFlyout = sh.hideAllFlyouts
		a.onTraysChanged = func() {
			sh.syncTrays()
			sh.invalidateFlyouts()
		}
		a.onSettingsChanged = sh.applySettings
		a.copyText = mygo.Clipboard.WriteText
		a.openExternal = func(u string) {
			if isWebURL(u) {
				_ = mygo.Shell.OpenExternal(u)
			}
		}
		a.onNotify = func(n notificationEvent) {
			if !mygo.NotificationsSupported() {
				return
			}
			notif := mygo.NewNotification(mygo.NotificationOptions{
				ID:       n.ID,
				Title:    n.Title,
				Subtitle: n.Subtitle,
				Body:     n.Body,
				Group:    "ticketcove-" + n.SourceID,
			})
			notif.Show()
		}

		a.attach = func(it *item) error {
			if it.src.Access == source.AccessToken {
				it.doer = transport.NewHTTP(it.src.BaseURL, it.src.Email, it.src.APIToken)
				return nil
			}
			return sh.attachWebView(it, true)
		}
		a.ensureWeb = func(it *item) error {
			if it.web != nil {
				return nil
			}
			if err := sh.attachWebView(it, false); err != nil {
				return err
			}
			// Re-trigger items list signal so ui.For mounts the newly created WebView widget.
			a.items.Set(append([]*item(nil), a.items.Peek()...))
			return nil
		}
		a.detach = func(it *item, clearSession bool) {
			if wv := sh.views[it]; wv != nil {
				delete(sh.views, it)
				wv.Destroy()
			}
			if clearSession {
				_ = mygo.NewSession(it.src.SessionName()).ClearData(mygo.SiteDataAll)
			}
		}

		win.Update(func() {
			a.load()
			if a.pendingPairURI != "" {
				raw := a.pendingPairURI
				a.pendingPairURI = ""
				a.offerPairingLink(raw)
			}
		})

		// Background polling loop that reacts to interval changes.
		go func() {
			interval := a.settings.EffectivePollInterval()
			tick := time.NewTicker(interval)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-sh.pollResetCh:
					next := a.settings.EffectivePollInterval()
					if next != interval {
						interval = next
						tick.Reset(interval)
					}
				case <-tick.C:
					win.Update(a.refreshAll)
				}
			}
		}()
	})

	go func() {
		<-ctx.Done()
		mygo.RunOnMain(func() {
			sh.quitting = true
			mygo.App.Quit()
		})
	}()
	return mygo.App.Run()
}

func (sh *desktopShell) showMain() {
	if sh.win == nil || sh.win.IsDestroyed() {
		return
	}
	sh.win.Show()
	sh.win.Focus()
}

func (sh *desktopShell) hideAllFlyouts() {
	for _, te := range sh.trays {
		if te.flyout != nil && !te.flyout.IsDestroyed() {
			te.flyout.Hide()
		}
	}
}

func (sh *desktopShell) invalidateFlyouts() {
	for _, te := range sh.trays {
		if te.flyout != nil && !te.flyout.IsDestroyed() {
			te.flyout.Invalidate()
		}
	}
}

func (sh *desktopShell) toggleFlyoutFor(key, sourceFilter string) {
	te := sh.trays[key]
	if te == nil || te.flyout == nil || te.flyout.IsDestroyed() {
		sh.showMain()
		return
	}
	wasVisible := te.flyout.IsVisible()
	sh.hideAllFlyouts()
	if wasVisible && sh.app.flyoutSource.Peek() == sourceFilter {
		return
	}
	sh.app.flyoutSource.Set(sourceFilter)
	sh.app.flyoutSearch.Set("")
	te.flyout.Invalidate()
	te.flyout.Show()
	te.flyout.Focus()
}

func (sh *desktopShell) syncTrays() {
	if sh.quitting || isMobileOS() {
		return
	}
	items := sh.app.items.Peek()
	wanted := map[string]*item{}
	var order []string
	for _, it := range items {
		if !it.src.HideTray {
			wanted[it.src.ID] = it
			order = append(order, it.src.ID)
		}
	}

	useFallback := len(order) == 0
	if useFallback {
		wanted["__fallback__"] = nil
		order = []string{"__fallback__"}
	}

	// Remove trays no longer needed.
	for k, te := range sh.trays {
		if _, ok := wanted[k]; !ok {
			if te.flyout != nil && !te.flyout.IsDestroyed() {
				te.flyout.Close()
			}
			if te.tray != nil {
				te.tray.Destroy()
			}
			delete(sh.trays, k)
		}
	}

	// Create or update each desired tray.
	for _, k := range order {
		it := wanted[k]
		te := sh.trays[k]

		var icon []byte
		var isTemplate bool
		var title, tooltip string
		if it == nil {
			icon = renderFallbackTrayPNG()
			isTemplate = true
			title = ""
			tooltip = "TicketCove"
		} else {
			unread := sh.app.changelog.Unread(it.src.ID)
			hasErr := it.hasError.Peek() || it.needLogin.Peek()
			icon = renderBeaconPNG(it.src.EffectiveColor(), unread > 0, hasErr)
			isTemplate = false
			openN := 0
			wipN := 0
			for _, t := range it.tickets.Peek() {
				switch t.Column {
				case source.ColumnOpen:
					openN++
				case source.ColumnWIP:
					wipN++
				}
			}
			if hasErr {
				title = "!"
			} else if totalActive := openN + wipN; totalActive > 0 {
				title = itoa(totalActive)
			}
			tooltip = fmt.Sprintf("%s — %d open, %d WIP", it.src.Name, openN, wipN)
			if unread > 0 {
				tooltip += fmt.Sprintf(" · %d unread", unread)
			}
		}

		if te == nil {
			trayID := "ticketcove-main"
			if it != nil {
				trayID = "ticketcove-src-" + it.src.ID
			}
			tr, err := mygo.NewTray(mygo.TrayOptions{
				ID:             trayID,
				Icon:           icon,
				IconIsTemplate: isTemplate,
				Title:          title,
				ToolTip:        tooltip,
			})
			if err != nil {
				log.Printf("ticketcove: tray %s: %v", trayID, err)
				continue
			}
			fly := mygo.NewFlyout(mygo.FlyoutOptions{
				Tray:         tr,
				Placement:    mygo.PlacementBottom,
				Gap:          6,
				Width:        390,
				Height:       490,
				Focusable:    true,
				Hidden:       true,
				Shadow:       true,
				Popover:      runtime.GOOS == "darwin",
				Vibrancy:     mygo.VibrancyPopover,
				CornerRadius: 12,
				Content:      ui.View(sh.app.flyoutView),
			})
			fly.OnBlur(func() {
				fly.Hide()
			})
			key := k
			srcFilter := selectedAll
			if it != nil {
				srcFilter = it.src.ID
			}
			tr.OnClick(func() {
				sh.win.Update(func() { sh.toggleFlyoutFor(key, srcFilter) })
			})
			tr.OnRightClick(func() {
				sh.hideAllFlyouts()
				m := sh.trayContextMenu(key)
				tr.SetMenu(m)
				defer tr.SetMenu(nil)
				tr.PopUpMenu()
			})
			sh.trays[k] = &trayEntry{sourceID: srcFilter, tray: tr, flyout: fly}
		} else {
			_ = te.tray.SetIcon(icon, isTemplate)
			te.tray.SetTitle(title)
			te.tray.SetToolTip(tooltip)
		}
	}
}

func (sh *desktopShell) trayContextMenu(key string) *mygo.Menu {
	var it *item
	if key != "__fallback__" {
		it = sh.app.itemByIDPeek(key)
	}
	items := []*mygo.MenuItem{
		{
			Label: "Open Board",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				sh.win.Update(func() {
					if it != nil {
						sh.app.selected.Set(it.src.ID)
					} else {
						sh.app.selected.Set(selectedAll)
					}
					sh.app.mode.Set(modeBoard)
					sh.showMain()
				})
			},
		},
		{
			Label: "Open Changes",
			Badge: func() string {
				n := sh.app.changelog.Unread()
				if it != nil {
					n = sh.app.changelog.Unread(it.src.ID)
				}
				if n > 0 {
					return itoa(n)
				}
				return ""
			}(),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				sh.win.Update(func() {
					if it != nil {
						sh.app.selected.Set(it.src.ID)
					} else {
						sh.app.selected.Set(selectedAll)
					}
					sh.app.mode.Set(modeChanges)
					sh.app.markVisibleChangesRead()
					sh.showMain()
				})
			},
		},
		{
			Label: "Atlassian Status",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				sh.win.Update(func() {
					sh.app.mode.Set(modeStatus)
					sh.app.refreshStatus()
					sh.showMain()
				})
			},
		},
		mygo.Separator(),
		{
			Label: "Refresh Now",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				sh.win.Update(func() {
					if it != nil {
						sh.app.refresh(it)
					} else {
						sh.app.refreshAll()
					}
				})
			},
		},
	}
	if it != nil && it.src.Access == source.AccessSession {
		items = append(items, &mygo.MenuItem{
			Label: "Sign In…",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				sh.win.Update(func() {
					sh.showMain()
					sh.app.signIn(it)
				})
			},
		})
	}
	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{
			Label: "Settings…",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				sh.win.Update(func() {
					sh.showMain()
					sh.app.openSettingsDialog()
				})
			},
		},
		&mygo.MenuItem{
			Label: "Quit TicketCove",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				sh.quitting = true
				mygo.App.Quit()
			},
		},
	)
	return mygo.NewMenu(items)
}

func (sh *desktopShell) appMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{
			Label: "File",
			Submenu: []*mygo.MenuItem{
				{
					Label:       "Add Source…",
					Accelerator: "CmdOrCtrl+N",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						if sh.win != nil {
							sh.win.Update(func() { sh.showMain(); sh.app.openAddDialog() })
						}
					},
				},
				{
					Label:       "Refresh All",
					Accelerator: "CmdOrCtrl+R",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						if sh.win != nil {
							sh.win.Update(sh.app.refreshAll)
						}
					},
				},
				mygo.Separator(),
				{
					Label:       "Settings…",
					Accelerator: "CmdOrCtrl+,",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						if sh.win != nil {
							sh.win.Update(func() { sh.showMain(); sh.app.openSettingsDialog() })
						}
					},
				},
				mygo.Separator(),
				{Role: mygo.RoleClose},
			},
		},
		{Role: mygo.RoleEditMenu},
		{
			Label: "View",
			Submenu: []*mygo.MenuItem{
				{
					Label:       "Board",
					Accelerator: "CmdOrCtrl+B",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						if sh.win != nil {
							sh.win.Update(func() { sh.app.mode.Set(modeBoard) })
						}
					},
				},
				{
					Label:       "Changes",
					Accelerator: "CmdOrCtrl+L",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						if sh.win != nil {
							sh.win.Update(func() { sh.app.mode.Set(modeChanges); sh.app.markVisibleChangesRead() })
						}
					},
				},
				{
					Label:       "Atlassian Status",
					Accelerator: "CmdOrCtrl+Shift+S",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						if sh.win != nil {
							sh.win.Update(func() { sh.app.mode.Set(modeStatus); sh.app.refreshStatus() })
						}
					},
				},
			},
		},
	})
}

func (sh *desktopShell) applySettings() {
	if isMobileOS() {
		select {
		case sh.pollResetCh <- struct{}{}:
		default:
		}
		return
	}
	// Global hotkey ⌥⌘J.
	wantHotkey := !sh.app.settings.GlobalHotKeyDisabled
	if wantHotkey && !sh.hotkeyBound {
		if err := mygo.GlobalShortcut.Register(globalHotKeyAccel, func() {
			if sh.win == nil || sh.win.IsDestroyed() {
				return
			}
			sh.win.Update(func() {
				// Pick first available tray anchor for the flyout.
				for k := range sh.trays {
					sh.toggleFlyoutFor(k, selectedAll)
					return
				}
				sh.showMain()
			})
		}); err != nil {
			log.Printf("ticketcove: global shortcut %s: %v", globalHotKeyAccel, err)
		} else {
			sh.hotkeyBound = true
		}
	} else if !wantHotkey && sh.hotkeyBound {
		mygo.GlobalShortcut.Unregister(globalHotKeyAccel)
		sh.hotkeyBound = false
	}

	// Launch at login.
	if err := mygo.App.SetOpenAtLogin(sh.app.settings.LaunchAtLogin); err != nil {
		log.Printf("ticketcove: launch at login: %v", err)
	}

	// Signal poll ticker reset.
	select {
	case sh.pollResetCh <- struct{}{}:
	default:
	}
}

func (sh *desktopShell) destroyAllTrays() {
	for k, te := range sh.trays {
		if te.flyout != nil && !te.flyout.IsDestroyed() {
			te.flyout.Close()
		}
		if te.tray != nil {
			te.tray.Destroy()
		}
		delete(sh.trays, k)
	}
}

func (sh *desktopShell) attachWebView(it *item, useAsDoer bool) error {
	wv, err := newSourceView(sh.win, it.src)
	if err != nil {
		return err
	}
	sh.views[it] = wv
	page := wv.Page()
	if useAsDoer {
		sess := &transport.Session{BaseURL: it.src.BaseURL, Page: page}
		if it.src.Kind == source.KindServiceNow {
			sess.PrepareJS = servicenow.SessionPrepareJS
		}
		it.doer, it.onSource = sess, sess.OnSource
	}
	it.web, it.widget = page, wv
	page.OnDidFinishLoad(func() {
		if wv.IsDestroyed() {
			return
		}
		// Strip Jira global navigation chrome on issue pages (never on login pages).
		if it.src.Kind == source.KindJira && !sh.app.settings.KeepJiraHeader {
			go func() { _, _ = page.Eval(jira.HideHeaderJS) }()
		}
		if useAsDoer {
			sh.win.Update(func() { sh.app.pageLoaded(it) })
		}
	})
	return nil
}

// isWebURL reports whether u is a page the built-in browser may show.
func isWebURL(u string) bool {
	p, err := url.Parse(u)
	return err == nil && (p.Scheme == "https" || p.Scheme == "http") && p.Host != ""
}

// newSourceView creates the web view of a source with its own persistent session.
func newSourceView(win *mygo.Window, src source.Source) (*mygo.WebView, error) {
	opts := mygo.PageOptions{
		Session:              mygo.NewSession(src.SessionName()),
		Untrusted:            true,
		BackgroundThrottling: mygo.ThrottlingOff,
	}
	if runtime.GOOS == "darwin" {
		opts.UserAgentSuffix = "Version/17.0 Safari/605.1.15"
	}
	initialURL := src.BaseURL
	if src.Access == source.AccessToken {
		initialURL = "about:blank"
	}
	wv, err := win.NewWebView(mygo.WebViewOptions{URL: initialURL, Page: opts})
	if err != nil {
		return nil, err
	}
	page := wv.Page()
	page.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if e.URL != "about:blank" && !isWebURL(e.URL) {
			e.PreventDefault()
		}
	})
	page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		if req.UserInitiated && isWebURL(req.URL) && !strings.HasPrefix(req.URL, "about:") {
			_ = page.LoadURL(req.URL)
		}
		return nil
	})
	return wv, nil
}

// mygoCameraQRHost wraps mygo/plugins/camera for live in-app QR scanning on Android/iOS.
type mygoCameraQRHost struct {
	mu  sync.Mutex
	win *mygo.Window
	cam *camera.Camera
}

func newMygoCameraQRHost(win *mygo.Window) *mygoCameraQRHost {
	return &mygoCameraQRHost{win: win}
}

func (h *mygoCameraQRHost) Start(onCode func(text string)) error {
	h.Stop()
	h.mu.Lock()
	win := h.win
	h.mu.Unlock()
	if win == nil || win.IsDestroyed() {
		return fmt.Errorf("camera window unavailable")
	}
	cam, err := camera.New(win, camera.Options{
		Front: false,
		OnCode: func(code camera.Code) {
			if onCode != nil && code.Text != "" {
				onCode(code.Text)
			}
		},
	})
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.cam = cam
	h.mu.Unlock()
	return nil
}

func (h *mygoCameraQRHost) Widget() ui.NativeWebView {
	h.mu.Lock()
	cam := h.cam
	h.mu.Unlock()
	if cam == nil {
		return nil
	}
	return cam
}

func (h *mygoCameraQRHost) Stop() {
	h.mu.Lock()
	cam := h.cam
	h.cam = nil
	h.mu.Unlock()
	if cam != nil {
		cam.Destroy()
	}
}
