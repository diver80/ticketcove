// Package servicenow reads task records from a ServiceNow instance through
// its Table API.
package servicenow

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/diver80/ticketcove/internal/source"
	"github.com/diver80/ticketcove/internal/transport"
)

const (
	limit  = "200"
	fields = "sys_id,number,short_description,state,active,priority,sys_class_name,sys_updated_on"
)

// SessionPrepareJS finds the session token ServiceNow expects as X-UserToken
// when cookies authenticate a REST call. The token is a global of every
// classic page (g_ck); the unified navigation keeps it in its content frame.
// As a last resort it is read from the classic navigation page's source.
// The result is cached on the page.
const SessionPrepareJS = `let ck = window.__ticketcoveCk || window.g_ck || (window.NOW && window.NOW.g_ck) || "";
if (!ck) {
  try {
    const f = document.getElementById("gsft_main");
    ck = (f && f.contentWindow && f.contentWindow.g_ck) || "";
  } catch (e) {}
}
if (!ck) {
  try {
    const page = await (await fetch("/navpage.do", {credentials: "same-origin"})).text();
    const m = page.match(/g_ck\s*=\s*['"]([^'"]+)['"]/);
    if (m) ck = m[1];
  } catch (e) {}
}
if (ck) {
  window.__ticketcoveCk = ck;
  headers["X-UserToken"] = ck;
}`

// value is a field as sysparm_display_value=all returns it. Older or
// customized instances may answer with a bare string instead.
type value struct {
	Value   string `json:"value"`
	Display string `json:"display_value"`
}

func (v *value) UnmarshalJSON(data []byte) error {
	var s string
	if json.Unmarshal(data, &s) == nil {
		v.Value, v.Display = s, s
		return nil
	}
	type plain value
	return json.Unmarshal(data, (*plain)(v))
}

// Query returns the records of the source's encoded query.
func Query(ctx context.Context, d transport.Doer, src source.Source) ([]source.Ticket, error) {
	table := src.EffectiveTable()
	q := url.Values{
		"sysparm_query":                  {src.EffectiveQuery()},
		"sysparm_fields":                 {fields},
		"sysparm_display_value":          {"all"},
		"sysparm_exclude_reference_link": {"true"},
		"sysparm_limit":                  {limit},
	}
	resp, err := d.Do(ctx, transport.Request{
		Method: http.MethodGet,
		Path:   "/api/now/table/" + url.PathEscape(table) + "?" + q.Encode(),
		Header: map[string]string{"Accept": "application/json"},
	})
	if err != nil {
		return nil, err
	}
	if resp.Status != http.StatusOK {
		return nil, transport.NewStatusError(resp)
	}
	var out struct {
		Result []map[string]value `json:"result"`
	}
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		// A sign-in page answers 200 with HTML.
		if strings.HasPrefix(strings.TrimSpace(string(resp.Body)), "<") {
			return nil, transport.ErrLoginRequired
		}
		return nil, fmt.Errorf("servicenow: %w", err)
	}
	tickets := make([]source.Ticket, 0, len(out.Result))
	for _, rec := range out.Result {
		class := rec["sys_class_name"].Value
		if class == "" {
			class = table
		}
		col, waiting := columnOf(class, rec["state"].Value, rec["active"].Value)
		updated, _ := time.ParseInLocation("2006-01-02 15:04:05", rec["sys_updated_on"].Value, time.UTC)
		tickets = append(tickets, source.Ticket{
			SourceID:    src.ID,
			SourceName:  src.Name,
			SourceColor: src.EffectiveColor(),
			Key:         rec["number"].Display,
			Title:       rec["short_description"].Display,
			Status:      rec["state"].Display,
			Column:      col,
			Waiting:     waiting,
			Type:        rec["sys_class_name"].Display,
			Priority:    rec["priority"].Display,
			PriorityID:  rec["priority"].Value,
			Updated:     updated,
			URL:         RecordURL(src.BaseURL, class, rec["sys_id"].Value),
		})
	}
	return tickets, nil
}

// RecordURL opens a record inside the instance's navigation frame.
func RecordURL(base, table, sysID string) string {
	return base + "/nav_to.do?uri=" + url.QueryEscape(table+".do?sys_id="+sysID)
}
