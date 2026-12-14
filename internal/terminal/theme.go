package terminal

import "strings"

// Supported ANSI terminal themes.
const (
	ThemeBlue  = "blue"
	ThemeGreen = "green"
	ThemeMono  = "mono"
)

const ansiReset = "\x1b[0m"

// Theme applies consistent retro ANSI formatting to terminal output.
type Theme struct {
	Name   string
	Label  string
	banner string
	header string
	accent string
	muted  string
	err    string
	ok     string
	prompt string
}

// GetTheme returns the requested theme, defaulting to ThemeBlue.
func GetTheme(name string) Theme {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case ThemeGreen:
		return Theme{
			Name:   ThemeGreen,
			Label:  "터미널 그린",
			banner: "\x1b[1;32m",
			header: "\x1b[1;32m",
			accent: "\x1b[92m",
			muted:  "\x1b[2;32m",
			err:    "\x1b[1;31m",
			ok:     "\x1b[1;92m",
			prompt: "\x1b[1;32m",
		}
	case ThemeMono:
		return Theme{
			Name:   ThemeMono,
			Label:  "모노",
			banner: "\x1b[1m",
			header: "\x1b[1m",
			accent: "\x1b[1;37m",
			muted:  "\x1b[2m",
			err:    "\x1b[1;7m",
			ok:     "\x1b[1m",
			prompt: "\x1b[1m",
		}
	default:
		return Theme{
			Name:   ThemeBlue,
			Label:  "하이텔 블루",
			banner: "\x1b[1;37;44m",
			header: "\x1b[1;96m",
			accent: "\x1b[1;93m",
			muted:  "\x1b[37m",
			err:    "\x1b[1;91m",
			ok:     "\x1b[1;92m",
			prompt: "\x1b[1;96m",
		}
	}
}

// Clear returns ANSI sequences to clear the screen and move cursor home.
func (t Theme) Clear() string {
	return "\x1b[2J\x1b[H"
}

// Reset returns the ANSI reset sequence.
func (t Theme) Reset() string {
	return ansiReset
}

func (t Theme) wrap(code, s string) string {
	if code == "" {
		return s
	}
	return code + s + ansiReset
}

func (t Theme) Banner(s string) string  { return t.wrap(t.banner, s) }
func (t Theme) Header(s string) string  { return t.wrap(t.header, s) }
func (t Theme) Accent(s string) string  { return t.wrap(t.accent, s) }
func (t Theme) Muted(s string) string   { return t.wrap(t.muted, s) }
func (t Theme) Error(s string) string   { return t.wrap(t.err, s) }
func (t Theme) Success(s string) string { return t.wrap(t.ok, s) }
func (t Theme) Prompt(s string) string  { return t.wrap(t.prompt, s) }

// Divider returns a horizontal separator line of the given width.
func (t Theme) Divider(width int) string {
	if width <= 0 {
		width = 54
	}
	return t.Muted(strings.Repeat("-", width))
}
