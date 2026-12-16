package theme

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPresetsAndOmarchyResolve(t *testing.T) {
	presets := ListPresets()
	if len(presets) < 20 {
		t.Fatalf("expected MailCove presets, got %d", len(presets))
	}
	if presets[0].Name != "diver" || presets[1].Name != "diver-light" {
		t.Errorf("first presets = %s, %s", presets[0].Name, presets[1].Name)
	}

	p, src := ResolveActive(Config{Mode: "preset", Preset: "tokyo-night"})
	if p.Name != "tokyo-night" || p.IsLight || src != "preset:tokyo-night" {
		t.Errorf("resolve preset = %+v (%s)", p, src)
	}

	tomlPath := filepath.Join(t.TempDir(), "colors.toml")
	if err := os.WriteFile(tomlPath, []byte(`
background = "#1e1e2e"
foreground = "#cdd6f4"
accent = "#cba6f7"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OMARCHY_COLORS_TOML", tomlPath)
	live, src := ResolveActive(Config{Mode: "omarchy"})
	if live.Background != "#1e1e2e" || live.Accent != "#cba6f7" || src == "" {
		t.Errorf("live omarchy = %+v (%s)", live, src)
	}
}
