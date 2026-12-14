package terminal

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	ansiCSIPattern = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	ansiOSCPattern = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)?`)
)

// IsSafeInputRune reports whether r is safe for interactive terminal input
// (rejects C0 controls, DEL, C1 controls 0x80..0x9F, and Unicode BiDi overrides).
func IsSafeInputRune(r rune) bool {
	if r == utf8.RuneError {
		return false
	}
	if r < 0x20 || r == 0x7F {
		return false
	}
	if r >= 0x80 && r <= 0x9F {
		return false
	}
	if (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) {
		return false
	}
	return true
}

// SanitizeLine strips ANSI/terminal escape sequences, control characters, and BiDi
// overrides, collapses newlines to spaces, trims whitespace, and caps rune count.
func SanitizeLine(s string, maxRunes int) string {
	return sanitizeText(s, maxRunes, false)
}

// SanitizeMultiline strips ANSI/terminal escape sequences, control characters (except '\n'),
// and BiDi overrides, normalizes CRLF/CR to LF, trims whitespace, and caps rune count.
func SanitizeMultiline(s string, maxRunes int) string {
	return sanitizeText(s, maxRunes, true)
}

func sanitizeText(s string, maxRunes int, keepNewlines bool) string {
	if s == "" {
		return ""
	}
	cleaned := ansiOSCPattern.ReplaceAllString(s, "")
	cleaned = ansiCSIPattern.ReplaceAllString(cleaned, "")
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")
	cleaned = strings.ReplaceAll(cleaned, "\r", "\n")

	var b strings.Builder
	b.Grow(len(cleaned))
	count := 0
	for _, r := range cleaned {
		if keepNewlines && r == '\n' {
			if maxRunes > 0 && count >= maxRunes {
				break
			}
			b.WriteByte('\n')
			count++
			continue
		}
		if r == '\n' || r == '\t' {
			if maxRunes > 0 && count >= maxRunes {
				break
			}
			b.WriteByte(' ')
			count++
			continue
		}
		if !IsSafeInputRune(r) {
			continue
		}
		if maxRunes > 0 && count >= maxRunes {
			break
		}
		b.WriteRune(r)
		count++
	}
	return strings.TrimSpace(b.String())
}
