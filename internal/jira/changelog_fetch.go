package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/diver80/ticketcove/internal/source"
	"github.com/diver80/ticketcove/internal/transport"
)

const (
	changeBackfill    = 7 * 24 * time.Hour
	changeOverlap     = 2 * time.Minute
	maxDeltaIssues    = 200
	maxCommentFetches = 20
	commentWorkers    = 4
	commentPageSize   = 50
)

// SourceChanges is the outcome of one changes check for one Jira source.
type SourceChanges struct {
	Entries   []ChangeEntry
	Watermark time.Time
	Backfill  bool
	Complete  bool
}

type deltaIssue struct {
	Key       string
	Summary   string
	Updated   time.Time
	History   []changelogHistory
	Truncated bool
}

// FetchChanges reads Jira changelog entries and comments for tickets in src's
// filter that changed since `since`. It works with any transport.Doer (API token
// or browser session).
func FetchChanges(ctx context.Context, d transport.Doer, src source.Source, me UserIdentity, since, now time.Time) (SourceChanges, error) {
	out := SourceChanges{Watermark: now}
	if since.IsZero() {
		out.Backfill = true
	}
	if now.Sub(since) > changeBackfill {
		since = now.Add(-changeBackfill)
	}
	from := since.Add(-changeOverlap)

	if me.AccountID == "" && me.Name == "" && me.Key == "" {
		var err error
		if me, err = Identity(ctx, d); err != nil {
			return out, err
		}
	}

	issues, err := searchDelta(ctx, d, deltaJQL(src.EffectiveQuery(), now.Sub(from)))
	if err != nil {
		return out, err
	}
	slices.SortStableFunc(issues, func(a, b deltaIssue) int { return a.Updated.Compare(b.Updated) })

	todo := issues
	if len(todo) > maxCommentFetches {
		todo = issues[:maxCommentFetches]
		out.Watermark = resumeAt(out.Watermark, since, issues[maxCommentFetches])
	}
	for _, iss := range issues[len(todo):] {
		if !iss.Truncated {
			out.Entries = append(out.Entries, historyChanges(iss, src, me, from)...)
		}
	}

	comments := make([][]ChangeEntry, len(todo))
	errs := make([]error, len(todo))
	sem := make(chan struct{}, commentWorkers)
	var wg sync.WaitGroup
	for i, iss := range todo {
		wg.Add(1)
		go func(i int, iss deltaIssue) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if iss.Truncated {
				if iss.History, errs[i] = fetchLatestHistories(ctx, d, iss.Key); errs[i] != nil {
					return
				}
			}
			base := ChangeEntry{SourceID: src.ID, BaseURL: src.BaseURL, IssueKey: iss.Key, Summary: iss.Summary}
			comments[i], errs[i] = fetchCommentEntries(ctx, d, base, me, from)
			comments[i] = append(historyChanges(iss, src, me, from), comments[i]...)
		}(i, iss)
	}
	wg.Wait()

	for i := range todo {
		if errs[i] != nil {
			out.Watermark = resumeAt(out.Watermark, since, todo[i])
			log.Printf("ticketcove: %s: comments of %s: %v", src.Name, todo[i].Key, errs[i])
			continue
		}
		out.Entries = append(out.Entries, comments[i]...)
	}
	out.Complete = out.Watermark.Equal(now)
	return out, nil
}

func historyChanges(iss deltaIssue, src source.Source, me UserIdentity, from time.Time) []ChangeEntry {
	base := ChangeEntry{SourceID: src.ID, BaseURL: src.BaseURL, IssueKey: iss.Key, Summary: iss.Summary}
	var out []ChangeEntry
	for _, h := range iss.History {
		if parseTime(h.Created).After(from) {
			out = append(out, historyEntries(h, base, me)...)
		}
	}
	return out
}

func resumeAt(watermark, since time.Time, iss deltaIssue) time.Time {
	w := iss.Updated.Add(-time.Second)
	if w.After(since) && w.Before(watermark) {
		return w
	}
	return watermark
}

func doFirstAvailable(ctx context.Context, d transport.Doer, method string, paths []string, body string) (transport.Response, string, error) {
	headers := map[string]string{
		"Accept":            "application/json",
		"X-Atlassian-Token": "no-check",
	}
	if body != "" {
		headers["Content-Type"] = "application/json"
	}
	var last transport.Response
	var used string
	for _, p := range paths {
		used = p
		resp, err := d.Do(ctx, transport.Request{Method: method, Path: p, Header: headers, Body: body})
		if err != nil {
			return transport.Response{}, p, err
		}
		last = resp
		if !isMissingEndpoint(resp.Status) {
			return resp, p, nil
		}
	}
	return last, used, nil
}

func fetchLatestHistories(ctx context.Context, d transport.Doer, key string) ([]changelogHistory, error) {
	k := url.PathEscape(key)
	cloudPath := fmt.Sprintf("/rest/api/3/issue/%s/changelog", k)
	resp, _, err := doFirstAvailable(ctx, d, http.MethodGet, []string{cloudPath + "?maxResults=1"}, "")
	if err != nil {
		return nil, err
	}
	if resp.Status == http.StatusOK {
		var page struct {
			Total  int                `json:"total"`
			Values []changelogHistory `json:"values"`
		}
		if err := json.Unmarshal(resp.Body, &page); err != nil {
			return nil, err
		}
		start := max(0, page.Total-pageSize)
		resp, _, err = doFirstAvailable(ctx, d, http.MethodGet, []string{fmt.Sprintf("%s?startAt=%d&maxResults=%d", cloudPath, start, pageSize)}, "")
		if err != nil {
			return nil, err
		}
		if resp.Status != http.StatusOK {
			return nil, transport.NewStatusError(resp)
		}
		page.Values = nil
		err = json.Unmarshal(resp.Body, &page)
		return page.Values, err
	}
	if !isMissingEndpoint(resp.Status) {
		return nil, transport.NewStatusError(resp)
	}

	dcPath := fmt.Sprintf("/rest/api/2/issue/%s?fields=updated&expand=changelog", k)
	resp, _, err = doFirstAvailable(ctx, d, http.MethodGet, []string{dcPath}, "")
	if err != nil {
		return nil, err
	}
	if resp.Status != http.StatusOK {
		return nil, transport.NewStatusError(resp)
	}
	var issue struct {
		Changelog struct {
			Histories []changelogHistory `json:"histories"`
		} `json:"changelog"`
	}
	err = json.Unmarshal(resp.Body, &issue)
	return issue.Changelog.Histories, err
}

func searchDelta(ctx context.Context, d transport.Doer, jql string) ([]deltaIssue, error) {
	var issues []deltaIssue
	paths := []string{"/rest/api/3/search/jql", "/rest/api/2/search"}
	var nextToken string
	startAt := 0

	for {
		var resp transport.Response
		var used string
		var err error
		for _, ep := range paths {
			req := map[string]any{"jql": jql, "maxResults": pageSize, "fields": []string{"summary", "updated"}}
			if strings.HasSuffix(ep, "/search/jql") {
				req["expand"] = "changelog"
				if nextToken != "" {
					req["nextPageToken"] = nextToken
				}
			} else {
				req["expand"] = []string{"changelog"}
				req["startAt"] = startAt
			}
			payload, mErr := json.Marshal(req)
			if mErr != nil {
				return nil, mErr
			}
			resp, used, err = doFirstAvailable(ctx, d, http.MethodPost, []string{ep}, string(payload))
			if err != nil {
				return nil, err
			}
			if !isMissingEndpoint(resp.Status) {
				break
			}
		}
		if resp.Status != http.StatusOK {
			return nil, transport.NewStatusError(resp)
		}
		paths = []string{used}

		var page struct {
			NextPageToken string `json:"nextPageToken"`
			IsLast        bool   `json:"isLast"`
			StartAt       int    `json:"startAt"`
			Total         int    `json:"total"`
			Issues        []struct {
				Key    string `json:"key"`
				Fields struct {
					Summary string `json:"summary"`
					Updated string `json:"updated"`
				} `json:"fields"`
				Changelog struct {
					StartAt   int                `json:"startAt"`
					Total     int                `json:"total"`
					Histories []changelogHistory `json:"histories"`
				} `json:"changelog"`
			} `json:"issues"`
		}
		if err := json.Unmarshal(resp.Body, &page); err != nil {
			return nil, fmt.Errorf("jira changelog: %w", err)
		}
		for _, raw := range page.Issues {
			issues = append(issues, deltaIssue{
				Key:       raw.Key,
				Summary:   raw.Fields.Summary,
				Updated:   parseTime(raw.Fields.Updated),
				History:   raw.Changelog.Histories,
				Truncated: raw.Changelog.Total > len(raw.Changelog.Histories),
			})
		}
		switch {
		case len(issues) >= maxDeltaIssues:
			return issues[:maxDeltaIssues], nil
		case len(page.Issues) == 0:
			return issues, nil
		case strings.HasSuffix(used, "/search/jql"):
			if page.IsLast || page.NextPageToken == "" {
				return issues, nil
			}
			nextToken = page.NextPageToken
		default:
			startAt = page.StartAt + len(page.Issues)
			if startAt >= page.Total {
				return issues, nil
			}
		}
	}
}

type commentPage struct {
	StartAt  int           `json:"startAt"`
	Total    int           `json:"total"`
	Comments []jiraComment `json:"comments"`
}

func fetchCommentEntries(ctx context.Context, d transport.Doer, base ChangeEntry, me UserIdentity, since time.Time) ([]ChangeEntry, error) {
	page, endpoint, err := fetchCommentPage(ctx, d, base.IssueKey, nil, 0)
	if err != nil {
		return nil, err
	}
	if n := len(page.Comments); n > 1 && page.Total > page.StartAt+n &&
		parseTime(page.Comments[0].Created).Before(parseTime(page.Comments[n-1].Created)) {
		page, _, err = fetchCommentPage(ctx, d, base.IssueKey, []string{endpoint}, max(0, page.Total-commentPageSize))
		if err != nil {
			return nil, err
		}
	}
	var out []ChangeEntry
	for _, cm := range page.Comments {
		if e, ok := commentEntry(cm, base, me, since); ok {
			out = append(out, e)
		}
	}
	return out, nil
}

func fetchCommentPage(ctx context.Context, d transport.Doer, key string, endpoints []string, startAt int) (commentPage, string, error) {
	if endpoints == nil {
		k := url.PathEscape(key)
		endpoints = []string{
			fmt.Sprintf("/rest/api/3/issue/%s/comment", k),
			fmt.Sprintf("/rest/api/2/issue/%s/comment", k),
		}
	}
	query := fmt.Sprintf("?orderBy=-created&maxResults=%d&startAt=%d", commentPageSize, startAt)
	withQuery := make([]string, len(endpoints))
	for i, ep := range endpoints {
		withQuery[i] = ep + query
	}
	resp, used, err := doFirstAvailable(ctx, d, http.MethodGet, withQuery, "")
	used = strings.TrimSuffix(used, query)
	if err != nil {
		return commentPage{}, used, err
	}
	if resp.Status != http.StatusOK {
		return commentPage{}, used, transport.NewStatusError(resp)
	}
	var page commentPage
	err = json.Unmarshal(resp.Body, &page)
	return page, used, err
}
