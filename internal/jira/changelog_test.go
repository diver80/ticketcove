package jira

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/diver80/ticketcove/internal/source"
	"github.com/diver80/ticketcove/internal/transport"
)

type funcDoer struct {
	fn func(req transport.Request) (transport.Response, error)
}

func (f funcDoer) Do(_ context.Context, req transport.Request) (transport.Response, error) {
	return f.fn(req)
}

func TestFetchChangesAndMentions(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	since := now.Add(-15 * time.Minute)
	src := source.Source{ID: "s1", Name: "Cloud", Kind: source.KindJira, BaseURL: "https://a.atlassian.net"}
	me := UserIdentity{AccountID: "acc-me", DisplayName: "Me"}

	doer := funcDoer{fn: func(req transport.Request) (transport.Response, error) {
		switch {
		case req.Method == http.MethodPost && req.Path == "/rest/api/3/search/jql":
			return transport.Response{Status: 200, Body: []byte(`{
				"isLast": true,
				"issues": [{
					"key": "OPS-10",
					"fields": {"summary": "Deploy proxy", "updated": "2026-12-16T09:55:00.000+0000"},
					"changelog": {
						"total": 1,
						"histories": [{
							"id": "h1",
							"author": {"accountId": "acc-bob", "displayName": "Bob"},
							"created": "2026-12-16T09:50:00.000+0000",
							"items": [
								{"field": "status", "fromString": "To Do", "toString": "In Progress"},
								{"field": "Rank", "fromString": "a", "toString": "b"}
							]
						}]
					}
				}]
			}`)}, nil
		case req.Method == http.MethodGet && strings.HasPrefix(req.Path, "/rest/api/3/issue/OPS-10/comment"):
			return transport.Response{Status: 200, Body: []byte(`{
				"startAt": 0, "total": 1,
				"comments": [{
					"id": "c99",
					"author": {"accountId": "acc-bob", "displayName": "Bob"},
					"created": "2026-12-16T09:54:00.000+0000",
					"updated": "2026-12-16T09:54:00.000+0000",
					"body": {
						"type": "doc",
						"content": [{"type": "paragraph", "content": [
							{"type": "mention", "attrs": {"id": "acc-me", "text": "@Me"}},
							{"type": "text", "text": " please check logs"}
						]}]
					}
				}]
			}`)}, nil
		default:
			return transport.Response{Status: 404}, nil
		}
	}}

	ch, err := FetchChanges(context.Background(), doer, src, me, since, now)
	if err != nil {
		t.Fatal(err)
	}
	if ch.Backfill || !ch.Complete || len(ch.Entries) != 2 {
		t.Fatalf("changes = %+v", ch)
	}

	var gotStatus, gotComment *ChangeEntry
	for i := range ch.Entries {
		switch ch.Entries[i].Kind {
		case ChangeStatus:
			gotStatus = &ch.Entries[i]
		case ChangeComment:
			gotComment = &ch.Entries[i]
		}
	}
	if gotStatus == nil || gotStatus.From != "To Do" || gotStatus.To != "In Progress" || gotStatus.Own {
		t.Errorf("status entry = %+v", gotStatus)
	}
	if gotComment == nil || !gotComment.Mentioned || !strings.Contains(gotComment.Text, "@Me please check logs") {
		t.Errorf("comment entry = %+v", gotComment)
	}
	if wantURL := "https://a.atlassian.net/browse/OPS-10?focusedCommentId=c99"; gotComment.URL() != wantURL {
		t.Errorf("comment url = %q, want %q", gotComment.URL(), wantURL)
	}

	// Verify ChangeLog store persistence, unread counting, and MarkRead.
	logPath := filepath.Join(t.TempDir(), "changelog.json")
	store := OpenChangeLog(logPath)
	added, history := store.Merge("s1", ch, now)
	if history || len(added) != 2 {
		t.Fatalf("merge = %d, history=%v", len(added), history)
	}
	if store.Unread("s1") != 2 {
		t.Fatalf("unread = %d, want 2", store.Unread("s1"))
	}
	if err := store.Save(); err != nil {
		t.Fatal(err)
	}
	reopened := OpenChangeLog(logPath)
	if reopened.Unread("s1") != 2 || len(reopened.Entries("s1")) != 2 {
		t.Fatalf("reopened unread=%d entries=%d", reopened.Unread("s1"), len(reopened.Entries("s1")))
	}
	reopened.MarkRead(now, "s1")
	if reopened.Unread("s1") != 0 {
		t.Fatalf("after MarkRead unread = %d", reopened.Unread("s1"))
	}
}

func TestDiffTicketsAndDeltaJQL(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	src := source.Source{ID: "s1", BaseURL: "https://a.example"}
	prev := []source.Ticket{{Key: "A-1", Title: "One", Status: "To Do"}, {Key: "A-2", Title: "Two", Status: "WIP"}}
	next := []source.Ticket{{Key: "A-2", Title: "Two", Status: "WIP"}, {Key: "A-3", Title: "Three", Status: "To Do"}}
	diff := DiffTickets(prev, next, src, now)
	if len(diff) != 2 {
		t.Fatalf("diff = %+v", diff)
	}
	if q := deltaJQL(`project = OPS ORDER BY updated DESC`, 10*time.Minute); !strings.HasPrefix(q, `(project = OPS) AND updated >= "-11m"`) {
		t.Errorf("deltaJQL = %q", q)
	}
}
