package terminal

import (
	"bytes"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

type chunkRecorder struct {
	chunks [][]byte
	joined bytes.Buffer
}

func (c *chunkRecorder) Write(p []byte) (int, error) {
	cp := append([]byte(nil), p...)
	c.chunks = append(c.chunks, cp)
	return c.joined.Write(p)
}

func TestWriteText_DialupMatchesInstantAndPreservesANSIUTF8(t *testing.T) {
	theme := GetTheme(ThemeBlue)
	sample := theme.Header("  === [채널: 개발자갤러리] ===") + "\r\n" +
		theme.Accent("  안녕하세요") + " 테스트 문자열입니다!\r\n"

	var instantBuf bytes.Buffer
	WriteText(&instantBuf, sample, OutputInstant, 4*time.Millisecond)

	rec := &chunkRecorder{}
	WriteText(rec, sample, OutputDialup, time.Microsecond)

	if rec.joined.String() != instantBuf.String() {
		t.Fatalf("dialup output mismatch:\ngot:  %q\nwant: %q", rec.joined.String(), instantBuf.String())
	}
	if len(rec.chunks) < 3 {
		t.Fatalf("expected multiple chunks in dialup mode, got %d", len(rec.chunks))
	}

	for idx, ch := range rec.chunks {
		if !utf8.Valid(ch) {
			t.Fatalf("chunk %d is not valid UTF-8: %q", idx, ch)
		}
		// Any ESC in a chunk must have a complete CSI sequence in that same chunk.
		s := string(ch)
		if lastEsc := strings.LastIndexByte(s, 0x1b); lastEsc >= 0 {
			rest := s[lastEsc:]
			if !strings.Contains(rest, "m") {
				t.Fatalf("chunk %d split ANSI sequence: %q", idx, s)
			}
		}
	}
}
