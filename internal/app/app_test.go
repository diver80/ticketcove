package app

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/diver80/ticketcove/internal/jira"
	"github.com/diver80/ticketcove/internal/source"
	"github.com/diver80/ticketcove/internal/status"
	"github.com/diver80/ticketcove/internal/transport"
)

type fakeBrowser struct{ loaded []string }

func (b *fakeBrowser) LoadURL(u string) error { b.loaded = append(b.loaded, u); return nil }

func testApp(t *testing.T) (*App, *fakeBrowser) {
	t.Helper()
	a := newApp(source.Store{Path: filepath.Join(t.TempDir(), "config.json")}, "")
	a.now = func() time.Time { return time.Date(2026, 12, 16, 9, 5, 0, 0, time.UTC) }
	a.saveChangelog = func() { _ = a.changelog.Save() }
	web := &fakeBrowser{}
	a.attach = func(it *item) error {
		if it.src.Access == source.AccessSession {
			it.web = web
		}
		return nil
	}
	a.ensureWeb = func(it *item) error {
		it.web = web
		return nil
	}
	return a, web
}

func sampleTickets() []source.Ticket {
	return []source.Ticket{
		{SourceID: "s", SourceName: "Customer A", SourceColor: "#38bdf8", Key: "OPS-1", Title: "Fix login", Status: "To Do", Column: source.ColumnOpen, Priority: "High", URL: "https://a.example/browse/OPS-1"},
		{SourceID: "s", SourceName: "Customer A", SourceColor: "#38bdf8", Key: "OPS-2", Title: "Review firewall", Status: "In Review", Column: source.ColumnWIP, Priority: "Medium", URL: "https://a.example/browse/OPS-2"},
		{SourceID: "t", SourceName: "Customer B", SourceColor: "#a78bfa", Key: "INC001", Title: "Mail down", Status: "On Hold", Column: source.ColumnWIP, Waiting: true, Type: "Incident", Priority: "Critical", URL: "https://b.example/incident.do?sys_id=1"},
		{SourceID: "s", SourceName: "Customer A", SourceColor: "#38bdf8", Key: "OPS-3", Title: "Old thing", Status: "Closed", Column: source.ColumnDone, Priority: "Low", URL: "https://a.example/browse/OPS-3"},
	}
}

func TestAddSessionAndTokenSourcesAndEdit(t *testing.T) {
	a, _ := testApp(t)

	// 1. Add ServiceNow session source -> opens Ticket/Browser sign-in view.
	a.openAddDialog()
	a.fName.Set("Customer B")
	a.fKind.Set(labelServiceNow)
	a.fURL.Set("acme.service-now.com/now/nav")
	a.submitAdd()

	items := a.items.Peek()
	if len(items) != 1 || a.fErr.Peek() != "" {
		t.Fatalf("items = %d, form error = %q", len(items), a.fErr.Peek())
	}
	sn := items[0]
	if sn.src.Kind != source.KindServiceNow || sn.src.BaseURL != "https://acme.service-now.com" || sn.src.Access != source.AccessSession {
		t.Errorf("source = %+v", sn.src)
	}
	if a.mode.Peek() != modeTicket || !sn.needLogin.Peek() || a.addOpen.Peek() {
		t.Error("a new session source should show its sign-in view")
	}

	// 2. Add Jira API token source -> stays on Board.
	a.openAddDialog()
	a.fName.Set("Customer A")
	a.fKind.Set(labelJira)
	a.fAccess.Set(labelToken)
	a.fURL.Set("https://a.atlassian.net")
	a.fEmail.Set("me@a.de")
	a.fToken.Set("ATATT123456")
	a.submitAdd()

	if len(a.items.Peek()) != 2 || a.fErr.Peek() != "" {
		t.Fatalf("items = %d, err = %q", len(a.items.Peek()), a.fErr.Peek())
	}
	if a.mode.Peek() != modeBoard {
		t.Errorf("token source mode = %d, want modeBoard", a.mode.Peek())
	}

	// 3. Edit existing source preserves ID and updates name & tray flag.
	jiraItem := a.items.Peek()[1]
	a.openEditDialog(jiraItem)
	a.fName.Set("Customer A Renamed")
	a.fShowTray.Set(false)
	a.submitAdd()
	if jiraItem.src.Name != "Customer A Renamed" || !jiraItem.src.HideTray {
		t.Errorf("edited source = %+v", jiraItem.src)
	}

	// 4. Reject insecure http URL.
	a.openAddDialog()
	a.fName.Set("Bad")
	a.fAccess.Set(labelSession)
	a.fURL.Set("http://insecure.example")
	a.submitAdd()
	if len(a.items.Peek()) != 2 || a.fErr.Peek() == "" {
		t.Error("an http source was accepted")
	}
}

func TestAutoMigrationOnLoad(t *testing.T) {
	dir := t.TempDir()
	jqaPath := filepath.Join(dir, "jqa.json")
	_ = os.WriteFile(jqaPath, []byte(`{
		"instances": [{"id":"j1","name":"Prod Jira","base_url":"https://prod.atlassian.net","email":"u@p.de","api_token":"ATATT999","color":"#10b981"}],
		"branch_prefix": "task/"
	}`), 0o600)

	a := newApp(source.Store{Path: filepath.Join(dir, "config.json")}, jqaPath)
	a.attach = func(*item) error { return nil }
	a.statusClient = nil
	a.load()

	if len(a.items.Peek()) != 1 || a.items.Peek()[0].src.Name != "Prod Jira" {
		t.Fatalf("migrated items = %+v", a.items.Peek())
	}
	if !strings.Contains(a.notice.Peek(), "Imported 1 Jira source") {
		t.Errorf("notice = %q", a.notice.Peek())
	}
	if a.settings.EffectiveBranchPrefix() != "task/" {
		t.Errorf("branch prefix = %q", a.settings.EffectiveBranchPrefix())
	}
}

func TestFetchedTransitionsAndNotifications(t *testing.T) {
	a, _ := testApp(t)
	var notifs []notificationEvent
	a.onNotify = func(n notificationEvent) { notifs = append(notifs, n) }

	it := newItem(source.Source{ID: "s", Name: "Customer A", Kind: source.KindJira, Access: source.AccessSession, BaseURL: "https://a.example", Color: "#38bdf8"})
	a.items.Set([]*item{it})
	a.selected.Set("s")

	// Session expiry switches to ticket/browser pane.
	a.fetched(it, nil, transport.ErrLoginRequired)
	if !it.needLogin.Peek() || a.mode.Peek() != modeTicket || it.status.Peek() != "Sign-in required" {
		t.Fatalf("after 401: needLogin=%v mode=%d status=%q", it.needLogin.Peek(), a.mode.Peek(), it.status.Peek())
	}

	// First successful fetch returns to board.
	a.fetched(it, sampleTickets()[:2], nil)
	if it.needLogin.Peek() || a.mode.Peek() != modeBoard || len(it.tickets.Peek()) != 2 {
		t.Fatalf("after login: needLogin=%v mode=%d len=%d", it.needLogin.Peek(), a.mode.Peek(), len(it.tickets.Peek()))
	}

	// Subsequent refresh with a @mention change & new ticket triggers notifications,
	// except for tickets opened within the last 15 minutes.
	a.recentlyOpened["OPS-1"] = a.now().Add(-5 * time.Minute)
	ch := &jira.SourceChanges{
		Watermark: a.now(),
		Complete:  true,
		Entries: []jira.ChangeEntry{
			{ID: "c:1", SourceID: "s", BaseURL: "https://a.example", IssueKey: "OPS-1", Kind: jira.ChangeComment, Mentioned: true, Author: "Bob", Text: "silenced", At: a.now()},
			{ID: "c:2", SourceID: "s", BaseURL: "https://a.example", IssueKey: "OPS-2", Kind: jira.ChangeComment, Mentioned: true, Author: "Alice", Text: "@Me check PR", CommentID: "42", At: a.now()},
		},
	}
	a.fetchedOutcome(it, fetchOutcome{tickets: sampleTickets()[:2], changes: ch})
	if len(notifs) != 1 || notifs[0].Key != "OPS-2" || !strings.Contains(notifs[0].URL, "focusedCommentId=42") {
		t.Fatalf("notifications = %+v", notifs)
	}
	if a.unreadChanges("s") != 2 {
		t.Errorf("unread changes = %d, want 2", a.unreadChanges("s"))
	}

	// Clicking the notification opens the ticket URL.
	web := &fakeBrowser{}
	it.web = web
	a.handleNotificationClick(notifs[0].ID)
	if a.mode.Peek() != modeTicket || len(web.loaded) != 1 || !strings.Contains(web.loaded[0], "focusedCommentId=42") {
		t.Errorf("after notif click: mode=%d loaded=%v", a.mode.Peek(), web.loaded)
	}

	// Routine error keeps tickets intact and marks error state.
	a.fetched(it, nil, errors.New("HTTP 403: acl"))
	if len(it.tickets.Peek()) != 2 || !it.hasError.Peek() || !strings.Contains(it.status.Peek(), "403") {
		t.Errorf("after error: status=%q err=%v", it.status.Peek(), it.hasError.Peek())
	}
}

type stubDoer struct {
	calls chan string
	err   error
}

func (d *stubDoer) Do(_ context.Context, req transport.Request) (transport.Response, error) {
	d.calls <- req.Path
	if d.err != nil {
		return transport.Response{}, d.err
	}
	return transport.Response{Status: 200, Body: []byte(`{"result":[]}`)}, nil
}

func TestPageLoadedRefreshesOnceSignedIn(t *testing.T) {
	a, _ := testApp(t)
	posted := make(chan func(), 1)
	a.post = func(fn func()) { posted <- fn }
	doer := &stubDoer{calls: make(chan string, 4)}
	onSource := false
	it := newItem(source.Source{ID: "s", Kind: source.KindServiceNow, Access: source.AccessSession, BaseURL: "https://a.example"})
	it.doer, it.onSource = doer, func() bool { return onSource }
	it.needLogin.Set(true)
	a.items.Set([]*item{it})
	a.selected.Set("s")
	a.mode.Set(modeTicket)

	a.pageLoaded(it)
	if it.busy.Peek() {
		t.Fatal("fetched while on sign-in page")
	}
	onSource = true
	a.pageLoaded(it)
	if !it.busy.Peek() {
		t.Fatal("no refresh after sign-in")
	}
	select {
	case fn := <-posted:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("refresh never finished")
	}
	if it.busy.Peek() || it.needLogin.Peek() || a.mode.Peek() != modeBoard || len(doer.calls) != 1 {
		t.Fatalf("busy=%v needLogin=%v mode=%d calls=%d", it.busy.Peek(), it.needLogin.Peek(), a.mode.Peek(), len(doer.calls))
	}
}

func TestRemoveSelectsNextAndForgetsSource(t *testing.T) {
	a, _ := testApp(t)
	var detached []string
	a.detach = func(it *item, clear bool) {
		if clear {
			detached = append(detached, it.src.ID)
		}
	}
	one := newItem(source.Source{ID: "1", Name: "One", Kind: source.KindJira, Access: source.AccessSession, BaseURL: "https://1.example"})
	two := newItem(source.Source{ID: "2", Name: "Two", Kind: source.KindJira, Access: source.AccessSession, BaseURL: "https://2.example"})
	a.items.Set([]*item{one, two})
	a.selected.Set("1")
	a.remove(one)
	if a.selected.Peek() != "2" || len(a.items.Peek()) != 1 || !slices.Equal(detached, []string{"1"}) {
		t.Fatalf("selected=%q items=%d detached=%v", a.selected.Peek(), len(a.items.Peek()), detached)
	}
}

func TestViewsBoardChangesStatusAndFlyout(t *testing.T) {
	a, web := testApp(t)
	var copied string
	a.copyText = func(s string) { copied = s }

	tester := ui.NewTester(a.view, 1240, 760)
	defer tester.Close()

	if _, ok := tester.Find("No source yet"); !ok {
		t.Fatalf("empty state missing: %v", tester.Texts())
	}

	s1 := newItem(source.Source{ID: "s", Name: "Customer A", Kind: source.KindJira, Access: source.AccessToken, BaseURL: "https://a.example", Color: "#38bdf8"})
	s2 := newItem(source.Source{ID: "t", Name: "Customer B", Kind: source.KindServiceNow, Access: source.AccessSession, BaseURL: "https://b.example", Color: "#a78bfa"})
	a.items.Set([]*item{s1, s2})
	a.selected.Set(selectedAll)
	tix := sampleTickets()
	a.fetched(s1, []source.Ticket{tix[0], tix[1], tix[3]}, nil)
	a.fetched(s2, []source.Ticket{tix[2]}, nil)
	tester.Frame()

	texts := tester.Texts()
	for _, want := range []string{"All Sources", "Customer A", "Customer B", "Open  1", "WIP  2", "Done  1", "OPS-1", "INC001"} {
		if !slices.Contains(texts, want) {
			t.Errorf("board missing %q in %v", want, texts)
		}
	}

	// Open ticket -> shows Ticket header actions and loads URL lazily in web view.
	a.openTicket(s1, tix[0])
	tester.Frame()
	if a.mode.Peek() != modeTicket || len(web.loaded) != 1 || web.loaded[0] != "https://a.example/browse/OPS-1" {
		t.Fatalf("open ticket: mode=%d loaded=%v", a.mode.Peek(), web.loaded)
	}
	a.copyTicketBranch(tix[0])
	if copied != "feature/OPS-1-fix-login" {
		t.Errorf("copied branch = %q", copied)
	}

	// Status view renders Atlassian incidents and services.
	a.statusReport.Set(status.Report{
		OverallIndicator: status.IndicatorMinor,
		OverallText:      "Minor Service Outage",
		LastChecked:      a.now(),
		ActiveIncidents:  []status.Incident{{ID: "i1", Name: "Jira Webhook Delay", Impact: "minor", Status: "monitoring", Body: "Monitoring fix."}},
		Services:         []status.ServiceStatus{{Name: "Jira Software", Indicator: status.IndicatorMinor, Description: "Degraded Performance"}},
	})
	a.mode.Set(modeStatus)
	tester.Frame()
	statusTexts := tester.Texts()
	for _, want := range []string{"Atlassian Cloud Status", "Jira Webhook Delay", "Jira Software"} {
		if !slices.Contains(statusTexts, want) {
			t.Errorf("status view missing %q in %v", want, statusTexts)
		}
	}

	// Flyout view renders compact ticket list.
	flyTester := ui.NewTester(a.flyoutView, 390, 490)
	defer flyTester.Close()
	a.flyoutSource.Set(selectedAll)
	flyTester.Frame()
	flyTexts := flyTester.Texts()
	for _, want := range []string{"TicketCove", "OPS-1", "INC001", "Atlassian: 1 incident(s)"} {
		if !slices.Contains(flyTexts, want) {
			t.Errorf("flyout missing %q in %v", want, flyTexts)
		}
	}
}

func TestBeaconAndFallbackTrayIconsAreValidPNG(t *testing.T) {
	for _, raw := range [][]byte{
		renderBeaconPNG("#38bdf8", false, false),
		renderBeaconPNG("#a78bfa", true, false),
		renderBeaconPNG("#10b981", false, true),
		renderFallbackTrayPNG(),
	} {
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("invalid PNG: %v", err)
		}
		if img.Bounds().Dx() != 32 || img.Bounds().Dy() != 32 {
			t.Errorf("icon size = %v, want 32x32", img.Bounds())
		}
	}

	appIcon, err := png.Decode(bytes.NewReader(RenderAppIconPNG(128)))
	if err != nil || appIcon.Bounds().Dx() != 128 || appIcon.Bounds().Dy() != 128 {
		t.Fatalf("app icon = %v, %v", appIcon, err)
	}
}

func TestMailCoveThemesSwitchLive(t *testing.T) {
	a, _ := testApp(t)
	a.openSettingsDialog()
	a.sTheme.Set(themeLabelFor("preset", "tokyo-night"))
	a.submitSettings()

	if a.settings.ThemeMode != "preset" || a.settings.ThemePreset != "tokyo-night" {
		t.Fatalf("theme settings = %q / %q", a.settings.ThemeMode, a.settings.ThemePreset)
	}
	th := a.uiTheme.Peek()
	if th == nil || !th.Dark {
		t.Fatalf("expected dark Tokyo Night theme, got %+v", th)
	}
}

func TestLANQRTransferFlow(t *testing.T) {
	sender, _ := testApp(t)
	s1 := newItem(source.Source{ID: "s1", Name: "Customer A", Kind: source.KindJira, Access: source.AccessToken, BaseURL: "https://a.atlassian.net", Email: "u@a.de", APIToken: "ATATT123", Color: "#38bdf8"})
	sender.items.Set([]*item{s1})
	sender.settings.ThemeMode = "preset"
	sender.settings.ThemePreset = "nord"

	sender.startLANQR()
	defer sender.stopLANQR()
	if sender.lanSession == nil || sender.lanQRImg.Peek() == nil || sender.lanURI.Peek() == "" {
		t.Fatalf("sender LAN QR did not start: msg=%q", sender.lanMsg.Peek())
	}

	// Receiver accepts pairing link via confirmation dialog.
	receiver, _ := testApp(t)
	done := make(chan func(), 1)
	receiver.post = func(fn func()) { done <- fn }
	receiver.offerPairingLink(sender.lanURI.Peek())
	if !receiver.pairLinkOpen.Peek() {
		t.Fatal("pairing link dialog did not open")
	}
	receiver.confirmPairingLink()
	select {
	case fn := <-done:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("LAN import did not complete")
	}
	if len(receiver.items.Peek()) != 1 || receiver.items.Peek()[0].src.Name != "Customer A" || receiver.settings.ThemePreset != "nord" {
		t.Fatalf("receiver state after LAN QR = items:%d theme:%q msg:%q", len(receiver.items.Peek()), receiver.settings.ThemePreset, receiver.lanMsg.Peek())
	}
}
