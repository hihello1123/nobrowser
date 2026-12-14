package terminal

import (
	"bytes"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

// Supported terminal text output modes.
const (
	OutputInstant = "instant"
	OutputDialup  = "dialup"
)

// NormalizeOutputMode returns the canonical mode name and Korean UI label.
func NormalizeOutputMode(mode string) (string, string) {
	if strings.EqualFold(strings.TrimSpace(mode), OutputDialup) {
		return OutputDialup, "모뎀 출력 (좌라라락)"
	}
	return OutputInstant, "즉시 출력"
}

// WriteText writes text to w either all at once (instant) or in small UTF-8
// rune chunks (dialup) without ever splitting ANSI CSI escape sequences.
func WriteText(w io.Writer, text, mode string, chunkDelay time.Duration) {
	norm, _ := NormalizeOutputMode(mode)
	if norm != OutputDialup || chunkDelay <= 0 {
		_, _ = io.WriteString(w, text)
		return
	}

	const runesPerChunk = 4
	var buf bytes.Buffer
	visible := 0

	flush := func(wait bool) {
		if buf.Len() > 0 {
			_, _ = w.Write(buf.Bytes())
			buf.Reset()
		}
		visible = 0
		if wait {
			time.Sleep(chunkDelay)
		}
	}

	for i := 0; i < len(text); {
		if text[i] == 0x1b {
			if i+1 < len(text) && text[i+1] == '[' {
				j := i + 2
				for j < len(text) && !(text[j] >= 0x40 && text[j] <= 0x7E) {
					j++
				}
				if j < len(text) {
					j++
				}
				buf.WriteString(text[i:j])
				i = j
				continue
			}
			buf.WriteByte(text[i])
			i++
			continue
		}

		r, size := utf8.DecodeRuneInString(text[i:])
		if size <= 0 {
			size = 1
		}
		buf.WriteString(text[i : i+size])
		i += size

		if r == '\r' {
			continue
		}
		if r == '\n' {
			flush(true)
			continue
		}

		visible++
		if visible >= runesPerChunk {
			flush(true)
		}
	}

	flush(false)
}
