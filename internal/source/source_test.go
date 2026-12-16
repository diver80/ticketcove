package source

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNormalizeBaseURL(t *testing.T) {
	good := map[string]string{
		"acme.atlassian.net":                          "https://acme.atlassian.net",
		" https://acme.service-now.com/now/nav/ui/x ": "https://acme.service-now.com",
		"https://jira.acme.example:8443/secure/":      "https://jira.acme.example:8443",
		"http://localhost:8080/jira":                  "http://localhost:8080",
	}
	for in, want := range good {
		got, err := NormalizeBaseURL(in)
		if err != nil || got != want {
			t.Errorf("%q = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "http://acme.example", "ftp://acme.example", "https://", "javascript:alert(1)"} {
		if got, err := NormalizeBaseURL(in); err == nil {
			t.Errorf("%q was accepted as %q", in, got)
		}
	}
}

func TestValidate(t *testing.T) {
	s, err := Source{Name: " A ", Kind: KindServiceNow, BaseURL: "acme.service-now.com/x"}.Validate()
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "A" || s.Access != AccessSession || s.BaseURL != "https://acme.service-now.com" {
		t.Errorf("source = %+v", s)
	}
	if s.EffectiveQuery() != DefaultEncodedQuery || s.EffectiveTable() != DefaultTable {
		t.Error("defaults not applied")
	}

	tok, err := Source{Name: "Cloud", Kind: KindJira, Access: AccessToken, BaseURL: "acme.atlassian.net", Email: " a@b.c ", APIToken: " tok123 "}.Validate()
	if err != nil {
		t.Fatalf("valid token source rejected: %v", err)
	}
	if tok.Email != "a@b.c" || tok.APIToken != "tok123" {
		t.Errorf("token source not trimmed: %+v", tok)
	}

	for _, bad := range []Source{
		{Kind: KindJira, BaseURL: "a.example"},
		{Name: "x", Kind: "trello", BaseURL: "a.example"},
		{Name: "x", Kind: KindJira, BaseURL: "a.example", Access: AccessToken}, // missing token
		{Name: "x", Kind: KindServiceNow, BaseURL: "a.example", Access: AccessToken, APIToken: "t"},
		{Name: "x", Kind: KindJira},
	} {
		if _, err := bad.Validate(); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
}

func TestStoreRoundTripAndMigration(t *testing.T) {
	dir := t.TempDir()
	st := Store{Path: filepath.Join(dir, "nested", "config.json")}
	cfg, err := st.Load()
	if err != nil || len(cfg.Sources) != 0 {
		t.Fatalf("empty load = %+v, %v", cfg, err)
	}

	// Write a fake jira-quick-access config and verify LoadOrMigrate reads it without touching it.
	jqaPath := filepath.Join(dir, "jqa.json")
	jqaData := `{
		"instances": [
			{"id": "inst-1", "name": "Customer A", "base_url": "https://a.atlassian.net/", "email": "me@a.de", "api_token": "ATATT123456", "jql_query": "project = OPS", "color": "#a78bfa"},
			{"id": "inst-2", "name": "Empty", "base_url": ""},
			{"id": "inst-3", "name": "DC", "base_url": "jira.corp.example", "api_token": "", "changes_disabled": true}
		],
		"poll_interval": 180,
		"branch_prefix": "bugfix/",
		"sort_mode": "priority",
		"changes_hide_own": true,
		"status_check_enabled": false,
		"global_hotkey": true,
		"notifications": false
	}`
	if err := os.WriteFile(jqaPath, []byte(jqaData), 0o600); err != nil {
		t.Fatal(err)
	}

	migrated, n, err := st.LoadOrMigrate(jqaPath)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 || len(migrated.Sources) != 2 {
		t.Fatalf("migrated %d sources: %+v", n, migrated.Sources)
	}
	if migrated.Sources[0].Access != AccessToken || migrated.Sources[0].BaseURL != "https://a.atlassian.net" || migrated.Sources[0].Color != "#a78bfa" {
		t.Errorf("source 0 = %+v", migrated.Sources[0])
	}
	if migrated.Sources[1].Access != AccessSession || !migrated.Sources[1].ChangesDisabled {
		t.Errorf("source 1 = %+v", migrated.Sources[1])
	}
	if migrated.Settings.PollIntervalSec != 180 || migrated.Settings.BranchPrefix != "bugfix/" ||
		!migrated.Settings.StatusCheckDisabled || !migrated.Settings.NotificationsDisabled ||
		migrated.Settings.GlobalHotKeyDisabled || !migrated.Settings.ChangesHideOwn {
		t.Errorf("settings = %+v", migrated.Settings)
	}

	// Second call must load existing TicketCove config without re-migrating.
	loaded, n2, err := st.LoadOrMigrate(jqaPath)
	if err != nil || n2 != 0 || len(loaded.Sources) != 2 {
		t.Fatalf("second LoadOrMigrate = %d, %d, %v", n2, len(loaded.Sources), err)
	}

	// Verify file permissions are owner-only (0600).
	info, err := os.Stat(st.Path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("config perm = %o, want 0600", perm)
	}
}

func TestSortTicketsAndBranchName(t *testing.T) {
	t1 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	tickets := []Ticket{
		{Key: "A-1", Priority: "Low", Column: ColumnDone, Status: "Done", Updated: t1},
		{Key: "A-2", Priority: "Highest", Column: ColumnOpen, Status: "To Do", Updated: t2},
		{Key: "A-3", Priority: "High", Column: ColumnWIP, Status: "In Progress", Updated: t1},
	}

	SortTickets(tickets, SortPriority)
	if tickets[0].Key != "A-2" || tickets[1].Key != "A-3" || tickets[2].Key != "A-1" {
		t.Errorf("priority sort = %v", tickets)
	}

	SortTickets(tickets, SortStatus)
	if tickets[0].Key != "A-3" || tickets[1].Key != "A-2" || tickets[2].Key != "A-1" {
		t.Errorf("status sort = %v", tickets)
	}

	SortTickets(tickets, SortUpdated)
	if tickets[0].Key != "A-2" {
		t.Errorf("updated sort = %v", tickets)
	}

	if got := BranchName("feature/", "OPS-12", "Fix Login: Timeout (VPN)!"); got != "feature/OPS-12-fix-login-timeout-vpn" {
		t.Errorf("branch = %q", got)
	}
	if got := BranchName("fix", "INC001", "Mail down"); got != "fix/INC001-mail-down" {
		t.Errorf("branch = %q", got)
	}
}
