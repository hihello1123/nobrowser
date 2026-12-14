package bbs

import (
	"fmt"
	"strings"

	"dialup-bbs/internal/terminal"
	"github.com/mattn/go-runewidth"
)

func (s *sessionState) termSize() (int, int) {
	w, h := 80, 24
	if s.ctx.Window != nil {
		w, h = s.ctx.Window.Get()
	} else {
		if s.ctx.Width > 0 {
			w = s.ctx.Width
		}
		if s.ctx.Height > 0 {
			h = s.ctx.Height
		}
	}
	if w < 36 {
		w = 36
	}
	if h < 12 {
		h = 12
	}
	cw := w - 1
	if cw < 35 {
		cw = 35
	}
	if cw > 140 {
		cw = 140
	}
	return cw, h
}

func (s *sessionState) writelnInstant(line string) {
	s.writef("%s\r\n", line)
}

func (s *sessionState) renderPage(header, body, footer []string, instant bool) {
	s.clearScreen()
	s.renderPageBody(header, body, footer, 0, instant)
}

func (s *sessionState) renderPageBody(header, body, footer []string, preUsedRows int, instant bool) {
	cw, h := s.termSize()
	writeLine := s.writeln
	if instant {
		writeLine = s.writelnInstant
	}

	for _, ln := range header {
		writeLine(ln)
	}
	for _, ln := range body {
		writeLine(ln)
	}

	flashRows := 0
	if s.flashMsg != "" {
		flashRows = 1
	}
	bottomRows := 1 + len(footer) + flashRows + 1 // divider + footer + optional flash + prompt
	usedRows := preUsedRows + len(header) + len(body)
	bottomStartRow := h - bottomRows + 1

	if usedRows < bottomStartRow-1 && bottomStartRow > 1 {
		s.writef("\x1b[%d;1H", bottomStartRow)
	}

	s.writelnInstant(s.theme.Divider(cw))
	for _, ln := range footer {
		s.writelnInstant(ln)
	}
	if s.flashMsg != "" {
		s.writelnInstant("  " + s.flashMsg)
		s.flashMsg = ""
	}
}

func wrapText(text string, maxWidth int) []string {
	if maxWidth < 16 {
		maxWidth = 16
	}
	var out []string
	for _, para := range strings.Split(text, "\n") {
		if para == "" {
			out = append(out, "")
			continue
		}
		var cur strings.Builder
		curW := 0
		for _, r := range para {
			rw := runewidth.RuneWidth(r)
			if rw < 0 {
				rw = 0
			}
			if curW+rw > maxWidth && cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
				curW = 0
			}
			cur.WriteRune(r)
			curW += rw
		}
		out = append(out, cur.String())
	}
	return out
}

func fitVisibleBody(lines []string, maxRows int) []string {
	if maxRows <= 0 || len(lines) <= maxRows {
		return lines
	}
	if maxRows == 1 {
		return []string{lines[0]}
	}
	out := make([]string, 0, maxRows)
	out = append(out, lines[:maxRows-1]...)
	out = append(out, fmt.Sprintf("  ... (화면 높이 초과 %d줄 생략)", len(lines)-(maxRows-1)))
	return out
}

func (s *sessionState) bannerLine(title string, cw int) string {
	return s.theme.Banner(terminal.PadBanner(title, cw))
}
