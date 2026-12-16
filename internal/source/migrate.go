package source

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultQuickAccessConfigPath returns ~/.jira-quick-access/config.json.
func DefaultQuickAccessConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".jira-quick-access", "config.json")
}

// jqaConfig mirrors the relevant subset of jira-quick-access's config.json.
type jqaConfig struct {
	Instances          []jqaInstance `json:"instances"`
	BaseURL            string        `json:"base_url"`
	Email              string        `json:"email"`
	APIToken           string        `json:"api_token"`
	JQLQuery           string        `json:"jql_query"`
	PollInterval       int           `json:"poll_interval"`
	StatusCheckEnabled *bool         `json:"status_check_enabled"`
	BranchPrefix       string        `json:"branch_prefix"`
	GlobalHotKey       *bool         `json:"global_hotkey"`
	Notifications      *bool         `json:"notifications"`
	SortMode           string        `json:"sort_mode"`
	ChangesHideOwn     bool          `json:"changes_hide_own"`
}

type jqaInstance struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	BaseURL         string `json:"base_url"`
	Email           string `json:"email"`
	APIToken        string `json:"api_token"`
	JQLQuery        string `json:"jql_query"`
	Color           string `json:"color"`
	ChangesDisabled bool   `json:"changes_disabled"`
}

// ImportQuickAccess reads a Jira Quick Access config file (read-only) and
// converts its configured Jira instances and preferences into a TicketCove Config.
// Blank placeholder instances without a BaseURL are skipped.
func ImportQuickAccess(path string) (Config, int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, 0, err
	}
	var raw jqaConfig
	if err := json.Unmarshal(data, &raw); err != nil {
		return Config{}, 0, fmt.Errorf("parse jira-quick-access config: %w", err)
	}

	instances := raw.Instances
	if len(instances) == 0 && strings.TrimSpace(raw.BaseURL) != "" {
		instances = []jqaInstance{{
			ID:       "inst-1",
			Name:     "Jira",
			BaseURL:  raw.BaseURL,
			Email:    raw.Email,
			APIToken: raw.APIToken,
			JQLQuery: raw.JQLQuery,
		}}
	}

	var cfg Config
	if raw.PollInterval >= 30 {
		cfg.Settings.PollIntervalSec = raw.PollInterval
	}
	if p := strings.TrimSpace(raw.BranchPrefix); p != "" {
		cfg.Settings.BranchPrefix = p
	}
	cfg.Settings.SortMode = raw.SortMode
	cfg.Settings.ChangesHideOwn = raw.ChangesHideOwn
	if raw.StatusCheckEnabled != nil && !*raw.StatusCheckEnabled {
		cfg.Settings.StatusCheckDisabled = true
	}
	if raw.GlobalHotKey != nil && !*raw.GlobalHotKey {
		cfg.Settings.GlobalHotKeyDisabled = true
	}
	if raw.Notifications != nil && !*raw.Notifications {
		cfg.Settings.NotificationsDisabled = true
	}

	seenIDs := map[string]bool{}
	for i, inst := range instances {
		if strings.TrimSpace(inst.BaseURL) == "" {
			continue
		}
		id := strings.TrimSpace(inst.ID)
		if id == "" || seenIDs[id] {
			id = NewID()
		}
		seenIDs[id] = true

		name := strings.TrimSpace(inst.Name)
		if name == "" {
			name = fmt.Sprintf("Jira %d", i+1)
		}
		access := AccessSession
		if strings.TrimSpace(inst.APIToken) != "" {
			access = AccessToken
		}
		src, err := Source{
			ID:              id,
			Name:            name,
			Kind:            KindJira,
			Access:          access,
			BaseURL:         inst.BaseURL,
			Email:           inst.Email,
			APIToken:        inst.APIToken,
			Query:           inst.JQLQuery,
			Color:           NormalizeColor(inst.Color, DefaultColor(len(cfg.Sources))),
			ChangesDisabled: inst.ChangesDisabled,
		}.Validate()
		if err != nil {
			continue
		}
		cfg.Sources = append(cfg.Sources, src)
	}
	return cfg, len(cfg.Sources), nil
}
