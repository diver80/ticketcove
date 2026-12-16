package jira

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/diver80/ticketcove/internal/source"
	"github.com/diver80/ticketcove/internal/transport"
)

// fakeDoer answers by path prefix and records the calls.
type fakeDoer struct {
	answer func(req transport.Request) (transport.Response, error)
	calls  []transport.Request
}

func (d *fakeDoer) Do(_ context.Context, req transport.Request) (transport.Response, error) {
	d.calls = append(d.calls, req)
	return d.answer(req)
}

func ok(body string) (transport.Response, error) {
	return transport.Response{Status: 200, Body: []byte(body)}, nil
}

var src = source.Source{ID: "s1", Kind: source.KindJira, BaseURL: "https://acme.atlassian.net"}

func TestSearchCloudPagesByToken(t *testing.T) {
	d := &fakeDoer{answer: func(req transport.Request) (transport.Response, error) {
		u, _ := url.Parse(req.Path)
		if u.Path != "/rest/api/3/search/jql" {
			t.Fatalf("unexpected path %s", u.Path)
		}
		if u.Query().Get("nextPageToken") == "" {
			return ok(`{"issues":[
				{"key":"OPS-1","fields":{"summary":"First","updated":"2026-12-01T10:00:00.000+0100","status":{"name":"To Do","statusCategory":{"key":"new"}},"priority":{"name":"High"},"issuetype":{"name":"Bug"}}},
				{"key":"OPS-2","fields":{"summary":"Second","status":{"name":"In Review","statusCategory":{"key":"indeterminate"}},"priority":null}}
			],"nextPageToken":"abc"}`)
		}
		return ok(`{"issues":[{"key":"OPS-3","fields":{"summary":"Third","status":{"name":"Closed","statusCategory":{"key":"done"}}}}]}`)
	}}
	tickets, err := Search(context.Background(), d, src)
	if err != nil {
		t.Fatal(err)
	}
	if len(tickets) != 3 || len(d.calls) != 2 {
		t.Fatalf("got %d tickets in %d calls", len(tickets), len(d.calls))
	}
	want := []source.Column{source.ColumnOpen, source.ColumnWIP, source.ColumnDone}
	for i, tk := range tickets {
		if tk.Column != want[i] {
			t.Errorf("%s: column %v, want %v", tk.Key, tk.Column, want[i])
		}
	}
	first := tickets[0]
	if first.URL != "https://acme.atlassian.net/browse/OPS-1" || first.Priority != "High" || first.Type != "Bug" || first.Updated.IsZero() || first.SourceID != "s1" {
		t.Errorf("first ticket = %+v", first)
	}
	if got := mustQuery(t, d.calls[0].Path).Get("jql"); got != source.DefaultJQL {
		t.Errorf("jql = %q", got)
	}
	if d.calls[0].Header["X-Atlassian-Token"] != "no-check" {
		t.Error("XSRF header missing")
	}
}

func TestSearchFallsBackToDataCenter(t *testing.T) {
	d := &fakeDoer{answer: func(req transport.Request) (transport.Response, error) {
		u, _ := url.Parse(req.Path)
		switch {
		case u.Path == "/rest/api/3/search/jql":
			return transport.Response{Status: 404}, nil
		case u.Query().Get("startAt") == "0":
			return ok(`{"total":2,"issues":[{"key":"DC-1","fields":{"summary":"a","status":{"name":"Open","statusCategory":{"key":"new"}}}}]}`)
		default:
			return ok(`{"total":2,"issues":[{"key":"DC-2","fields":{"summary":"b","status":{"name":"Done","statusCategory":{"key":"done"}}}}]}`)
		}
	}}
	tickets, err := Search(context.Background(), d, src)
	if err != nil {
		t.Fatal(err)
	}
	if len(tickets) != 2 || tickets[1].Key != "DC-2" {
		t.Fatalf("tickets = %+v", tickets)
	}
	if last := d.calls[len(d.calls)-1].Path; !strings.Contains(last, "startAt=1") {
		t.Errorf("second page asked with %s", last)
	}
}

func TestSearchErrors(t *testing.T) {
	d := &fakeDoer{answer: func(transport.Request) (transport.Response, error) {
		return transport.Response{Status: 400, Body: []byte(`{"errorMessages":["bad jql"]}`)}, nil
	}}
	_, err := Search(context.Background(), d, src)
	var se *transport.StatusError
	if !errors.As(err, &se) || se.Status != 400 || !strings.Contains(se.Detail, "bad jql") {
		t.Fatalf("err = %v", err)
	}

	d = &fakeDoer{answer: func(transport.Request) (transport.Response, error) {
		return transport.Response{}, transport.ErrLoginRequired
	}}
	if _, err := Search(context.Background(), d, src); !errors.Is(err, transport.ErrLoginRequired) {
		t.Fatalf("err = %v", err)
	}
}

func TestWhoami(t *testing.T) {
	d := &fakeDoer{answer: func(transport.Request) (transport.Response, error) { return ok(`{"displayName":"Ada"}`) }}
	name, err := Whoami(context.Background(), d)
	if err != nil || name != "Ada" {
		t.Fatalf("name = %q, err = %v", name, err)
	}
}

func mustQuery(t *testing.T, path string) url.Values {
	t.Helper()
	u, err := url.Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}
