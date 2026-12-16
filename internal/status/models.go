package status

import "time"

// Indicator represents the severity level of a service or incident.
type Indicator string

const (
	IndicatorNone        Indicator = "none"        // All Systems Operational
	IndicatorMinor       Indicator = "minor"       // Minor Issue / Degraded
	IndicatorMajor       Indicator = "major"       // Major Outage
	IndicatorCritical    Indicator = "critical"    // Critical Outage
	IndicatorMaintenance Indicator = "maintenance" // Scheduled Maintenance
)

// Incident represents an individual outage, degradation, or maintenance event.
type Incident struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	Impact    string    `json:"impact"`
	Body      string    `json:"body"`
	UpdatedAt time.Time `json:"updated_at"`
	URL       string    `json:"shortlink"`
}

// Component represents a sub-feature or subsystem of a service.
type Component struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Description string `json:"description,omitempty"`
}

// ServiceStatus represents the health and components of a specific Atlassian app.
type ServiceStatus struct {
	Name        string      `json:"name"`
	PageID      string      `json:"page_id"`
	URL         string      `json:"url,omitempty"`
	Indicator   Indicator   `json:"indicator"`
	Description string      `json:"description"`
	Components  []Component `json:"components"`
}

// Report provides an aggregated snapshot of all monitored Atlassian services.
type Report struct {
	OverallIndicator Indicator       `json:"overall_indicator"`
	OverallText      string          `json:"overall_text"`
	Services         []ServiceStatus `json:"services"`
	ActiveIncidents  []Incident      `json:"active_incidents"`
	LastChecked      time.Time       `json:"last_checked"`
	Error            string          `json:"error,omitempty"`
}
