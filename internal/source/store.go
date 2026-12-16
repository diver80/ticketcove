package source

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Config is what TicketCove keeps between runs.
type Config struct {
	Sources  []Source `json:"sources"`
	Settings Settings `json:"settings,omitempty"`
}

// Store reads and writes the config file at Path.
type Store struct{ Path string }

// DefaultStore is the config file in the user's config directory.
func DefaultStore() (Store, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return Store{}, err
	}
	return Store{Path: filepath.Join(dir, "ticketcove", "config.json")}, nil
}

// ChangelogPath returns the changelog file stored alongside the config file.
func (s Store) ChangelogPath() string {
	return filepath.Join(filepath.Dir(s.Path), "changelog.json")
}

// Exists reports whether the config file already exists on disk.
func (s Store) Exists() bool {
	_, err := os.Stat(s.Path)
	return err == nil
}

// Load returns the saved config, or an empty one when none exists yet.
func (s Store) Load() (Config, error) {
	var cfg Config
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	err = json.Unmarshal(data, &cfg)
	return cfg, err
}

// LoadOrMigrate loads the existing config, or—when no config exists yet and
// jqaPath points to an existing Jira Quick Access config—imports it read-only,
// persists the new TicketCove config with 0600 permissions, and returns the
// number of migrated sources.
func (s Store) LoadOrMigrate(jqaPath string) (Config, int, error) {
	if s.Exists() {
		cfg, err := s.Load()
		return cfg, 0, err
	}
	if jqaPath == "" {
		return Config{}, 0, nil
	}
	if _, err := os.Stat(jqaPath); err != nil {
		return Config{}, 0, nil
	}
	cfg, count, err := ImportQuickAccess(jqaPath)
	if err != nil || count == 0 {
		return Config{}, 0, err
	}
	if err := s.Save(cfg); err != nil {
		return cfg, count, err
	}
	return cfg, count, nil
}

// Save writes the config atomically with owner-only permissions.
func (s Store) Save(cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.Path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.Path)
}
