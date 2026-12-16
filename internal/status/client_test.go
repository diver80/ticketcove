package status

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientFetchReport(t *testing.T) {
	mainSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/summary.json" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{
			"status": {"indicator": "minor", "description": "Minor Service Outage"},
			"incidents": [{
				"id": "inc1",
				"name": "Jira API latency",
				"status": "investigating",
				"impact": "minor",
				"shortlink": "https://stspg.io/abc",
				"updated_at": "2026-12-16T09:00:00Z",
				"incident_updates": [{"body": "Investigating elevated latency."}]
			}]
		}`))
	}))
	defer mainSrv.Close()

	jiraSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"page": {"id": "p1", "name": "Jira Software", "url": "https://jira-software.status.atlassian.com"},
			"status": {"indicator": "minor", "description": "Degraded Performance"},
			"components": [{"id": "c1", "name": "Issues", "status": "degraded_performance"}]
		}`))
	}))
	defer jiraSrv.Close()

	confSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"page": {"id": "p2", "name": "Confluence", "url": "https://confluence.status.atlassian.com"},
			"status": {"indicator": "none", "description": "All Systems Operational"},
			"components": [{"id": "c2", "name": "Pages", "status": "operational"}]
		}`))
	}))
	defer confSrv.Close()

	c := NewClientWithCustomEndpoints(mainSrv.URL, map[string]string{
		"Confluence":    confSrv.URL,
		"Jira Software": jiraSrv.URL,
	})
	rep, err := c.FetchReport(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rep.OverallIndicator != IndicatorMinor || len(rep.ActiveIncidents) != 1 || rep.ActiveIncidents[0].Body != "Investigating elevated latency." {
		t.Fatalf("report = %+v", rep)
	}
	if len(rep.Services) != 2 || rep.Services[0].Name != "Jira Software" || rep.Services[1].Name != "Confluence" {
		t.Fatalf("services order = %+v", rep.Services)
	}
	if cached := c.GetCachedReport(); cached.OverallIndicator != IndicatorMinor {
		t.Fatalf("cached = %+v", cached)
	}
}
