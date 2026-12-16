// Package source holds what TicketCove knows about a ticket system and the
// tickets it reads from it, independent of how they are fetched or shown.
package source

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Kind is the ticket system behind a source.
type Kind string

const (
	KindJira       Kind = "jira"
	KindServiceNow Kind = "servicenow"
)

// Access is how a source's REST calls are authenticated.
type Access string

const (
	// AccessSession runs the calls inside a signed-in page of the source's
	// own web view, with that page's cookies.
	AccessSession Access = "session"
	// AccessToken sends a Jira API token (Cloud Basic Auth or Data Center PAT)
	// directly over HTTP from Go.
	AccessToken Access = "token"
)

// Ticket sort modes. Empty keeps the order returned by each source.
const (
	SortSource   = ""
	SortUpdated  = "updated"
	SortPriority = "priority"
	SortStatus   = "status"
)

// Default queries: the user's own tickets, open ones plus those finished
// during the last two weeks.
const (
	DefaultJQL          = "assignee = currentUser() AND (statusCategory != Done OR resolved >= -14d) ORDER BY updated DESC"
	DefaultEncodedQuery = "assigned_toDYNAMIC90d1921e5f510100a9ad2572f2b477fe^active=true^ORsys_updated_on>=javascript:gs.daysAgoStart(14)^ORDERBYDESCsys_updated_on"
	DefaultTable        = "task"
	DefaultBranchPrefix = "feature/"
	DefaultPollSeconds  = 300
)

// ColorPalette lists the default accent colors for sources.
var ColorPalette = []string{
	"#38bdf8", // sky
	"#a78bfa", // purple
	"#f59e0b", // amber
	"#10b981", // emerald
	"#f43f5e", // rose
	"#06b6d4", // cyan
}

// DefaultColor returns a palette color for the nth source.
func DefaultColor(index int) string {
	if index < 0 {
		index = 0
	}
	return ColorPalette[index%len(ColorPalette)]
}

var hexColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// NormalizeColor returns c if it is a valid #RRGGBB hex string, otherwise fallback.
func NormalizeColor(c, fallback string) string {
	c = strings.TrimSpace(c)
	if hexColorRe.MatchString(c) {
		return strings.ToLower(c)
	}
	return fallback
}

// Source is one configured ticket system with its filter and access settings.
type Source struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    Kind   `json:"kind"`
	Access  Access `json:"access"`
	BaseURL string `json:"base_url"`
	// Email is used together with APIToken for Jira Cloud Basic Auth.
	// Leave empty for Jira Data Center Personal Access Tokens (Bearer auth).
	Email    string `json:"email,omitempty"`
	APIToken string `json:"api_token,omitempty"`
	// Query is JQL for Jira and an encoded query for ServiceNow.
	Query string `json:"query"`
	// Table is the ServiceNow table to read (default "task").
	Table string `json:"table,omitempty"`
	// Color is the #RRGGBB accent color used for beacons, chips and tray icons.
	Color string `json:"color,omitempty"`
	// HideTray omits this source's dedicated icon from the menu bar.
	HideTray bool `json:"hide_tray,omitempty"`
	// ChangesDisabled turns off changelog/comment polling for this source.
	ChangesDisabled bool `json:"changes_disabled,omitempty"`
}

// Settings holds app-wide preferences saved alongside sources.
type Settings struct {
	PollIntervalSec       int    `json:"poll_interval_sec,omitempty"`
	BranchPrefix          string `json:"branch_prefix,omitempty"`
	SortMode              string `json:"sort_mode,omitempty"`
	StatusCheckDisabled   bool   `json:"status_check_disabled,omitempty"`
	GlobalHotKeyDisabled  bool   `json:"global_hotkey_disabled,omitempty"`
	NotificationsDisabled bool   `json:"notifications_disabled,omitempty"`
	ChangesHideOwn        bool   `json:"changes_hide_own,omitempty"`
	KeepJiraHeader        bool   `json:"keep_jira_header,omitempty"`
	LaunchAtLogin         bool   `json:"launch_at_login,omitempty"`
	ThemeMode             string `json:"theme_mode,omitempty"`
	ThemePreset           string `json:"theme_preset,omitempty"`
}

// EffectivePollInterval returns the polling interval, defaulting to 5 minutes.
func (s Settings) EffectivePollInterval() time.Duration {
	if s.PollIntervalSec < 30 {
		return DefaultPollSeconds * time.Second
	}
	return time.Duration(s.PollIntervalSec) * time.Second
}

// EffectiveBranchPrefix returns the Git branch prefix, defaulting to "feature/".
func (s Settings) EffectiveBranchPrefix() string {
	if p := strings.TrimSpace(s.BranchPrefix); p != "" {
		return p
	}
	return DefaultBranchPrefix
}

// SessionName is the name of the persistent web session that keeps this
// source's cookies apart from every other source's.
func (s Source) SessionName() string { return "ticketcove-" + s.ID }

// EffectiveQuery is the source's query, or the default of its kind.
func (s Source) EffectiveQuery() string {
	if q := strings.TrimSpace(s.Query); q != "" {
		return q
	}
	if s.Kind == KindServiceNow {
		return DefaultEncodedQuery
	}
	return DefaultJQL
}

// EffectiveTable is the ServiceNow table, or the default.
func (s Source) EffectiveTable() string {
	if t := strings.TrimSpace(s.Table); t != "" {
		return t
	}
	return DefaultTable
}

// EffectiveColor returns the source's normalized accent color.
func (s Source) EffectiveColor() string {
	return NormalizeColor(s.Color, ColorPalette[0])
}

// MaskedToken returns a shoulder-surfing-safe form of an API token.
func MaskedToken(tok string) string {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return ""
	}
	if len(tok) <= 6 {
		return strings.Repeat("•", len(tok))
	}
	return tok[:3] + "••••••" + tok[len(tok)-3:]
}

// NewID returns a random source ID.
func NewID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// NormalizeBaseURL turns what a user typed into scheme://host[:port], adding
// https and dropping any path. Plain http is accepted for localhost only.
func NormalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("base URL is empty")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", errors.New("base URL is not a valid address")
	}
	host := u.Hostname()
	local := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return "", errors.New("base URL must use https")
	}
	return u.Scheme + "://" + u.Host, nil
}

// Validate checks a source before it is saved and returns it normalized.
func (s Source) Validate() (Source, error) {
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" {
		return s, errors.New("name is empty")
	}
	if s.Kind != KindJira && s.Kind != KindServiceNow {
		return s, errors.New("unknown kind")
	}
	if s.Access == "" {
		s.Access = AccessSession
	}
	switch s.Access {
	case AccessSession:
		// Always valid.
	case AccessToken:
		if s.Kind != KindJira {
			return s, errors.New("API token access is only available for Jira")
		}
		s.Email = strings.TrimSpace(s.Email)
		s.APIToken = strings.TrimSpace(s.APIToken)
		if s.APIToken == "" {
			return s, errors.New("API token is empty")
		}
	default:
		return s, errors.New("unknown access mode")
	}
	base, err := NormalizeBaseURL(s.BaseURL)
	if err != nil {
		return s, err
	}
	s.BaseURL = base
	s.Query = strings.TrimSpace(s.Query)
	s.Table = strings.TrimSpace(s.Table)
	if s.Color != "" {
		s.Color = NormalizeColor(s.Color, ColorPalette[0])
	}
	return s, nil
}

// Column is where a ticket sits on the board.
type Column int

const (
	ColumnOpen Column = iota
	ColumnWIP
	ColumnDone
)

// Columns lists the board's columns in order.
var Columns = [...]Column{ColumnOpen, ColumnWIP, ColumnDone}

func (c Column) String() string {
	switch c {
	case ColumnWIP:
		return "WIP"
	case ColumnDone:
		return "Done"
	}
	return "Open"
}

// Ticket is one ticket of any source in the shape the board shows.
type Ticket struct {
	SourceID    string
	SourceName  string
	SourceColor string
	Key         string
	Title       string
	// Status is the source's own status name.
	Status string
	Column Column
	// Waiting marks a ticket that is on hold or pending.
	Waiting    bool
	Type       string
	Priority   string
	PriorityID string
	Updated    time.Time
	// URL opens the ticket in its own tool.
	URL string
}

// SortTickets orders tickets in place by mode. The sort is stable.
func SortTickets(tickets []Ticket, mode string) {
	switch mode {
	case SortUpdated:
		slices.SortStableFunc(tickets, func(a, b Ticket) int {
			return b.Updated.Compare(a.Updated)
		})
	case SortPriority:
		slices.SortStableFunc(tickets, func(a, b Ticket) int {
			return priorityRank(a.Priority, a.PriorityID) - priorityRank(b.Priority, b.PriorityID)
		})
	case SortStatus:
		slices.SortStableFunc(tickets, func(a, b Ticket) int {
			if d := columnRank(a.Column) - columnRank(b.Column); d != 0 {
				return d
			}
			return strings.Compare(strings.ToLower(a.Status), strings.ToLower(b.Status))
		})
	}
}

var priorityNames = map[string]int{
	"blocker": 0, "highest": 1, "critical": 2, "p1": 1, "1 - critical": 1,
	"high": 3, "p2": 3, "2 - high": 3, "major": 4,
	"medium": 5, "normal": 5, "moderate": 5, "p3": 5, "3 - moderate": 5,
	"low": 6, "p4": 6, "4 - low": 6, "minor": 7,
	"lowest": 8, "planning": 8, "5 - planning": 8, "trivial": 9,
}

func priorityRank(name, id string) int {
	if rank, ok := priorityNames[strings.ToLower(strings.TrimSpace(name))]; ok {
		return rank * 10
	}
	if n, err := strconv.Atoi(strings.TrimSpace(id)); err == nil {
		return n*20 + 5
	}
	return 1000
}

func columnRank(c Column) int {
	switch c {
	case ColumnWIP:
		return 0
	case ColumnOpen:
		return 1
	case ColumnDone:
		return 2
	}
	return 1
}

var nonBranchRe = regexp.MustCompile(`[^a-z0-9]+`)

// BranchName builds a Git branch name such as "feature/OPS-12-fix-login".
func BranchName(prefix, key, title string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		prefix = DefaultBranchPrefix
	}
	if !strings.HasSuffix(prefix, "/") && !strings.HasSuffix(prefix, "-") {
		prefix += "/"
	}
	key = strings.TrimSpace(key)
	slug := nonBranchRe.ReplaceAllString(strings.ToLower(title), "-")
	slug = strings.Trim(slug, "-")
	if len(slug) > 48 {
		slug = strings.TrimRight(slug[:48], "-")
	}
	if key == "" {
		return prefix + slug
	}
	if slug == "" {
		return prefix + key
	}
	return prefix + key + "-" + slug
}
