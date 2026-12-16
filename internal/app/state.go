// Package app is TicketCove's native UI and the glue between sources,
// transports, the unified board, changelog, Atlassian status and menu bar trays.
package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/diver80/ticketcove/internal/jira"
	"github.com/diver80/ticketcove/internal/lansync"
	"github.com/diver80/ticketcove/internal/servicenow"
	"github.com/diver80/ticketcove/internal/source"
	"github.com/diver80/ticketcove/internal/status"
	"github.com/diver80/ticketcove/internal/theme"
	"github.com/diver80/ticketcove/internal/transport"
)

// Selected source sentinel meaning "show all sources merged".
const selectedAll = "__all__"

// Views of the main pane.
const (
	modeBoard = iota
	modeChanges
	modeTicket
	modeStatus
)

const (
	fetchTimeout      = 45 * time.Second
	recentOpenSilence = 15 * time.Minute
)

// Kind and access labels in the source dialog.
const (
	labelJira       = "Jira"
	labelServiceNow = "ServiceNow"
	labelToken      = "API Token"
	labelSession    = "Browser Session"
)

// Sort mode labels.
const (
	sortLabelSource   = "Source order"
	sortLabelUpdated  = "Last updated"
	sortLabelPriority = "Priority"
	sortLabelStatus   = "Status"
)

// browser is what the app needs from a source's web view.
type browser interface {
	LoadURL(url string) error
}

// notificationEvent describes a desktop alert triggered by a refresh.
type notificationEvent struct {
	ID       string
	Title    string
	Subtitle string
	Body     string
	SourceID string
	Key      string
	URL      string
}

// item is one source at run time. Its fields are owned by the UI thread.
type item struct {
	src  source.Source
	doer transport.Doer
	// web shows the source's pages; nil until attached (token sources create it lazily).
	web browser
	// widget is the web view as an element of the UI; nil in tests or before creation.
	widget ui.NativeWebView
	// onSource reports whether the web view shows the source itself.
	onSource func() bool
	identity jira.UserIdentity

	status    *ui.Signal[string]
	needLogin *ui.Signal[bool]
	hasError  *ui.Signal[bool]
	busy      *ui.Signal[bool]
	tickets   *ui.Signal[[]source.Ticket]
	loaded    bool
}

func newItem(src source.Source) *item {
	return &item{
		src:       src,
		status:    ui.NewSignal("Not loaded yet"),
		needLogin: ui.NewSignal(false),
		hasError:  ui.NewSignal(false),
		busy:      ui.NewSignal(false),
		tickets:   ui.NewSignalFunc[[]source.Ticket](nil, nil),
	}
}

func (it *item) openCount() int {
	n := 0
	for _, t := range it.tickets.Get() {
		if t.Column != source.ColumnDone {
			n++
		}
	}
	return n
}

func (it *item) columnCount(col source.Column) int {
	n := 0
	for _, t := range it.tickets.Get() {
		if t.Column == col {
			n++
		}
	}
	return n
}

// App holds all UI state. Owned by the UI thread; background work hands
// results back via post.
type App struct {
	store        source.Store
	jqaPath      string
	settings     source.Settings
	changelog    *jira.ChangeLog
	statusClient *status.Client

	post              func(fn func())
	attach            func(it *item) error
	ensureWeb         func(it *item) error
	detach            func(it *item, clearSession bool)
	onTraysChanged    func()
	onSettingsChanged func()
	onShowMain        func()
	onHideFlyout      func()
	onNotify          func(n notificationEvent)
	copyText          func(text string)
	openExternal      func(u string)
	saveChangelog     func()
	now               func() time.Time

	items         *ui.Signal[[]*item]
	selected      *ui.Signal[string]
	mode          *ui.Signal[int]
	search        *ui.Signal[string]
	sortMode      *ui.Signal[string]
	hiddenSources *ui.Signal[map[string]bool]
	notice        *ui.Signal[string]

	// Embedded ticket view state.
	activeTicket       *ui.Signal[source.Ticket]
	activeTicketSource *ui.Signal[string]
	activeTicketURL    *ui.Signal[string]
	recentlyOpened     map[string]time.Time
	notifTargets       map[string]notificationEvent

	// Changes tab state.
	changesRev          *ui.Signal[uint64]
	changesHideOwn      *ui.Signal[bool]
	changesTicketFilter *ui.Signal[string]

	// Atlassian Cloud status state.
	statusReport *ui.Signal[status.Report]
	statusBusy   *ui.Signal[bool]

	// Menu-bar flyout state.
	flyoutSource *ui.Signal[string]
	flyoutSearch *ui.Signal[string]

	// Add / edit source dialog state.
	addOpen    *ui.Signal[bool]
	editingID  *ui.Signal[string]
	fName      *ui.Signal[string]
	fKind      *ui.Signal[string]
	fAccess    *ui.Signal[string]
	fURL       *ui.Signal[string]
	fEmail     *ui.Signal[string]
	fToken     *ui.Signal[string]
	fQuery     *ui.Signal[string]
	fTable     *ui.Signal[string]
	fColor     *ui.Signal[string]
	fShowTray  *ui.Signal[bool]
	fChangesOn *ui.Signal[bool]
	fErr       *ui.Signal[string]

	// Theme state (ported from MailCove palettes).
	uiTheme *ui.Signal[*ui.Theme]
	palette theme.Palette

	// LAN QR config transfer state.
	lanSession     *lansync.Session
	liveQRHost     LiveQRScannerHost
	lanQRImg       *ui.Signal[ui.ImageSource]
	lanURI         *ui.Signal[string]
	lanImportURI   *ui.Signal[string]
	lanMsg         *ui.Signal[string]
	lanErr         *ui.Signal[bool]
	lanBusy        *ui.Signal[bool]
	lanLiveScan    *ui.Signal[bool]
	pairLinkOpen   *ui.Signal[bool]
	pairLinkURI    *ui.Signal[string]
	pendingPairURI string

	// Settings dialog state.
	settingsOpen    *ui.Signal[bool]
	sTheme          *ui.Signal[string]
	sPoll           *ui.Signal[string]
	sBranchPrefix   *ui.Signal[string]
	sSortMode       *ui.Signal[string]
	sHideJiraHeader *ui.Signal[bool]
	sGlobalHotKey   *ui.Signal[bool]
	sNotifications  *ui.Signal[bool]
	sStatusCheck    *ui.Signal[bool]
	sLaunchAtLogin  *ui.Signal[bool]
	sErr            *ui.Signal[string]
}

func newApp(store source.Store, jqaPath string) *App {
	a := &App{
		store:               store,
		jqaPath:             jqaPath,
		changelog:           jira.OpenChangeLog(store.ChangelogPath()),
		statusClient:        status.NewClient(),
		post:                func(fn func()) { fn() },
		attach:              func(*item) error { return nil },
		ensureWeb:           func(*item) error { return nil },
		detach:              func(*item, bool) {},
		onTraysChanged:      func() {},
		onSettingsChanged:   func() {},
		onShowMain:          func() {},
		onHideFlyout:        func() {},
		onNotify:            func(notificationEvent) {},
		copyText:            func(string) {},
		openExternal:        func(string) {},
		now:                 time.Now,
		items:               ui.NewSignalFunc[[]*item](nil, nil),
		selected:            ui.NewSignal(selectedAll),
		mode:                ui.NewSignal(modeBoard),
		search:              ui.NewSignal(""),
		sortMode:            ui.NewSignal(sortLabelSource),
		hiddenSources:       ui.NewSignalFunc(map[string]bool{}, nil),
		notice:              ui.NewSignal(""),
		activeTicket:        ui.NewSignalFunc(source.Ticket{}, nil),
		activeTicketSource:  ui.NewSignal(""),
		activeTicketURL:     ui.NewSignal(""),
		recentlyOpened:      map[string]time.Time{},
		notifTargets:        map[string]notificationEvent{},
		changesRev:          ui.NewSignal[uint64](0),
		changesHideOwn:      ui.NewSignal(false),
		changesTicketFilter: ui.NewSignal(""),
		statusReport:        ui.NewSignalFunc(status.Report{OverallIndicator: status.IndicatorNone, OverallText: "Not checked yet"}, nil),
		statusBusy:          ui.NewSignal(false),
		flyoutSource:        ui.NewSignal(selectedAll),
		flyoutSearch:        ui.NewSignal(""),
		addOpen:             ui.NewSignal(false),
		editingID:           ui.NewSignal(""),
		fName:               ui.NewSignal(""),
		fKind:               ui.NewSignal(labelJira),
		fAccess:             ui.NewSignal(labelToken),
		fURL:                ui.NewSignal(""),
		fEmail:              ui.NewSignal(""),
		fToken:              ui.NewSignal(""),
		fQuery:              ui.NewSignal(""),
		fTable:              ui.NewSignal(""),
		fColor:              ui.NewSignal(source.DefaultColor(0)),
		fShowTray:           ui.NewSignal(true),
		fChangesOn:          ui.NewSignal(true),
		fErr:                ui.NewSignal(""),
		uiTheme:             ui.NewSignalFunc[*ui.Theme](nil, nil),
		lanQRImg:            ui.NewSignalFunc[ui.ImageSource](nil, nil),
		lanURI:              ui.NewSignal(""),
		lanImportURI:        ui.NewSignal(""),
		lanMsg:              ui.NewSignal(""),
		lanErr:              ui.NewSignal(false),
		lanBusy:             ui.NewSignal(false),
		lanLiveScan:         ui.NewSignal(false),
		pairLinkOpen:        ui.NewSignal(false),
		pairLinkURI:         ui.NewSignal(""),
		settingsOpen:        ui.NewSignal(false),
		sTheme:              ui.NewSignal(themeLabelFor("auto", "")),
		sPoll:               ui.NewSignal("300"),
		sBranchPrefix:       ui.NewSignal(source.DefaultBranchPrefix),
		sSortMode:           ui.NewSignal(sortLabelSource),
		sHideJiraHeader:     ui.NewSignal(true),
		sGlobalHotKey:       ui.NewSignal(true),
		sNotifications:      ui.NewSignal(true),
		sStatusCheck:        ui.NewSignal(true),
		sLaunchAtLogin:      ui.NewSignal(false),
		sErr:                ui.NewSignal(""),
	}
	a.saveChangelog = func() {
		go func() { _ = a.changelog.Save() }()
	}
	a.applyTheme()
	return a
}

func sortModeToLabel(m string) string {
	switch m {
	case source.SortUpdated:
		return sortLabelUpdated
	case source.SortPriority:
		return sortLabelPriority
	case source.SortStatus:
		return sortLabelStatus
	default:
		return sortLabelSource
	}
}

func sortLabelToMode(l string) string {
	switch l {
	case sortLabelUpdated:
		return source.SortUpdated
	case sortLabelPriority:
		return source.SortPriority
	case sortLabelStatus:
		return source.SortStatus
	default:
		return source.SortSource
	}
}

// current returns the selected single item, or nil when "All Sources" or none is selected.
func (a *App) current() *item {
	id := a.selected.Get()
	if id == "" || id == selectedAll {
		return nil
	}
	return a.itemByID(id)
}

func (a *App) itemByID(id string) *item {
	for _, it := range a.items.Get() {
		if it.src.ID == id {
			return it
		}
	}
	return nil
}

func (a *App) itemByIDPeek(id string) *item {
	for _, it := range a.items.Peek() {
		if it.src.ID == id {
			return it
		}
	}
	return nil
}

// load reads (or migrates from jira-quick-access) the config, attaches sources,
// starts initial fetches and status check.
func (a *App) load() {
	cfg, migrated, err := a.store.LoadOrMigrate(a.jqaPath)
	if err != nil {
		a.notice.Set("Could not read settings: " + err.Error())
		return
	}
	a.settings = cfg.Settings
	a.applyTheme()
	a.sortMode.Set(sortModeToLabel(cfg.Settings.SortMode))
	a.changesHideOwn.Set(cfg.Settings.ChangesHideOwn)

	var items []*item
	for i, src := range cfg.Sources {
		if src.Color == "" {
			src.Color = source.DefaultColor(i)
		}
		it := newItem(src)
		if err := a.attach(it); err != nil {
			it.hasError.Set(true)
			it.status.Set("Attach error: " + err.Error())
		}
		items = append(items, it)
	}
	a.items.Set(items)
	if len(items) == 1 {
		a.selected.Set(items[0].src.ID)
	} else {
		a.selected.Set(selectedAll)
	}
	if migrated > 0 {
		a.notice.Set(fmt.Sprintf("Imported %d Jira source(s) from Jira Quick Access.", migrated))
	}
	a.retainChangelog()
	a.onSettingsChanged()
	a.onTraysChanged()

	// Kick off immediate fetch for token sources (session sources fetch once their page loads).
	for _, it := range items {
		if it.src.Access == source.AccessToken {
			a.refresh(it)
		}
	}
	if !a.settings.StatusCheckDisabled {
		a.refreshStatus()
	}
}

func (a *App) retainChangelog() {
	var ids []string
	for _, it := range a.items.Peek() {
		if !it.src.ChangesDisabled {
			ids = append(ids, it.src.ID)
		}
	}
	a.changelog.Retain(ids)
	a.changesRev.Set(a.changelog.Version())
}

func (a *App) save() {
	cfg := source.Config{Settings: a.settings}
	for _, it := range a.items.Peek() {
		cfg.Sources = append(cfg.Sources, it.src)
	}
	if err := a.store.Save(cfg); err != nil {
		a.notice.Set("Could not save settings: " + err.Error())
	}
}

// openAddDialog resets the source form for creating a new source.
func (a *App) openAddDialog() {
	a.editingID.Set("")
	a.fName.Set("")
	a.fKind.Set(labelJira)
	a.fAccess.Set(labelToken)
	a.fURL.Set("")
	a.fEmail.Set("")
	a.fToken.Set("")
	a.fQuery.Set("")
	a.fTable.Set("")
	a.fColor.Set(source.DefaultColor(len(a.items.Peek())))
	a.fShowTray.Set(true)
	a.fChangesOn.Set(true)
	a.fErr.Set("")
	a.addOpen.Set(true)
}

// openEditDialog loads an existing source into the dialog.
func (a *App) openEditDialog(it *item) {
	if it == nil {
		return
	}
	a.editingID.Set(it.src.ID)
	a.fName.Set(it.src.Name)
	if it.src.Kind == source.KindServiceNow {
		a.fKind.Set(labelServiceNow)
		a.fAccess.Set(labelSession)
	} else {
		a.fKind.Set(labelJira)
		if it.src.Access == source.AccessToken {
			a.fAccess.Set(labelToken)
		} else {
			a.fAccess.Set(labelSession)
		}
	}
	a.fURL.Set(it.src.BaseURL)
	a.fEmail.Set(it.src.Email)
	a.fToken.Set(it.src.APIToken)
	a.fQuery.Set(it.src.Query)
	a.fTable.Set(it.src.Table)
	a.fColor.Set(it.src.EffectiveColor())
	a.fShowTray.Set(!it.src.HideTray)
	a.fChangesOn.Set(!it.src.ChangesDisabled)
	a.fErr.Set("")
	a.addOpen.Set(true)
}

// submitAdd validates and creates or updates a source.
func (a *App) submitAdd() {
	kind := source.KindJira
	access := source.AccessToken
	if a.fKind.Peek() == labelServiceNow {
		kind = source.KindServiceNow
		access = source.AccessSession
	} else if a.fAccess.Peek() == labelSession {
		access = source.AccessSession
	}

	editID := a.editingID.Peek()
	id := editID
	if id == "" {
		id = source.NewID()
	}

	src, err := source.Source{
		ID:              id,
		Name:            a.fName.Peek(),
		Kind:            kind,
		Access:          access,
		BaseURL:         a.fURL.Peek(),
		Email:           a.fEmail.Peek(),
		APIToken:        a.fToken.Peek(),
		Query:           a.fQuery.Peek(),
		Table:           a.fTable.Peek(),
		Color:           source.NormalizeColor(a.fColor.Peek(), source.DefaultColor(len(a.items.Peek()))),
		HideTray:        !a.fShowTray.Peek(),
		ChangesDisabled: !a.fChangesOn.Peek(),
	}.Validate()
	if err != nil {
		a.fErr.Set(err.Error())
		return
	}

	if editID != "" {
		existing := a.itemByIDPeek(editID)
		if existing != nil {
			needReattach := existing.src.BaseURL != src.BaseURL ||
				existing.src.Kind != src.Kind ||
				existing.src.Access != src.Access ||
				existing.src.Email != src.Email ||
				existing.src.APIToken != src.APIToken
			existing.src = src
			if needReattach {
				a.detach(existing, false)
				existing.web, existing.widget, existing.doer, existing.onSource = nil, nil, nil, nil
				existing.loaded = false
				if err := a.attach(existing); err != nil {
					a.fErr.Set("Could not reattach source: " + err.Error())
					return
				}
			}
			// Trigger signal update for items list so sidebar/trays re-render.
			a.items.Set(append([]*item(nil), a.items.Peek()...))
			a.save()
			a.retainChangelog()
			a.onTraysChanged()
			a.addOpen.Set(false)
			a.refresh(existing)
			return
		}
	}

	it := newItem(src)
	if err := a.attach(it); err != nil {
		a.fErr.Set("Could not attach source: " + err.Error())
		return
	}
	a.items.Set(append(append([]*item(nil), a.items.Peek()...), it))
	a.save()
	a.onTraysChanged()
	a.selected.Set(src.ID)
	a.addOpen.Set(false)

	if src.Access == source.AccessSession {
		it.needLogin.Set(true)
		it.status.Set("Sign in to continue")
		a.activeTicketSource.Set(src.ID)
		a.activeTicket.Set(source.Ticket{SourceID: src.ID, SourceName: src.Name, Title: "Sign in to " + src.Name, URL: src.BaseURL})
		a.activeTicketURL.Set(src.BaseURL)
		a.mode.Set(modeTicket)
	} else {
		it.status.Set("Loading…")
		a.mode.Set(modeBoard)
		a.refresh(it)
	}
}

// remove forgets a source together with its saved sign-in and changelog.
func (a *App) remove(it *item) {
	if it == nil {
		return
	}
	var rest []*item
	for _, other := range a.items.Peek() {
		if other != it {
			rest = append(rest, other)
		}
	}
	a.detach(it, true)
	a.items.Set(rest)
	a.save()
	a.retainChangelog()
	a.onTraysChanged()
	if a.selected.Peek() == it.src.ID {
		if len(rest) == 1 {
			a.selected.Set(rest[0].src.ID)
		} else {
			a.selected.Set(selectedAll)
		}
		a.mode.Set(modeBoard)
	}
	if a.activeTicketSource.Peek() == it.src.ID {
		a.activeTicketSource.Set("")
		a.activeTicket.Set(source.Ticket{})
		if a.mode.Peek() == modeTicket {
			a.mode.Set(modeBoard)
		}
	}
}

// applyTheme resolves the active MailCove/Omarchy palette and pushes it to the UI signal.
func (a *App) applyTheme() {
	pal, _ := theme.ResolveActive(theme.Config{
		Mode:   a.settings.ThemeMode,
		Preset: a.settings.ThemePreset,
	})
	a.palette = pal
	a.uiTheme.Set(PaletteToUITheme(pal))
}

// openSettingsDialog populates the settings dialog from current settings.
func (a *App) openSettingsDialog() {
	a.sTheme.Set(themeLabelFor(a.settings.ThemeMode, a.settings.ThemePreset))
	a.sPoll.Set(strconv.Itoa(int(a.settings.EffectivePollInterval() / time.Second)))
	a.sBranchPrefix.Set(a.settings.EffectiveBranchPrefix())
	a.sSortMode.Set(sortModeToLabel(a.settings.SortMode))
	a.sHideJiraHeader.Set(!a.settings.KeepJiraHeader)
	a.sGlobalHotKey.Set(!a.settings.GlobalHotKeyDisabled)
	a.sNotifications.Set(!a.settings.NotificationsDisabled)
	a.sStatusCheck.Set(!a.settings.StatusCheckDisabled)
	a.sLaunchAtLogin.Set(a.settings.LaunchAtLogin)
	a.sErr.Set("")
	a.settingsOpen.Set(true)
}

func (a *App) submitSettings() {
	pollSec, err := strconv.Atoi(strings.TrimSpace(a.sPoll.Peek()))
	if err != nil || pollSec < 30 {
		a.sErr.Set("Poll interval must be at least 30 seconds")
		return
	}
	a.settings.PollIntervalSec = pollSec
	a.settings.ThemeMode, a.settings.ThemePreset = parseThemeLabel(a.sTheme.Peek())
	a.settings.BranchPrefix = strings.TrimSpace(a.sBranchPrefix.Peek())
	a.settings.SortMode = sortLabelToMode(a.sSortMode.Peek())
	a.settings.KeepJiraHeader = !a.sHideJiraHeader.Peek()
	a.settings.GlobalHotKeyDisabled = !a.sGlobalHotKey.Peek()
	a.settings.NotificationsDisabled = !a.sNotifications.Peek()
	a.settings.StatusCheckDisabled = !a.sStatusCheck.Peek()
	a.settings.LaunchAtLogin = a.sLaunchAtLogin.Peek()
	a.applyTheme()
	a.sortMode.Set(a.sSortMode.Peek())
	a.save()
	a.settingsOpen.Set(false)
	a.onSettingsChanged()
	a.onTraysChanged()
	if !a.settings.StatusCheckDisabled {
		a.refreshStatus()
	}
}

// importFromQuickAccess imports sources from ~/.jira-quick-access/config.json
// that are not already configured (matched by normalized BaseURL).
func (a *App) importFromQuickAccess() {
	path := a.jqaPath
	if path == "" {
		path = source.DefaultQuickAccessConfigPath()
	}
	if path == "" {
		a.sErr.Set("Could not locate ~/.jira-quick-access/config.json")
		return
	}
	cfg, _, err := source.ImportQuickAccess(path)
	if err != nil {
		a.sErr.Set("Import failed: " + err.Error())
		return
	}
	existingURLs := map[string]bool{}
	for _, it := range a.items.Peek() {
		existingURLs[strings.ToLower(it.src.BaseURL)] = true
	}
	added := 0
	items := append([]*item(nil), a.items.Peek()...)
	for _, src := range cfg.Sources {
		if existingURLs[strings.ToLower(src.BaseURL)] {
			continue
		}
		existingURLs[strings.ToLower(src.BaseURL)] = true
		it := newItem(src)
		if err := a.attach(it); err != nil {
			it.hasError.Set(true)
			it.status.Set("Attach error: " + err.Error())
		}
		items = append(items, it)
		added++
	}
	if added == 0 {
		a.notice.Set("All Jira Quick Access instances are already configured.")
		a.settingsOpen.Set(false)
		return
	}
	a.items.Set(items)
	a.save()
	a.onTraysChanged()
	a.notice.Set(fmt.Sprintf("Imported %d new source(s) from Jira Quick Access.", added))
	a.settingsOpen.Set(false)
	for _, it := range items[len(items)-added:] {
		if it.src.Access == source.AccessToken {
			a.refresh(it)
		}
	}
}

type fetchOutcome struct {
	tickets  []source.Ticket
	identity jira.UserIdentity
	changes  *jira.SourceChanges
	err      error
}

// fetchSource runs off the UI thread.
func fetchSource(ctx context.Context, d transport.Doer, src source.Source, cachedID jira.UserIdentity, changeSince time.Time, now time.Time) fetchOutcome {
	if src.Kind == source.KindServiceNow {
		tickets, err := servicenow.Query(ctx, d, src)
		return fetchOutcome{tickets: tickets, err: err}
	}
	me := cachedID
	if me.AccountID == "" && me.Name == "" && me.Key == "" {
		var err error
		me, err = jira.Identity(ctx, d)
		if err != nil {
			return fetchOutcome{err: err}
		}
	}
	tickets, err := jira.Search(ctx, d, src)
	if err != nil {
		return fetchOutcome{identity: me, err: err}
	}
	out := fetchOutcome{tickets: tickets, identity: me}
	if !src.ChangesDisabled {
		ch, cErr := jira.FetchChanges(ctx, d, src, me, changeSince, now)
		if cErr != nil {
			log.Printf("ticketcove: %s changelog: %v", src.Name, cErr)
		} else {
			out.changes = &ch
		}
	}
	return out
}

// refresh reads the item's tickets (and Jira changelog) in the background. UI thread only.
func (a *App) refresh(it *item) {
	if it == nil || it.doer == nil || it.busy.Peek() {
		return
	}
	it.busy.Set(true)
	src, doer, me := it.src, it.doer, it.identity
	since := a.changelog.Watermark(src.ID)
	now := a.now()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
		defer cancel()
		out := fetchSource(ctx, doer, src, me, since, now)
		a.post(func() { a.fetchedOutcome(it, out) })
	}()
}

// fetched applies a simple ticket fetch result (also kept for unit tests).
func (a *App) fetched(it *item, tickets []source.Ticket, err error) {
	a.fetchedOutcome(it, fetchOutcome{tickets: tickets, err: err})
}

func (a *App) fetchedOutcome(it *item, out fetchOutcome) {
	it.busy.Set(false)
	if out.err != nil {
		log.Printf("ticketcove: %s (%s): %v", it.src.Name, it.src.Kind, out.err)
	} else {
		log.Printf("ticketcove: %s (%s): %d tickets", it.src.Name, it.src.Kind, len(out.tickets))
	}
	shown := a.selected.Peek() == it.src.ID
	switch {
	case errors.Is(out.err, transport.ErrLoginRequired):
		it.needLogin.Set(true)
		it.hasError.Set(true)
		if it.src.Access == source.AccessToken {
			it.status.Set("Invalid API token (401)")
		} else {
			it.status.Set("Sign-in required")
			if shown {
				a.signIn(it)
			}
		}
	case out.err != nil:
		it.hasError.Set(true)
		it.status.Set("Error: " + out.err.Error())
	default:
		wasWaiting := it.needLogin.Peek()
		wasLoaded := it.loaded
		prevTickets := it.tickets.Peek()
		now := a.now()

		// Ensure source metadata is always filled on every ticket.
		for i := range out.tickets {
			if out.tickets[i].SourceID == "" {
				out.tickets[i].SourceID = it.src.ID
			}
			if out.tickets[i].SourceName == "" {
				out.tickets[i].SourceName = it.src.Name
			}
			if out.tickets[i].SourceColor == "" {
				out.tickets[i].SourceColor = it.src.EffectiveColor()
			}
		}

		if out.identity.AccountID != "" || out.identity.Name != "" || out.identity.Key != "" {
			it.identity = out.identity
		}
		it.loaded = true
		it.needLogin.Set(false)
		it.hasError.Set(false)
		it.tickets.Set(out.tickets)
		it.status.Set(fmt.Sprintf("%d tickets · updated %s", len(out.tickets), now.Format("15:04")))

		// Record changelog & filter membership changes and fire notifications.
		var notifyEntries []jira.ChangeEntry
		changedLog := false
		if !it.src.ChangesDisabled {
			if out.changes != nil {
				added, history := a.changelog.Merge(it.src.ID, *out.changes, now)
				if len(added) > 0 {
					changedLog = true
					if !history {
						notifyEntries = append(notifyEntries, added...)
					}
				}
			}
			if wasLoaded {
				diff := jira.DiffTickets(prevTickets, out.tickets, it.src, now)
				if added := a.changelog.Add(it.src.ID, diff, now); len(added) > 0 {
					changedLog = true
					notifyEntries = append(notifyEntries, added...)
				}
			}
			if changedLog {
				a.changesRev.Set(a.changelog.Version())
				a.saveChangelog()
			}
		}
		if len(notifyEntries) > 0 && !a.settings.NotificationsDisabled {
			a.emitNotifications(it, notifyEntries, now)
		}

		if wasWaiting && shown && a.mode.Peek() == modeTicket {
			a.mode.Set(modeBoard)
		}
	}
	a.onTraysChanged()
}

func (a *App) emitNotifications(it *item, entries []jira.ChangeEntry, now time.Time) {
	sent := 0
	for _, e := range entries {
		if e.Own || sent >= 3 {
			continue
		}
		if openedAt, ok := a.recentlyOpened[e.IssueKey]; ok && now.Sub(openedAt) < recentOpenSilence {
			continue
		}
		var title, body string
		switch {
		case e.Mentioned:
			title = fmt.Sprintf("%s mentioned you on %s", e.Author, e.IssueKey)
			body = e.Text
		case e.Kind == jira.ChangeAdded:
			title = fmt.Sprintf("New ticket: %s", e.IssueKey)
			body = e.Summary
		case e.Kind == jira.ChangeStatus:
			title = fmt.Sprintf("%s: %s → %s", e.IssueKey, e.From, e.To)
			body = e.Summary
		default:
			continue
		}
		ev := notificationEvent{
			ID:       fmt.Sprintf("%s:%s", it.src.ID, e.ID),
			Title:    title,
			Subtitle: it.src.Name,
			Body:     body,
			SourceID: it.src.ID,
			Key:      e.IssueKey,
			URL:      e.URL(),
		}
		a.notifTargets[ev.ID] = ev
		a.onNotify(ev)
		sent++
	}
}

// handleNotificationClick opens the ticket referenced by a clicked notification.
func (a *App) handleNotificationClick(id string) {
	ev, ok := a.notifTargets[id]
	if !ok {
		a.onShowMain()
		return
	}
	it := a.itemByIDPeek(ev.SourceID)
	a.onShowMain()
	if it != nil {
		a.openTicketURL(it, source.Ticket{
			SourceID:    it.src.ID,
			SourceName:  it.src.Name,
			SourceColor: it.src.EffectiveColor(),
			Key:         ev.Key,
			Title:       ev.Body,
			URL:         ev.URL,
		}, ev.URL)
	}
}

// refreshStatus polls Atlassian's public Statuspage endpoints in the background.
func (a *App) refreshStatus() {
	if a.statusClient == nil || a.statusBusy.Peek() {
		return
	}
	a.statusBusy.Set(true)
	client := a.statusClient
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		rep, _ := client.FetchReport(ctx)
		a.post(func() {
			a.statusBusy.Set(false)
			a.statusReport.Set(rep)
		})
	}()
}

// pageLoaded runs when a source's web view finishes loading a page.
func (a *App) pageLoaded(it *item) {
	if it.src.Access != source.AccessSession {
		return
	}
	if it.onSource == nil || !it.onSource() {
		return
	}
	if it.needLogin.Peek() || !it.loaded {
		a.refresh(it)
	}
}

// signIn shows the source's start page in the embedded browser pane.
func (a *App) signIn(it *item) {
	if it == nil {
		return
	}
	if it.web == nil {
		if err := a.ensureWeb(it); err != nil {
			a.notice.Set("Could not open browser: " + err.Error())
			return
		}
	}
	a.activeTicketSource.Set(it.src.ID)
	a.activeTicket.Set(source.Ticket{
		SourceID:    it.src.ID,
		SourceName:  it.src.Name,
		SourceColor: it.src.EffectiveColor(),
		Title:       "Sign in to " + it.src.Name,
		URL:         it.src.BaseURL,
	})
	a.activeTicketURL.Set(it.src.BaseURL)
	a.mode.Set(modeTicket)
	if it.web != nil {
		_ = it.web.LoadURL(it.src.BaseURL)
	}
}

// openTicket opens a ticket in its source's embedded web view.
func (a *App) openTicket(it *item, t source.Ticket) {
	if it == nil {
		it = a.itemByIDPeek(t.SourceID)
	}
	if it == nil || t.URL == "" {
		return
	}
	a.openTicketURL(it, t, t.URL)
}

func (a *App) openTicketURL(it *item, t source.Ticket, targetURL string) {
	if targetURL == "" {
		return
	}
	if t.Key != "" {
		a.recentlyOpened[t.Key] = a.now()
	}
	if it.web == nil {
		if err := a.ensureWeb(it); err != nil {
			// Fallback to external browser when no embedded web view exists.
			a.openExternal(targetURL)
			return
		}
	}
	a.activeTicket.Set(t)
	a.activeTicketSource.Set(it.src.ID)
	a.activeTicketURL.Set(targetURL)
	a.mode.Set(modeTicket)
	if it.web != nil {
		_ = it.web.LoadURL(targetURL)
	}
}

// openChangeEntry opens the ticket (and focused comment) for a changelog entry.
func (a *App) openChangeEntry(e jira.ChangeEntry) {
	it := a.itemByIDPeek(e.SourceID)
	u := e.URL()
	if it == nil || u == "" {
		if u != "" {
			a.openExternal(u)
		}
		return
	}
	a.openTicketURL(it, source.Ticket{
		SourceID:    it.src.ID,
		SourceName:  it.src.Name,
		SourceColor: it.src.EffectiveColor(),
		Key:         e.IssueKey,
		Title:       e.Summary,
		URL:         u,
	}, u)
}

// showTicketChanges jumps to the Changes tab filtered to a single ticket key.
func (a *App) showTicketChanges(key string) {
	a.changesTicketFilter.Set(key)
	a.mode.Set(modeChanges)
	a.markVisibleChangesRead()
}

func (a *App) markVisibleChangesRead() {
	now := a.now()
	if sel := a.selected.Peek(); sel != "" && sel != selectedAll {
		a.changelog.MarkRead(now, sel)
	} else {
		a.changelog.MarkRead(now)
	}
	a.changesRev.Set(a.changelog.Version())
	a.saveChangelog()
	a.onTraysChanged()
}

// copyTicketKey copies the ticket key and displays a brief notice.
func (a *App) copyTicketKey(t source.Ticket) {
	if t.Key == "" {
		return
	}
	a.copyText(t.Key)
	a.notice.Set("Copied key: " + t.Key)
}

// copyTicketLink copies the ticket URL and displays a brief notice.
func (a *App) copyTicketLink(t source.Ticket) {
	if t.URL == "" {
		return
	}
	a.copyText(t.URL)
	a.notice.Set("Copied link for " + t.Key)
}

// copyTicketBranch copies a generated Git branch name for the ticket.
func (a *App) copyTicketBranch(t source.Ticket) {
	branch := source.BranchName(a.settings.EffectiveBranchPrefix(), t.Key, t.Title)
	a.copyText(branch)
	a.notice.Set("Copied branch: " + branch)
}

// toggleSourceChip toggles a source in the All-Sources filter bar.
func (a *App) toggleSourceChip(id string) {
	cur := a.hiddenSources.Peek()
	next := make(map[string]bool, len(cur)+1)
	for k, v := range cur {
		next[k] = v
	}
	if next[id] {
		delete(next, id)
	} else {
		next[id] = true
	}
	a.hiddenSources.Set(next)
}

// visibleItems returns the sources included in the active selection & filter chips.
func (a *App) visibleItems() []*item {
	sel := a.selected.Get()
	items := a.items.Get()
	if sel != "" && sel != selectedAll {
		for _, it := range items {
			if it.src.ID == sel {
				return []*item{it}
			}
		}
		return nil
	}
	hidden := a.hiddenSources.Get()
	var out []*item
	for _, it := range items {
		if !hidden[it.src.ID] {
			out = append(out, it)
		}
	}
	return out
}

// filteredColumn returns tickets for col across visibleItems(), matching search
// and sorted by the selected sort mode.
func (a *App) filteredColumn(col source.Column) []source.Ticket {
	q := strings.ToLower(strings.TrimSpace(a.search.Get()))
	var out []source.Ticket
	for _, it := range a.visibleItems() {
		for _, t := range it.tickets.Get() {
			if t.Column != col {
				continue
			}
			if q != "" && !matchesQuery(t, q) {
				continue
			}
			out = append(out, t)
		}
	}
	source.SortTickets(out, sortLabelToMode(a.sortMode.Get()))
	return out
}

// flyoutTickets returns tickets for the menu-bar flyout (active/WIP first, then Open, then Done).
func (a *App) flyoutTickets() []source.Ticket {
	srcID := a.flyoutSource.Get()
	q := strings.ToLower(strings.TrimSpace(a.flyoutSearch.Get()))
	var out []source.Ticket
	for _, it := range a.items.Get() {
		if srcID != "" && srcID != selectedAll && it.src.ID != srcID {
			continue
		}
		for _, t := range it.tickets.Get() {
			if q != "" && !matchesQuery(t, q) {
				continue
			}
			out = append(out, t)
		}
	}
	source.SortTickets(out, source.SortStatus)
	return out
}

func matchesQuery(t source.Ticket, q string) bool {
	return strings.Contains(strings.ToLower(t.Key), q) ||
		strings.Contains(strings.ToLower(t.Title), q) ||
		strings.Contains(strings.ToLower(t.Status), q) ||
		strings.Contains(strings.ToLower(t.Type), q) ||
		strings.Contains(strings.ToLower(t.SourceName), q)
}

// visibleChanges returns changelog entries matching the current source, ticket filter, and hide-own flag.
func (a *App) visibleChanges() []jira.ChangeEntry {
	_ = a.changesRev.Get()
	var ids []string
	for _, it := range a.visibleItems() {
		ids = append(ids, it.src.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	entries := a.changelog.Entries(ids...)
	hideOwn := a.changesHideOwn.Get()
	keyFilter := strings.TrimSpace(a.changesTicketFilter.Get())
	if !hideOwn && keyFilter == "" {
		return entries
	}
	var out []jira.ChangeEntry
	for _, e := range entries {
		if hideOwn && e.Own {
			continue
		}
		if keyFilter != "" && !strings.EqualFold(e.IssueKey, keyFilter) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// unreadChanges returns the unread changelog count for a source (or all when id == "").
func (a *App) unreadChanges(id string) int {
	_ = a.changesRev.Get()
	if id == "" || id == selectedAll {
		return a.changelog.Unread()
	}
	return a.changelog.Unread(id)
}

// totalTicketCount returns the total loaded tickets across all sources.
func (a *App) totalTicketCount() int {
	n := 0
	for _, it := range a.items.Get() {
		n += len(it.tickets.Get())
	}
	return n
}

// refreshAll refreshes every source that is not currently waiting for a sign-in,
// plus Atlassian status if enabled.
func (a *App) refreshAll() {
	for _, it := range a.items.Peek() {
		if !it.needLogin.Peek() {
			a.refresh(it)
		}
	}
	if !a.settings.StatusCheckDisabled {
		a.refreshStatus()
	}
}
