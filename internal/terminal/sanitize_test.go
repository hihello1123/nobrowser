package terminal

import "testing"

func TestSanitizeLineAndMultiline(t *testing.T) {
	raw := " \x1b[31m공지\x1b[0m \x1b]0;hacked-title\x07제목\u009b[2J\u202e테스트\x00 "
	got := SanitizeLine(raw, 0)
	if got != "공지 제목[2J테스트" {
		t.Fatalf("unexpected SanitizeLine output: %q", got)
	}

	trunc := SanitizeLine("가나다라마바사", 4)
	if trunc != "가나다라" {
		t.Fatalf("expected 4 runes '가나다라', got %q", trunc)
	}

	multi := SanitizeMultiline("첫줄\x1b[2J\r\n둘째\x07줄", 0)
	if multi != "첫줄\n둘째줄" {
		t.Fatalf("unexpected SanitizeMultiline output: %q", multi)
	}
}
