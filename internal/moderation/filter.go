package moderation

import (
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

var (
	// Korean Resident Registration Number (RRN): YYMMDD-[1-4]XXXXXX (optional hyphen/space).
	rrnPattern = regexp.MustCompile(`(?:^|[^0-9])\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])[- ]?[1-4]\d{6}(?:[^0-9]|$)`)
	// Korean mobile phone numbers: 010-1234-5678, +82-10-1234-5678, or 01012345678.
	phonePattern = regexp.MustCompile(`(?:^|[^0-9])(?:(?:\+?82[- .]?)?0?1[016789][- .]\d{3,4}[- .]\d{4}|01[016789]\d{7,8})(?:[^0-9]|$)`)
)

// CheckPII reports whether text contains sensitive Korean PII (RRN or mobile phone).
func CheckPII(text string) (bool, string) {
	if strings.TrimSpace(text) == "" {
		return false, ""
	}
	if rrnPattern.MatchString(text) {
		return true, "주민등록번호"
	}
	if phonePattern.MatchString(text) {
		return true, "휴대폰 번호"
	}
	return false, ""
}

func normalizeForFilter(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if unicode.IsSpace(r) {
			continue
		}
		switch r {
		case '-', '_', '.', ',', '/', '\\', '|', '*', '~', '!', '?', '`', '\'', '"', '\u200b', '\u200c', '\u200d', '\ufeff':
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// MatchBlockedTerm reports whether text matches any term after normalizing separators.
func MatchBlockedTerm(text string, terms []string) (bool, string) {
	normText := normalizeForFilter(text)
	if normText == "" || len(terms) == 0 {
		return false, ""
	}
	for _, term := range terms {
		normTerm := normalizeForFilter(term)
		if normTerm == "" {
			continue
		}
		if strings.Contains(normText, normTerm) {
			return true, term
		}
	}
	return false, ""
}

type dupEntry struct {
	normalized string
	at         time.Time
}

// DuplicateGuard prevents identical repeated payloads within a short cooldown window.
type DuplicateGuard struct {
	mu      sync.Mutex
	entries map[string]dupEntry
	nowFn   func() time.Time
}

// NewDuplicateGuard creates a DuplicateGuard using wall clock time.
func NewDuplicateGuard() *DuplicateGuard {
	return &DuplicateGuard{
		entries: make(map[string]dupEntry),
		nowFn:   time.Now,
	}
}

// Allow checks whether ipHash in scope may submit text, rejecting identical consecutive
// normalized payloads within window.
func (g *DuplicateGuard) Allow(ipHash, scope, text string, window time.Duration) (bool, time.Duration) {
	if window <= 0 {
		return true, 0
	}
	norm := normalizeForFilter(text)
	if norm == "" {
		return true, 0
	}

	key := ipHash + "|" + scope
	now := g.nowFn()

	g.mu.Lock()
	defer g.mu.Unlock()

	if prev, ok := g.entries[key]; ok {
		elapsed := now.Sub(prev.at)
		if prev.normalized == norm && elapsed < window {
			return false, window - elapsed
		}
	}

	g.entries[key] = dupEntry{normalized: norm, at: now}
	if len(g.entries) > 4096 {
		for k, v := range g.entries {
			if now.Sub(v.at) >= window*2 {
				delete(g.entries, k)
			}
		}
	}
	return true, 0
}
