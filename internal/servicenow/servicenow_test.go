package servicenow

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/diver80/ticketcove/internal/source"
	"github.com/diver80/ticketcove/internal/transport"
)

type fakeDoer struct {
	resp transport.Response
	err  error
	req  transport.Request
}

func (d *fakeDoer) Do(_ context.Context, req transport.Request) (transport.Response, error) {
	d.req = req
	return d.resp, d.err
}

var src = source.Source{ID: "sn", Kind: source.KindServiceNow, BaseURL: "https://acme.service-now.com"}

const sample = `{"result":[
 {"sys_id":{"value":"a1","display_value":"a1"},"number":{"value":"INC0010001","display_value":"INC0010001"},
  "short_description":{"value":"Mail down","display_value":"Mail down"},"state":{"value":"3","display_value":"On Hold"},
  "active":{"value":"true","display_value":"true"},"priority":{"value":"2","display_value":"2 - High"},
  "sys_class_name":{"value":"incident","display_value":"Incident"},"sys_updated_on":{"value":"2026-12-10 08:30:00","display_value":"10.12.2026 09:30:00"}},
 {"sys_id":"b2","number":"SCTASK0002","short_description":"Order laptop","state":"1","active":"true","priority":"4","sys_class_name":"sc_task","sys_updated_on":"2026-12-09 12:00:00"},
 {"sys_id":{"value":"c3","display_value":"c3"},"number":{"value":"CHG0003","display_value":"CHG0003"},
  "short_description":{"value":"Patch","display_value":"Patch"},"state":{"value":"-1","display_value":"Implement"},
  "active":{"value":"false","display_value":"false"},"priority":{"value":"3","display_value":"3 - Moderate"},
  "sys_class_name":{"value":"change_request","display_value":"Change Request"},"sys_updated_on":{"value":"","display_value":""}}
]}`

func TestQuery(t *testing.T) {
	d := &fakeDoer{resp: transport.Response{Status: 200, Body: []byte(sample)}}
	tickets, err := Query(context.Background(), d, src)
	if err != nil {
		t.Fatal(err)
	}
	if len(tickets) != 3 {
		t.Fatalf("got %d tickets", len(tickets))
	}
	inc, task, chg := tickets[0], tickets[1], tickets[2]
	if inc.Key != "INC0010001" || inc.Column != source.ColumnWIP || !inc.Waiting || inc.Status != "On Hold" || inc.Type != "Incident" || inc.Priority != "2 - High" {
		t.Errorf("incident = %+v", inc)
	}
	if inc.Updated.IsZero() || inc.Updated.Hour() != 8 {
		t.Errorf("updated = %v, want the UTC value", inc.Updated)
	}
	if inc.URL != "https://acme.service-now.com/nav_to.do?uri=incident.do%3Fsys_id%3Da1" {
		t.Errorf("url = %s", inc.URL)
	}
	// Bare-string fields are read too.
	if task.Key != "SCTASK0002" || task.Column != source.ColumnOpen || task.Waiting {
		t.Errorf("task = %+v", task)
	}
	// Inactive wins over the state value.
	if chg.Column != source.ColumnDone {
		t.Errorf("change = %+v", chg)
	}

	u, _ := url.Parse(d.req.Path)
	if u.Path != "/api/now/table/task" {
		t.Errorf("path = %s", u.Path)
	}
	q := u.Query()
	if q.Get("sysparm_query") != source.DefaultEncodedQuery || q.Get("sysparm_display_value") != "all" {
		t.Errorf("query = %v", q)
	}
}

func TestQueryUsesConfiguredTableAndQuery(t *testing.T) {
	d := &fakeDoer{resp: transport.Response{Status: 200, Body: []byte(`{"result":[]}`)}}
	custom := src
	custom.Table, custom.Query = "incident", "assignment_group=abc^active=true"
	if _, err := Query(context.Background(), d, custom); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(d.req.Path)
	if u.Path != "/api/now/table/incident" || u.Query().Get("sysparm_query") != custom.Query {
		t.Errorf("path = %s", d.req.Path)
	}
}

func TestQueryErrors(t *testing.T) {
	// A sign-in page instead of JSON.
	d := &fakeDoer{resp: transport.Response{Status: 200, Body: []byte("<!DOCTYPE html><html>login</html>")}}
	if _, err := Query(context.Background(), d, src); !errors.Is(err, transport.ErrLoginRequired) {
		t.Errorf("html: err = %v", err)
	}
	d = &fakeDoer{resp: transport.Response{Status: 403, Body: []byte(`{"error":{"message":"ACL"}}`)}}
	var se *transport.StatusError
	if _, err := Query(context.Background(), d, src); !errors.As(err, &se) || se.Status != 403 {
		t.Errorf("403: err = %v", err)
	}
	d = &fakeDoer{err: transport.ErrLoginRequired}
	if _, err := Query(context.Background(), d, src); !errors.Is(err, transport.ErrLoginRequired) {
		t.Errorf("transport: err = %v", err)
	}
}

func TestColumnOf(t *testing.T) {
	cases := []struct {
		table, state, active string
		want                 source.Column
		waiting              bool
	}{
		{"incident", "1", "true", source.ColumnOpen, false},
		{"incident", "2", "true", source.ColumnWIP, false},
		{"incident", "3", "true", source.ColumnWIP, true},
		{"incident", "6", "true", source.ColumnDone, false},
		{"incident", "2", "false", source.ColumnDone, false},
		{"sc_task", "-5", "true", source.ColumnOpen, true},
		{"sc_task", "2", "true", source.ColumnWIP, false},
		{"sc_task", "3", "true", source.ColumnDone, false},
		{"change_request", "-5", "true", source.ColumnOpen, false},
		{"change_request", "-1", "true", source.ColumnWIP, false},
		{"problem", "104", "true", source.ColumnWIP, false},
		{"u_custom", "42", "true", source.ColumnWIP, false},
		{"u_custom", "42", "0", source.ColumnDone, false},
	}
	for _, tc := range cases {
		got, waiting := columnOf(tc.table, tc.state, tc.active)
		if got != tc.want || waiting != tc.waiting {
			t.Errorf("%s state %s active %s = %v/%v, want %v/%v", tc.table, tc.state, tc.active, got, waiting, tc.want, tc.waiting)
		}
	}
}
