package i18n

import (
	"regexp"
	"slices"
	"testing"
)

var fmtVerbRe = regexp.MustCompile(`%[-+#0-9.*]*[dsfvtqcxX]`)

func TestAvailableLocalesAndParity(t *testing.T) {
	avail := Available()
	for _, want := range []string{"ko", "en", "ja"} {
		if !slices.Contains(avail, want) {
			t.Fatalf("missing embedded locale %q in Available()=%v", want, avail)
		}
	}

	base := catalogs[DefaultLang]
	if len(base) == 0 {
		t.Fatalf("default locale %q catalog is empty", DefaultLang)
	}

	for _, code := range avail {
		dict := catalogs[code]
		for k, baseVal := range base {
			val, ok := dict[k]
			if !ok || val == "" {
				t.Errorf("locale %q missing or empty key %q", code, k)
				continue
			}
			baseVerbs := fmtVerbRe.FindAllString(baseVal, -1)
			valVerbs := fmtVerbRe.FindAllString(val, -1)
			if !slices.Equal(baseVerbs, valVerbs) {
				t.Errorf("locale %q key %q format verbs mismatch: got %v, want %v", code, k, valVerbs, baseVerbs)
			}
		}
		for k := range dict {
			if _, ok := base[k]; !ok {
				t.Errorf("locale %q has extra key %q not present in %q", code, k, DefaultLang)
			}
		}
	}
}

func TestNormalizeAndLookup(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"ko", "ko"},
		{"1", "ko"},
		{"en", "en"},
		{"EN_US", "en"},
		{"2", "en"},
		{"ja", "ja"},
		{"jp", "ja"},
		{"3", "ja"},
		{"unknown", "ko"},
		{"", "ko"},
	}
	for _, tc := range cases {
		if got := Normalize(tc.in); got != tc.want {
			t.Errorf("Normalize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if got := T("en", "login.banner"); got == "" || got == "login.banner" {
		t.Fatalf("unexpected translation for en login.banner: %q", got)
	}
	if got := T("en", "nonexistent.key"); got != "nonexistent.key" {
		t.Fatalf("expected raw key fallback, got %q", got)
	}
	if code, ok := Resolve("xyz"); ok || code != "" {
		t.Fatalf("Resolve(xyz) = (%q, %v), want (\"\", false)", code, ok)
	}
}
