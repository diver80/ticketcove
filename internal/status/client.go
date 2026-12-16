// Package status polls Atlassian's public Statuspage endpoints to surface
// active cloud incidents and service health.
package status

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// ServiceOrder defines the deterministic display order of monitored services.
var ServiceOrder = []string{
	"Jira Software",
	"Jira Service Management",
	"Confluence",
	"Bitbucket",
	"Atlassian Migrations",
	"Atlassian Analytics",
	"Rovo",
	"Rovo Dev",
}

// DefaultServiceEndpoints defines Atlassian's public Statuspage URLs.
var DefaultServiceEndpoints = map[string]string{
	"Jira Software":           "https://jira-software.status.atlassian.com",
	"Jira Service Management": "https://jira-service-management.status.atlassian.com",
	"Confluence":              "https://confluence.status.atlassian.com",
	"Bitbucket":               "https://status.bitbucket.org",
	"Atlassian Migrations":    "https://migrations.status.atlassian.com",
	"Atlassian Analytics":     "https://analytics.status.atlassian.com",
	"Rovo":                    "https://rovo.status.atlassian.com",
	"Rovo Dev":                "https://rovodev.status.atlassian.com",
}

// Client interacts with Atlassian Statuspage REST endpoints.
type Client struct {
	httpClient   *http.Client
	baseURL      string
	serviceURLs  map[string]string
	mu           sync.RWMutex
	cachedReport Report
}

// NewClient returns a production client for https://status.atlassian.com.
func NewClient() *Client {
	return NewClientWithCustomEndpoints("https://status.atlassian.com", DefaultServiceEndpoints)
}

// NewClientWithCustomEndpoints creates a client with custom URLs (for tests).
func NewClientWithCustomEndpoints(baseURL string, serviceURLs map[string]string) *Client {
	c := &Client{
		httpClient:  &http.Client{Timeout: 8 * time.Second},
		baseURL:     strings.TrimRight(baseURL, "/"),
		serviceURLs: make(map[string]string, len(serviceURLs)),
	}
	for k, v := range serviceURLs {
		c.serviceURLs[k] = strings.TrimRight(v, "/")
	}
	c.cachedReport = Report{
		OverallIndicator: IndicatorNone,
		OverallText:      "Not checked yet",
	}
	return c
}

type summaryResponse struct {
	Page struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		URL  string `json:"url"`
	} `json:"page"`
	Status struct {
		Indicator   string `json:"indicator"`
		Description string `json:"description"`
	} `json:"status"`
	Incidents []struct {
		ID              string `json:"id"`
		Name            string `json:"name"`
		Status          string `json:"status"`
		Impact          string `json:"impact"`
		Shortlink       string `json:"shortlink"`
		UpdatedAt       string `json:"updated_at"`
		IncidentUpdates []struct {
			Body string `json:"body"`
		} `json:"incident_updates"`
	} `json:"incidents"`
	Components []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Status      string `json:"status"`
		Description string `json:"description"`
	} `json:"components"`
}

// FetchReport performs a fresh fetch of global and sub-service status.
func (c *Client) FetchReport(ctx context.Context) (Report, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v2/summary.json", nil)
	if err != nil {
		return c.fallbackWithError(fmt.Errorf("create status request: %w", err))
	}
	req.Header.Set("User-Agent", "TicketCove-HealthMonitor/1.0")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return c.fallbackWithError(fmt.Errorf("status request failed: %w", err))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return c.fallbackWithError(fmt.Errorf("status API returned HTTP %d", resp.StatusCode))
	}

	var parsed summaryResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return c.fallbackWithError(fmt.Errorf("decode status json: %w", err))
	}

	report := Report{
		OverallIndicator: Indicator(parsed.Status.Indicator),
		OverallText:      parsed.Status.Description,
		LastChecked:      time.Now(),
	}
	if report.OverallIndicator == "" {
		report.OverallIndicator = IndicatorNone
	}
	if report.OverallText == "" {
		report.OverallText = "All Systems Operational"
	}

	for _, inc := range parsed.Incidents {
		body := ""
		if len(inc.IncidentUpdates) > 0 {
			body = inc.IncidentUpdates[0].Body
		}
		updated, _ := time.Parse(time.RFC3339, inc.UpdatedAt)
		report.ActiveIncidents = append(report.ActiveIncidents, Incident{
			ID:        inc.ID,
			Name:      inc.Name,
			Status:    inc.Status,
			Impact:    inc.Impact,
			Body:      body,
			UpdatedAt: updated,
			URL:       inc.Shortlink,
		})
	}

	if len(c.serviceURLs) > 0 {
		type svcResult struct {
			svc ServiceStatus
			err error
		}
		ch := make(chan svcResult, len(c.serviceURLs))
		for name, sURL := range c.serviceURLs {
			go func(serviceName, targetURL string) {
				sReq, sErr := http.NewRequestWithContext(ctx, http.MethodGet, targetURL+"/api/v2/summary.json", nil)
				if sErr != nil {
					ch <- svcResult{err: sErr}
					return
				}
				sReq.Header.Set("User-Agent", "TicketCove-HealthMonitor/1.0")
				sResp, doErr := c.httpClient.Do(sReq)
				if doErr != nil {
					ch <- svcResult{err: doErr}
					return
				}
				defer sResp.Body.Close()
				if sResp.StatusCode != http.StatusOK {
					ch <- svcResult{err: fmt.Errorf("HTTP %d", sResp.StatusCode)}
					return
				}
				var sub summaryResponse
				if dErr := json.NewDecoder(sResp.Body).Decode(&sub); dErr != nil {
					ch <- svcResult{err: dErr}
					return
				}
				var comps []Component
				for _, comp := range sub.Components {
					comps = append(comps, Component{
						ID:          comp.ID,
						Name:        comp.Name,
						Status:      comp.Status,
						Description: comp.Description,
					})
				}
				ind := Indicator(sub.Status.Indicator)
				if ind == "" {
					ind = IndicatorNone
				}
				pageURL := sub.Page.URL
				if pageURL == "" {
					pageURL = targetURL
				}
				ch <- svcResult{svc: ServiceStatus{
					Name:        serviceName,
					PageID:      sub.Page.ID,
					URL:         pageURL,
					Indicator:   ind,
					Description: sub.Status.Description,
					Components:  comps,
				}}
			}(name, sURL)
		}
		for i := 0; i < len(c.serviceURLs); i++ {
			select {
			case <-ctx.Done():
				return c.fallbackWithError(fmt.Errorf("status services canceled: %w", ctx.Err()))
			case res := <-ch:
				if res.err == nil && res.svc.Name != "" {
					report.Services = append(report.Services, res.svc)
				}
			}
		}
	} else if len(parsed.Components) > 0 {
		for _, comp := range parsed.Components {
			ind := IndicatorNone
			if comp.Status != "operational" {
				ind = IndicatorMinor
			}
			report.Services = append(report.Services, ServiceStatus{
				Name:        comp.Name,
				PageID:      comp.ID,
				URL:         c.baseURL,
				Indicator:   ind,
				Description: comp.Status,
			})
		}
	}

	sortServices(report.Services)

	if ctx.Err() != nil {
		return c.fallbackWithError(fmt.Errorf("context canceled before caching: %w", ctx.Err()))
	}
	c.mu.Lock()
	c.cachedReport = report
	c.mu.Unlock()
	return cloneReport(report), nil
}

// GetCachedReport returns a clone of the last successful status report.
func (c *Client) GetCachedReport() Report {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return cloneReport(c.cachedReport)
}

func (c *Client) fallbackWithError(err error) (Report, error) {
	c.mu.RLock()
	rep := cloneReport(c.cachedReport)
	c.mu.RUnlock()
	rep.Error = err.Error()
	return rep, err
}

func sortServices(services []ServiceStatus) {
	order := make(map[string]int, len(ServiceOrder))
	for i, name := range ServiceOrder {
		order[name] = i
	}
	slices.SortStableFunc(services, func(a, b ServiceStatus) int {
		ia, oka := order[a.Name]
		ib, okb := order[b.Name]
		if oka && okb {
			return ia - ib
		}
		if oka {
			return -1
		}
		if okb {
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
}

func cloneReport(r Report) Report {
	r.ActiveIncidents = slices.Clone(r.ActiveIncidents)
	r.Services = slices.Clone(r.Services)
	for i := range r.Services {
		r.Services[i].Components = slices.Clone(r.Services[i].Components)
	}
	return r
}
