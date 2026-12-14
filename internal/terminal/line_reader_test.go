package terminal

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

type mockRW struct {
	in  *bytes.Buffer
	out *bytes.Buffer
}

func newMockRW(input string) *mockRW {
	return &mockRW{
		in:  bytes.NewBufferString(input),
		out: &bytes.Buffer{},
	}
}

func (m *mockRW) Read(p []byte) (int, error)  { return m.in.Read(p) }
func (m *mockRW) Write(p []byte) (int, error) { return m.out.Write(p) }

func TestLineReader_KoreanAndBackspace(t *testing.T) {
	// Type "한글" then Backspace (0x7f) then "자\r\n" -> expect "한자"
	rw := newMockRW("한글\x7f자\r\n")
	lr := NewLineReader(rw)

	got, err := lr.ReadLine(">> ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "한자" {
		t.Fatalf("got %q, want %q", got, "한자")
	}

	out := rw.out.String()
	if !strings.Contains(out, "\b\b  \b\b") {
		t.Fatalf("expected 2-column erase sequence in output, got %q", out)
	}
}

func TestLineReader_CRLFAndSecondLine(t *testing.T) {
	rw := newMockRW("hello\r\nworld\r")
	lr := NewLineReader(rw)

	first, err := lr.ReadLine("")
	if err != nil {
		t.Fatalf("first ReadLine error: %v", err)
	}
	second, err := lr.ReadLine("")
	if err != nil {
		t.Fatalf("second ReadLine error: %v", err)
	}
	if first != "hello" || second != "world" {
		t.Fatalf("got (%q, %q), want (\"hello\", \"world\")", first, second)
	}
}

func TestLineReader_SkipsArrowKeys(t *testing.T) {
	// Up arrow CSI sequence ESC [ A should be ignored cleanly.
	rw := newMockRW("\x1b[Adev\r")
	lr := NewLineReader(rw)

	got, err := lr.ReadLine("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "dev" {
		t.Fatalf("got %q, want %q", got, "dev")
	}
}

func TestLineReader_PasswordMasking(t *testing.T) {
	rw := newMockRW("ab\x08c\r")
	lr := NewLineReader(rw)

	got, err := lr.ReadPassword("PW: ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "ac" {
		t.Fatalf("got %q, want %q", got, "ac")
	}
	out := rw.out.String()
	if strings.Contains(out, "ab") || !strings.Contains(out, "**\b \b*") {
		t.Fatalf("unexpected password echo output: %q", out)
	}
}

func TestLineReader_ControlSignals(t *testing.T) {
	rw := newMockRW("abc\x03")
	lr := NewLineReader(rw)
	if _, err := lr.ReadLine(""); !errors.Is(err, ErrInterrupted) {
		t.Fatalf("expected ErrInterrupted, got %v", err)
	}

	rwEOF := newMockRW("\x04")
	lrEOF := NewLineReader(rwEOF)
	if _, err := lrEOF.ReadLine(""); !errors.Is(err, io.EOF) {
		t.Fatalf("expected io.EOF, got %v", err)
	}
}

func TestLineReader_ResizeWhenIdle(t *testing.T) {
	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()

	var out bytes.Buffer
	rw := struct {
		io.Reader
		io.Writer
	}{Reader: pr, Writer: &out}

	resizeCh := make(chan struct{}, 1)
	lr := NewLineReader(rw)
	lr.SetResizeCh(resizeCh)

	resizeCh <- struct{}{}
	if _, err := lr.ReadLine(">> "); !errors.Is(err, ErrResized) {
		t.Fatalf("expected ErrResized when idle, got %v", err)
	}
}

func TestLineReader_SanitizesControlsAndCapsLength(t *testing.T) {
	rw := newMockRW("\x1b]0;evil-title\x07ab\u009bcd\u202eef\r")
	lr := NewLineReader(rw)
	lr.SetMaxLineRunes(5)

	got, err := lr.ReadLine("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "abcde" {
		t.Fatalf("got %q, want %q", got, "abcde")
	}
}
