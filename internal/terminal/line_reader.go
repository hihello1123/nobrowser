package terminal

import (
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

// ErrInterrupted is returned when the user sends Ctrl+C.
var ErrInterrupted = errors.New("interrupted")

// ErrResized is returned when the terminal is resized while idle at a prompt.
var ErrResized = errors.New("terminal resized")

// DefaultMaxLineRunes caps single-line interactive input length against DoS payloads.
const DefaultMaxLineRunes = 512

type byteRead struct {
	b   byte
	err error
}

// LineReader reads UTF-8 lines over a raw SSH PTY stream with 2-column
// backspace handling for CJK/Korean characters.
type LineReader struct {
	rw                    io.ReadWriter
	lastCR                bool
	resizeCh              <-chan struct{}
	readCh                chan byteRead
	suppressSubmitNewline bool
	maxRunes              int
}

// NewLineReader creates a LineReader wrapping rw.
func NewLineReader(rw io.ReadWriter) *LineReader {
	return &LineReader{
		rw:       rw,
		maxRunes: DefaultMaxLineRunes,
	}
}

// SetMaxLineRunes overrides the maximum accepted runes per single ReadLine call.
func (lr *LineReader) SetMaxLineRunes(n int) {
	if n > 0 {
		lr.maxRunes = n
	}
}

// SetResizeCh attaches a terminal resize notification channel to the reader.
func (lr *LineReader) SetResizeCh(ch <-chan struct{}) {
	lr.resizeCh = ch
}

// SetSuppressSubmitNewline controls whether Enter emits "\r\x1b[2K" (for
// bottom-pinned input bars) instead of "\r\n".
func (lr *LineReader) SetSuppressSubmitNewline(suppress bool) {
	lr.suppressSubmitNewline = suppress
}

// ReadLine displays prompt and reads a line until Enter.
func (lr *LineReader) ReadLine(prompt string) (string, error) {
	return lr.read(prompt, false, true)
}

// ReadPassword displays prompt, masks typed characters with '*', and reads a line.
func (lr *LineReader) ReadPassword(prompt string) (string, error) {
	return lr.read(prompt, true, false)
}

func (lr *LineReader) read(prompt string, masked, allowResize bool) (string, error) {
	if prompt != "" {
		if _, err := io.WriteString(lr.rw, prompt); err != nil {
			return "", err
		}
	}

	maxLen := lr.maxRunes
	if maxLen <= 0 {
		maxLen = DefaultMaxLineRunes
	}

	var runes []rune
	var pending []byte

	for {
		idle := allowResize && len(runes) == 0 && len(pending) == 0
		b, resized, err := lr.nextByte(idle)
		if resized {
			return "", ErrResized
		}
		if err != nil {
			return "", err
		}

		// Avoid treating the LF part of CRLF as a second empty line.
		if lr.lastCR && b == '\n' {
			lr.lastCR = false
			continue
		}
		lr.lastCR = false

		// Complete any in-progress multi-byte UTF-8 sequence before interpreting control bytes.
		if len(pending) > 0 {
			pending = append(pending, b)
			if utf8.FullRune(pending) {
				r, _ := utf8.DecodeRune(pending)
				pending = pending[:0]
				if IsSafeInputRune(r) && len(runes) < maxLen {
					runes = append(runes, r)
					lr.echoRune(r, masked)
				}
			} else if len(pending) >= utf8.UTFMax {
				pending = pending[:0]
			}
			continue
		}

		switch {
		case b == '\r' || b == '\n':
			if b == '\r' {
				lr.lastCR = true
			}
			if lr.suppressSubmitNewline {
				_, _ = io.WriteString(lr.rw, "\r\x1b[2K")
			} else {
				_, _ = io.WriteString(lr.rw, "\r\n")
			}
			return string(runes), nil

		case b == 0x03: // Ctrl+C
			_, _ = io.WriteString(lr.rw, "^C\r\n")
			return "", ErrInterrupted

		case b == 0x04: // Ctrl+D
			if len(runes) == 0 {
				return "", io.EOF
			}

		case b == 0x7f || b == 0x08: // DEL / Backspace
			if len(runes) > 0 {
				last := runes[len(runes)-1]
				runes = runes[:len(runes)-1]
				lr.eraseRune(last, masked)
			}

		case b == 0x1b: // ESC sequence (arrow/function keys)
			if err := lr.skipEscape(); err != nil {
				return "", err
			}

		case b < 0x20: // Ignore other control characters
			continue

		case b < 0x80: // Single-byte ASCII
			if len(runes) < maxLen {
				r := rune(b)
				runes = append(runes, r)
				lr.echoRune(r, masked)
			}

		default: // Start of UTF-8 multi-byte rune
			pending = append(pending[:0], b)
		}
	}
}

func (lr *LineReader) ensureReader() {
	if lr.readCh != nil {
		return
	}
	ch := make(chan byteRead, 64)
	lr.readCh = ch
	go func() {
		defer close(ch)
		var buf [1]byte
		for {
			n, err := lr.rw.Read(buf[:])
			if n == 1 {
				ch <- byteRead{b: buf[0]}
			}
			if err != nil {
				ch <- byteRead{err: err}
				return
			}
		}
	}()
}

func (lr *LineReader) nextByte(allowResize bool) (byte, bool, error) {
	if lr.resizeCh == nil {
		b, err := lr.readByte()
		return b, false, err
	}
	lr.ensureReader()
	for {
		select {
		case res, ok := <-lr.readCh:
			if !ok {
				return 0, false, io.EOF
			}
			return res.b, false, res.err
		case <-lr.resizeCh:
			if allowResize {
				return 0, true, nil
			}
		}
	}
}

func (lr *LineReader) readByte() (byte, error) {
	var buf [1]byte
	for {
		n, err := lr.rw.Read(buf[:])
		if n == 1 {
			return buf[0], nil
		}
		if err != nil {
			return 0, err
		}
	}
}

func (lr *LineReader) echoRune(r rune, masked bool) {
	if masked {
		_, _ = io.WriteString(lr.rw, "*")
		return
	}
	_, _ = io.WriteString(lr.rw, string(r))
}

func (lr *LineReader) eraseRune(r rune, masked bool) {
	if masked {
		_, _ = io.WriteString(lr.rw, "\b \b")
		return
	}
	w := runewidth.RuneWidth(r)
	if w < 1 {
		w = 1
	}
	seq := strings.Repeat("\b", w) + strings.Repeat(" ", w) + strings.Repeat("\b", w)
	_, _ = io.WriteString(lr.rw, seq)
}

func (lr *LineReader) skipEscape() error {
	next, _, err := lr.nextByte(false)
	if err != nil {
		return err
	}
	switch next {
	case '[': // CSI: ESC [ ... <0x40..0x7E>
		for i := 0; i < 32; i++ {
			c, _, err := lr.nextByte(false)
			if err != nil {
				return err
			}
			if c >= 0x40 && c <= 0x7E {
				return nil
			}
		}
		return nil
	case ']': // OSC: ESC ] ... BEL or ESC \
		prevESC := false
		for i := 0; i < 128; i++ {
			c, _, err := lr.nextByte(false)
			if err != nil {
				return err
			}
			if c == 0x07 || (prevESC && c == '\\') {
				return nil
			}
			prevESC = c == 0x1b
		}
		return nil
	case 'O': // SS3: ESC O <1 byte>
		_, _, err := lr.nextByte(false)
		return err
	default:
		return nil
	}
}
