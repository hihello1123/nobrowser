package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// DefaultLang is the built-in fallback locale.
const DefaultLang = "ko"

//go:embed locales/*.json
var localeFS embed.FS

var catalogs = loadCatalogs()

func loadCatalogs() map[string]map[string]string {
	result := make(map[string]map[string]string)
	entries, err := fs.ReadDir(localeFS, "locales")
	if err != nil {
		return result
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		code := strings.ToLower(strings.TrimSuffix(entry.Name(), ".json"))
		raw, err := localeFS.ReadFile(path.Join("locales", entry.Name()))
		if err != nil {
			continue
		}
		var dict map[string]string
		if err := json.Unmarshal(raw, &dict); err != nil {
			continue
		}
		result[code] = dict
	}
	return result
}

// Available returns all loaded locale codes sorted consistently (ko, en, ja first, then alphabetical).
func Available() []string {
	priority := map[string]int{"ko": 0, "en": 1, "ja": 2}
	codes := make([]string, 0, len(catalogs))
	for code := range catalogs {
		codes = append(codes, code)
	}
	sort.Slice(codes, func(i, j int) bool {
		pi, okI := priority[codes[i]]
		pj, okJ := priority[codes[j]]
		if okI && okJ {
			return pi < pj
		}
		if okI != okJ {
			return okI
		}
		return codes[i] < codes[j]
	})
	return codes
}

// Exists checks whether a language code exists in the embedded catalog.
func Exists(lang string) bool {
	code := strings.ToLower(strings.TrimSpace(lang))
	_, ok := catalogs[code]
	return ok
}

// Resolve maps an explicit user selection (language code, alias, or 1-based Available index)
// to a loaded catalog code. Returns false if no loaded catalog matches.
func Resolve(lang string) (string, bool) {
	raw := strings.ToLower(strings.TrimSpace(lang))
	if raw == "" {
		return "", false
	}
	avail := Available()
	switch raw {
	case "kr", "kor", "korean", "한국어":
		raw = "ko"
	case "eng", "english", "en-us", "en_us":
		raw = "en"
	case "jp", "jpn", "japanese", "日本語":
		raw = "ja"
	default:
		// Support 1-based numeric menu selection from Available() order.
		var idx int
		if _, err := fmt.Sscanf(raw, "%d", &idx); err == nil && fmt.Sprintf("%d", idx) == raw {
			if idx >= 1 && idx <= len(avail) {
				return avail[idx-1], true
			}
		}
		if sep := strings.IndexAny(raw, "-_"); sep > 0 {
			raw = raw[:sep]
		}
	}
	if _, ok := catalogs[raw]; ok {
		return raw, true
	}
	return "", false
}

// Normalize maps language codes, numeric shortcuts ("1","2","3"), or locale tags (e.g. "en_US")
// to a supported catalog key, falling back to DefaultLang.
func Normalize(lang string) string {
	if code, ok := Resolve(lang); ok {
		return code
	}
	return DefaultLang
}

// Label returns the human-readable display name for a language code (e.g., "한국어", "English", "日本語").
func Label(lang string) string {
	code := Normalize(lang)
	if dict, ok := catalogs[code]; ok {
		if name := strings.TrimSpace(dict["lang.name"]); name != "" {
			return name
		}
	}
	return code
}

// T resolves a translation key for lang, falling back to DefaultLang (and then the key itself),
// and formats optional sprintf arguments.
func T(lang, key string, args ...any) string {
	code := Normalize(lang)
	tmpl, ok := catalogs[code][key]
	if !ok || tmpl == "" {
		tmpl, ok = catalogs[DefaultLang][key]
	}
	if !ok || tmpl == "" {
		tmpl = key
	}
	if len(args) == 0 {
		return tmpl
	}
	return fmt.Sprintf(tmpl, args...)
}
