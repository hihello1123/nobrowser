package terminal

import (
	"testing"

	"github.com/mattn/go-runewidth"
)

func TestLayoutWidthHelpers(t *testing.T) {
	if got := FitWidth("안녕하세요 개발자갤러리입니다", 10); runewidth.StringWidth(got) > 10 {
		t.Fatalf("FitWidth exceeded 10 cols: %q (w=%d)", got, runewidth.StringWidth(got))
	}

	padded := PadRight("한글abc", 12)
	if w := runewidth.StringWidth(padded); w != 12 {
		t.Fatalf("PadRight width = %d, want 12 (%q)", w, padded)
	}

	banner := PadBanner("[ DIALUP-BBS ]", 40)
	if w := runewidth.StringWidth(banner); w != 40 {
		t.Fatalf("PadBanner width = %d, want 40 (%q)", w, banner)
	}
}
