package jira

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/diver80/ticketcove/internal/source"
)

// ChangeKind classifies one changelog entry.
type ChangeKind string

const (
	ChangeStatus        ChangeKind = "status"         // workflow status changed
	ChangeField         ChangeKind = "field"          // any other field changed
	ChangeComment       ChangeKind = "comment"        // comment added
	ChangeCommentEdited ChangeKind = "comment_edited" // existing comment edited
	ChangeAdded         ChangeKind = "added"          // ticket entered the source's filter
	ChangeRemoved       ChangeKind = "removed"        // ticket left the source's filter
)

// ChangeEntry is one line of the per-source changelog.
type ChangeEntry struct {
	ID        string     `json:"id"` // unique within the source; used to drop duplicates
	SourceID  string     `json:"source_id"`
	BaseURL   string     `json:"base_url,omitempty"`
	IssueKey  string     `json:"issue_key"`
	Summary   string     `json:"summary,omitempty"`
	Kind      ChangeKind `json:"kind"`
	Field     string     `json:"field,omitempty"`
	From      string     `json:"from,omitempty"`
	To        string     `json:"to,omitempty"`
	Text      string     `json:"text,omitempty"` // comment excerpt
	CommentID string     `json:"comment_id,omitempty"`
	Author    string     `json:"author,omitempty"`
	Own       bool       `json:"own,omitempty"`       // made by the signed-in user
	Mentioned bool       `json:"mentioned,omitempty"` // comment mentions the signed-in user
	At        time.Time  `json:"at"`                  // when it happened in Jira
	Arrived   time.Time  `json:"arrived"`             // when TicketCove recorded it; drives unread marks
}

// URL links to the ticket, scrolled to the comment for comment entries.
func (e ChangeEntry) URL() string {
	if e.BaseURL == "" || e.IssueKey == "" {
		return ""
	}
	u := fmt.Sprintf("%s/browse/%s", strings.TrimRight(e.BaseURL, "/"), e.IssueKey)
	if e.CommentID != "" {
		u += "?focusedCommentId=" + e.CommentID
	}
	return u
}

// SummaryLine formats a concise one-line description of the change.
func (e ChangeEntry) SummaryLine() string {
	switch e.Kind {
	case ChangeStatus:
		if e.From != "" && e.To != "" {
			return fmt.Sprintf("Status: %s → %s", e.From, e.To)
		}
		return "Status → " + e.To
	case ChangeComment:
		if e.Mentioned {
			return "Mentioned you in a comment"
		}
		return "Commented"
	case ChangeCommentEdited:
		return "Edited comment"
	case ChangeAdded:
		return "Entered filter"
	case ChangeRemoved:
		return "Left filter"
	default:
		if e.From != "" && e.To != "" {
			return fmt.Sprintf("%s: %s → %s", e.Field, e.From, e.To)
		}
		if e.To != "" {
			return fmt.Sprintf("%s → %s", e.Field, e.To)
		}
		if e.Field != "" {
			return e.Field + " updated"
		}
		return "Updated"
	}
}

// DiffTickets builds filter-membership entries (added/removed) between two
// snapshots of a source's tickets.
func DiffTickets(prev, next []source.Ticket, src source.Source, now time.Time) []ChangeEntry {
	prevMap := make(map[string]source.Ticket, len(prev))
	for _, t := range prev {
		prevMap[t.Key] = t
	}
	nextMap := make(map[string]source.Ticket, len(next))
	for _, t := range next {
		nextMap[t.Key] = t
	}
	var out []ChangeEntry
	for _, t := range next {
		if _, existed := prevMap[t.Key]; !existed {
			out = append(out, ChangeEntry{
				ID:       fmt.Sprintf("add:%s:%d", t.Key, now.Unix()),
				SourceID: src.ID,
				BaseURL:  src.BaseURL,
				IssueKey: t.Key,
				Summary:  t.Title,
				Kind:     ChangeAdded,
				To:       t.Status,
				At:       now,
			})
		}
	}
	for _, t := range prev {
		if _, still := nextMap[t.Key]; !still {
			out = append(out, ChangeEntry{
				ID:       fmt.Sprintf("rem:%s:%d", t.Key, now.Unix()),
				SourceID: src.ID,
				BaseURL:  src.BaseURL,
				IssueKey: t.Key,
				Summary:  t.Title,
				Kind:     ChangeRemoved,
				From:     t.Status,
				At:       now,
			})
		}
	}
	return out
}

const (
	maxCommentExcerpt = 280
	maxFieldValue     = 80
)

var skippedChangelogFields = map[string]bool{
	"rank": true, "timeestimate": true, "timeoriginalestimate": true, "timespent": true,
	"worklogid": true, "worklog id": true, "comment": true,
}

var longTextFields = map[string]bool{"description": true, "environment": true}

type changelogHistory struct {
	ID      string       `json:"id"`
	Author  UserIdentity `json:"author"`
	Created string       `json:"created"`
	Items   []struct {
		Field      string `json:"field"`
		FromString string `json:"fromString"`
		ToString   string `json:"toString"`
	} `json:"items"`
}

func historyEntries(h changelogHistory, base ChangeEntry, me UserIdentity) []ChangeEntry {
	var out []ChangeEntry
	at := parseTime(h.Created)
	for i, item := range h.Items {
		field := strings.TrimSpace(item.Field)
		lower := strings.ToLower(field)
		if field == "" || skippedChangelogFields[lower] {
			continue
		}
		e := base
		e.ID = fmt.Sprintf("h:%s:%d", h.ID, i)
		e.Kind = ChangeField
		e.Field = field
		e.From = strings.TrimSpace(item.FromString)
		e.To = strings.TrimSpace(item.ToString)
		e.Author = h.Author.Display()
		e.Own = me.Matches(h.Author)
		e.At = at
		switch {
		case lower == "status":
			e.Kind = ChangeStatus
			e.Field = "Status"
		case longTextFields[lower] || len(e.From) > maxFieldValue || len(e.To) > maxFieldValue:
			e.From, e.To = "", ""
		}
		out = append(out, e)
	}
	return out
}

type jiraComment struct {
	ID      string          `json:"id"`
	Author  UserIdentity    `json:"author"`
	Body    json.RawMessage `json:"body"`
	Created string          `json:"created"`
	Updated string          `json:"updated"`
}

const commentEditGrace = time.Minute

func commentEntry(c jiraComment, base ChangeEntry, me UserIdentity, since time.Time) (ChangeEntry, bool) {
	created := parseTime(c.Created)
	updated := parseTime(c.Updated)
	e := base
	e.CommentID = c.ID
	e.Author = c.Author.Display()
	e.Own = me.Matches(c.Author)
	text, mentions := commentText(c.Body)
	e.Text = excerpt(text, maxCommentExcerpt)
	for _, m := range mentions {
		if me.Matches(m) {
			e.Mentioned = true
		}
	}
	switch {
	case created.After(since):
		e.ID = "c:" + c.ID
		e.Kind = ChangeComment
		e.At = created
	case updated.After(since) && updated.Sub(created) > commentEditGrace:
		e.ID = fmt.Sprintf("c:%s:%d", c.ID, updated.Unix())
		e.Kind = ChangeCommentEdited
		e.At = updated
	default:
		return ChangeEntry{}, false
	}
	return e, true
}

func commentText(body json.RawMessage) (string, []UserIdentity) {
	var wiki string
	if json.Unmarshal(body, &wiki) == nil {
		return wikiToText(wiki)
	}
	var doc adfNode
	if json.Unmarshal(body, &doc) != nil {
		return "", nil
	}
	var b strings.Builder
	var mentions []UserIdentity
	doc.walk(&b, &mentions)
	return collapseSpace(b.String()), mentions
}

type adfNode struct {
	Type    string    `json:"type"`
	Text    string    `json:"text"`
	Content []adfNode `json:"content"`
	Attrs   struct {
		ID   string `json:"id"`
		Text string `json:"text"`
		URL  string `json:"url"`
	} `json:"attrs"`
}

func (n adfNode) walk(b *strings.Builder, mentions *[]UserIdentity) {
	switch n.Type {
	case "text":
		b.WriteString(n.Text)
	case "mention":
		name := n.Attrs.Text
		if name != "" && !strings.HasPrefix(name, "@") {
			name = "@" + name
		}
		b.WriteString(name)
		*mentions = append(*mentions, UserIdentity{AccountID: n.Attrs.ID})
	case "emoji":
		b.WriteString(n.Attrs.Text)
	case "inlineCard", "blockCard":
		b.WriteString(n.Attrs.URL)
	case "hardBreak":
		b.WriteByte(' ')
	case "mediaSingle", "mediaGroup":
		b.WriteString("[attachment]")
	}
	for _, c := range n.Content {
		c.walk(b, mentions)
	}
	switch n.Type {
	case "paragraph", "heading", "listItem", "codeBlock", "blockquote", "tableCell", "tableHeader", "panel":
		b.WriteByte(' ')
	}
}

var (
	wikiMention = regexp.MustCompile(`\[~(accountid:)?([^\]]+)\]`)
	wikiLink    = regexp.MustCompile(`\[([^|\]]+)\|[^\]]+\]`)
	wikiImage   = regexp.MustCompile(`![^!\s]+!`)
	wikiMacro   = regexp.MustCompile(`\{[a-zA-Z]+(:[^}]*)?\}`)
	wikiBold    = regexp.MustCompile(`\*([^*\n]+)\*`)
	wikiItalic  = regexp.MustCompile(`(^|[^\w])_([^_\n]+)_([^\w]|$)`)
	wikiHeading = regexp.MustCompile(`(?m)^h[1-6]\.\s*`)
)

func wikiToText(s string) (string, []UserIdentity) {
	var mentions []UserIdentity
	s = wikiMention.ReplaceAllStringFunc(s, func(m string) string {
		parts := wikiMention.FindStringSubmatch(m)
		if parts[1] != "" {
			mentions = append(mentions, UserIdentity{AccountID: parts[2]})
			return "@user"
		}
		mentions = append(mentions, UserIdentity{Name: parts[2], Key: parts[2]})
		return "@" + parts[2]
	})
	s = wikiLink.ReplaceAllString(s, "$1")
	s = wikiImage.ReplaceAllString(s, "[image]")
	s = wikiMacro.ReplaceAllString(s, " ")
	s = wikiHeading.ReplaceAllString(s, "")
	s = wikiBold.ReplaceAllString(s, "$1")
	s = wikiItalic.ReplaceAllString(s, "$1$2$3")
	return collapseSpace(s), mentions
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func excerpt(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndexByte(cut, ' '); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:") + "…"
}

var orderByKeyword = regexp.MustCompile(`(?i)^order\s+by\b`)

func stripOrderBy(jql string) string {
	var quote rune
	escaped := false
	for i, r := range jql {
		switch {
		case escaped:
			escaped = false
		case r == '\\':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case (r == 'o' || r == 'O') && (i == 0 || !isJQLWordRune(jql[i-1])) && orderByKeyword.MatchString(jql[i:]):
			return strings.TrimSpace(jql[:i])
		}
	}
	return strings.TrimSpace(jql)
}

func isJQLWordRune(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func deltaJQL(jql string, window time.Duration) string {
	minutes := int(window/time.Minute) + 1
	cond := fmt.Sprintf(`updated >= "-%dm"`, minutes)
	filter := stripOrderBy(jql)
	if filter == "" {
		return cond + " ORDER BY updated ASC"
	}
	return fmt.Sprintf("(%s) AND %s ORDER BY updated ASC", filter, cond)
}
