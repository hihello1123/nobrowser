package terminal

import (
	"strings"

	"github.com/mattn/go-runewidth"
)

// FitWidth truncates s with "..." so its display column width never exceeds maxWidth.
func FitWidth(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) <= maxWidth {
		return s
	}
	if maxWidth <= 3 {
		return runewidth.Truncate(s, maxWidth, "")
	}
	return runewidth.Truncate(s, maxWidth, "...")
}

// PadRight pads or truncates s so its terminal column width equals width.
func PadRight(s string, width int) string {
	if width <= 0 {
		return ""
	}
	fitted := FitWidth(s, width)
	w := runewidth.StringWidth(fitted)
	if w >= width {
		return fitted
	}
	return fitted + strings.Repeat(" ", width-w)
}

// PadBanner centers text inside a full-width retro banner bar.
func PadBanner(text string, width int) string {
	if width <= 0 {
		return text
	}
	fitted := FitWidth(text, width)
	w := runewidth.StringWidth(fitted)
	if w >= width {
		return fitted
	}
	left := (width - w) / 2
	right := width - w - left
	return strings.Repeat(" ", left) + fitted + strings.Repeat(" ", right)
}
