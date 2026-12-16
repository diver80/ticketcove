// Package jira reads tickets and changelogs from Jira Cloud and Data Center.
package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/diver80/ticketcove/internal/source"
	"github.com/diver80/ticketcove/internal/transport"
)

const (
	pageSize   = 100
	maxTickets = 500
	fields     = "summary,status,priority,issuetype,updated"
)

// baseHeader is sent with every call. X-Atlassian-Token keeps Jira's XSRF
// check from refusing calls that a cookie authenticates.
var baseHeader = map[string]string{
	"Accept":            "application/json",
	"X-Atlassian-Token": "no-check",
}

// HideHeaderJS hides Jira's global navigation chrome when viewing an issue
// inside TicketCove's embedded ticket pane. It only activates on issue routes
// so login / SSO screens are never affected.
const HideHeaderJS = `(function() {
  if (!/^\/(browse|jira\/[^/]+\/projects\/[^/]+\/boards\/[^/]+|issues)\//i.test(location.pathname)) return;
  if (document.getElementById('tc-hide-jira-header')) return;
  var css = 'header, #ak-jira-navigation, nav[aria-label="Global"], ' +
    '[data-testid="GlobalNavigation"], [data-test-id="global-pages.header"], ' +
    '[data-testid="navigation-apps-sidebar"], [data-testid="app-navigation"], ' +
    '[data-testid="NavigationHeader"] { display: none !important; } ' +
    'body, #ak-main-content, #jira-frontend, #content { margin-top: 0 !important; padding-top: 0 !important; }';
  var style = document.createElement('style');
  style.id = 'tc-hide-jira-header';
  style.appendChild(document.createTextNode(css));
  (document.head || document.documentElement).appendChild(style);
})();`

// UserIdentity identifies the signed-in Jira user: AccountID on Cloud,
// Name/Key on Data Center.
type UserIdentity struct {
	AccountID   string `json:"accountId"`
	Name        string `json:"name"`
	Key         string `json:"key"`
	DisplayName string `json:"displayName"`
}

func (me UserIdentity) Matches(other UserIdentity) bool {
	return (me.AccountID != "" && me.AccountID == other.AccountID) ||
		(me.Name != "" && me.Name == other.Name) ||
		(me.Key != "" && me.Key == other.Key)
}

func (me UserIdentity) Display() string {
	return firstNonEmpty(me.DisplayName, me.Name, me.AccountID)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func isMissingEndpoint(status int) bool {
	return status == http.StatusNotFound || status == http.StatusMethodNotAllowed || status == http.StatusGone
}

// Identity returns the signed-in Jira user's identity (Cloud v3 or DC v2).
func Identity(ctx context.Context, d transport.Doer) (UserIdentity, error) {
	var lastResp transport.Response
	for _, path := range []string{"/rest/api/3/myself", "/rest/api/2/myself"} {
		resp, err := d.Do(ctx, transport.Request{Method: http.MethodGet, Path: path, Header: baseHeader})
		if err != nil {
			return UserIdentity{}, err
		}
		if resp.Status == http.StatusOK {
			var me UserIdentity
			if err := json.Unmarshal(resp.Body, &me); err != nil {
				return UserIdentity{}, fmt.Errorf("jira: %w", err)
			}
			return me, nil
		}
		lastResp = resp
		if !isMissingEndpoint(resp.Status) {
			return UserIdentity{}, transport.NewStatusError(resp)
		}
	}
	return UserIdentity{}, transport.NewStatusError(lastResp)
}

// Whoami returns the display name of the signed-in user. Unlike a search,
// it fails with transport.ErrLoginRequired for an anonymous session.
func Whoami(ctx context.Context, d transport.Doer) (string, error) {
	me, err := Identity(ctx, d)
	if err != nil {
		return "", err
	}
	return me.Display(), nil
}

type searchPage struct {
	Issues []struct {
		Key    string `json:"key"`
		Fields struct {
			Summary string `json:"summary"`
			Updated string `json:"updated"`
			Status  struct {
				Name     string `json:"name"`
				Category struct {
					Key string `json:"key"`
				} `json:"statusCategory"`
			} `json:"status"`
			Priority *struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"priority"`
			Type *struct {
				Name string `json:"name"`
			} `json:"issuetype"`
		} `json:"fields"`
	} `json:"issues"`
	// Cloud (/search/jql) pages by token, Data Center by offset.
	NextPageToken string `json:"nextPageToken"`
	Total         int    `json:"total"`
}

// Search returns the tickets of the source's JQL filter.
func Search(ctx context.Context, d transport.Doer, src source.Source) ([]source.Ticket, error) {
	jql := src.EffectiveQuery()
	var tickets []source.Ticket
	token, legacy := "", false
	for len(tickets) < maxTickets {
		q := url.Values{"jql": {jql}, "fields": {fields}, "maxResults": {strconv.Itoa(pageSize)}}
		path := "/rest/api/3/search/jql"
		if legacy {
			path = "/rest/api/2/search"
			q.Set("startAt", strconv.Itoa(len(tickets)))
		} else if token != "" {
			q.Set("nextPageToken", token)
		}
		resp, err := d.Do(ctx, transport.Request{Method: http.MethodGet, Path: path + "?" + q.Encode(), Header: baseHeader})
		if err != nil {
			return nil, err
		}
		// Data Center has no /search/jql: fall back once to the classic search.
		if !legacy && len(tickets) == 0 && isMissingEndpoint(resp.Status) {
			legacy = true
			continue
		}
		if resp.Status != http.StatusOK {
			return nil, transport.NewStatusError(resp)
		}
		var page searchPage
		if err := json.Unmarshal(resp.Body, &page); err != nil {
			return nil, fmt.Errorf("jira: %w", err)
		}
		for _, iss := range page.Issues {
			t := source.Ticket{
				SourceID:    src.ID,
				SourceName:  src.Name,
				SourceColor: src.EffectiveColor(),
				Key:         iss.Key,
				Title:       iss.Fields.Summary,
				Status:      iss.Fields.Status.Name,
				Column:      columnOf(iss.Fields.Status.Category.Key),
				Updated:     parseTime(iss.Fields.Updated),
				URL:         src.BaseURL + "/browse/" + url.PathEscape(iss.Key),
			}
			if iss.Fields.Priority != nil {
				t.Priority = iss.Fields.Priority.Name
				t.PriorityID = iss.Fields.Priority.ID
			}
			if iss.Fields.Type != nil {
				t.Type = iss.Fields.Type.Name
			}
			tickets = append(tickets, t)
		}
		token = page.NextPageToken
		done := len(page.Issues) == 0 || (legacy && len(tickets) >= page.Total) || (!legacy && token == "")
		if done {
			break
		}
	}
	return tickets, nil
}

// columnOf maps Jira's status category, which is the same three values in
// every workflow, to a board column.
func columnOf(categoryKey string) source.Column {
	switch strings.ToLower(categoryKey) {
	case "indeterminate":
		return source.ColumnWIP
	case "done":
		return source.ColumnDone
	}
	return source.ColumnOpen
}

func parseTime(v string) time.Time {
	for _, layout := range []string{"2006-01-02T15:04:05.000-0700", "2006-01-02T15:04:05.000Z0700", time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, v); err == nil {
			return t
		}
	}
	return time.Time{}
}
