package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/diver80/ticketcove/internal/theme"
)

// PaletteToUITheme maps a MailCove/Omarchy palette into a native mygo/ui Theme
// with guaranteed contrast between Surface, SurfaceHover and Border.
func PaletteToUITheme(pal theme.Palette) *ui.Theme {
	base := ui.DarkTheme()
	if pal.IsLight {
		base = ui.LightTheme()
	}

	bg := hexColor(pal.Background, base.Background)
	surface := hexColor(pal.LighterBg, base.Surface)
	if pal.IsLight {
		surface = hexColor(pal.DarkBackground, base.Surface)
	}
	surfaceHover := hexColor(pal.Selection, base.SurfaceHover)
	border := hexColor(pal.Border, base.Border)
	text := hexColor(pal.Foreground, base.Text)
	muted := hexColor(pal.DarkForeground, base.TextMuted)
	accent := hexColor(pal.Accent, base.Accent)

	if pal.IsLight {
		if luminance(surface)-luminance(surfaceHover) < 0.05 {
			surfaceHover = blendColor(surface, text, 0.10)
		}
		if luminance(surface)-luminance(border) < 0.08 {
			border = blendColor(surface, text, 0.18)
		}
	} else {
		if luminance(surfaceHover)-luminance(surface) < 0.05 {
			surfaceHover = blendColor(surface, text, 0.15)
		}
		if luminance(border)-luminance(surface) < 0.06 {
			border = blendColor(surface, text, 0.22)
		}
	}
	surfacePressed := blendColor(surfaceHover, bg, 0.25)

	var accentHover, accentPressed, accentText style.Color
	if pal.IsLight {
		accentHover = darkenColor(accent, 0.10)
		accentPressed = darkenColor(accent, 0.20)
		accentText = style.Hex("#ffffff")
	} else {
		accentHover = lightenColor(accent, 0.12)
		accentPressed = darkenColor(accent, 0.12)
		if luminance(accent) > 0.58 {
			accentText = hexColor(pal.DarkerBackground, style.Hex("#11111b"))
		} else {
			accentText = style.Hex("#ffffff")
		}
	}

	danger := hexColor(pal.Red, base.Danger)
	warning := hexColor(pal.Yellow, base.Warning)
	success := hexColor(pal.Green, base.Success)
	selection := accent.Alpha(0.38)
	if pal.IsLight {
		selection = accent.Alpha(0.26)
	}

	out := *base
	out.Dark = !pal.IsLight
	out.Background = bg
	out.Surface = surface
	out.SurfaceHover = surfaceHover
	out.SurfacePressed = surfacePressed
	out.Border = border
	out.Text = text
	out.TextMuted = muted
	out.Accent = accent
	out.AccentHover = accentHover
	out.AccentPressed = accentPressed
	out.AccentText = accentText
	out.Danger = danger
	out.Warning = warning
	out.Success = success
	out.Selection = selection
	out.Focus = accent.Alpha(0.60)
	out.Inverse = text
	out.InverseText = bg
	out.Scrollbar = muted.Alpha(0.35)
	out.Radius = 7
	out.Spacing = 4
	return &out
}

func hexColor(raw string, fallback style.Color) style.Color {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback
	}
	if !strings.HasPrefix(s, "#") {
		s = "#" + s
	}
	if len(s) != 7 && len(s) != 4 && len(s) != 9 {
		return fallback
	}
	return style.Hex(s)
}

func blendColor(a, b style.Color, t float32) style.Color {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	lerp := func(x, y uint8) uint8 {
		return uint8(float32(x)*(1-t) + float32(y)*t)
	}
	return style.RGB(lerp(a.R, b.R), lerp(a.G, b.G), lerp(a.B, b.B))
}

func darkenColor(c style.Color, amount float32) style.Color {
	return blendColor(c, style.RGB(0, 0, 0), amount)
}

func lightenColor(c style.Color, amount float32) style.Color {
	return blendColor(c, style.RGB(255, 255, 255), amount)
}

func luminance(c style.Color) float32 {
	return (0.2126*float32(c.R) + 0.7152*float32(c.G) + 0.0722*float32(c.B)) / 255.0
}

type themeChoice struct {
	Label string
	Mode  string // "auto", "omarchy", or "preset"
	Name  string // preset slug when Mode == "preset"
}

func buildThemeChoices() []themeChoice {
	choices := []themeChoice{
		{Label: "Auto (System / Omarchy)", Mode: "auto"},
		{Label: "Omarchy Live", Mode: "omarchy"},
	}
	for _, p := range theme.ListPresets() {
		choices = append(choices, themeChoice{
			Label: fmt.Sprintf("%s (%s)", p.Label, p.Name),
			Mode:  "preset",
			Name:  p.Name,
		})
	}
	return choices
}

func themeChoiceLabels() []string {
	choices := buildThemeChoices()
	labels := make([]string, len(choices))
	for i, ch := range choices {
		labels[i] = ch.Label
	}
	return labels
}

func themeLabelFor(mode, preset string) string {
	choices := buildThemeChoices()
	if mode == "" {
		mode = "auto"
	}
	for _, ch := range choices {
		if ch.Mode == mode && (mode != "preset" || ch.Name == preset) {
			return ch.Label
		}
	}
	return choices[0].Label
}

func parseThemeLabel(label string) (mode, preset string) {
	for _, ch := range buildThemeChoices() {
		if ch.Label == label {
			return ch.Mode, ch.Name
		}
	}
	return "auto", ""
}
