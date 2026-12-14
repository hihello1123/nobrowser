package bbs

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"dialup-bbs/internal/store"
	"dialup-bbs/internal/terminal"
)

func (s *sessionState) openDirectMessages() (bool, error) {
	if s.isGuest || s.userID <= 0 {
		s.setFlash(s.theme.Error(s.t("common.member_only_dm")))
		return false, nil
	}

	tab := "inbox"
	s.syncRegistry("쪽지함")
	instant := false

	for {
		s.renderDirectMessages(tab, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt(s.t("dm.prompt")))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				instant = true
				continue
			}
			return false, err
		}
		cmd := strings.TrimSpace(raw)
		if cmd == "" {
			continue
		}
		lower := strings.ToLower(cmd)

		if msgID, numErr := strconv.ParseInt(cmd, 10, 64); numErr == nil && msgID > 0 {
			exitNow, err := s.viewDirectMessage(msgID)
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return false, err
			}
			if exitNow {
				return true, nil
			}
			continue
		}

		if strings.HasPrefix(lower, "d ") {
			msgID, numErr := strconv.ParseInt(strings.TrimSpace(cmd[2:]), 10, 64)
			if numErr != nil || msgID <= 0 {
				s.setFlash(s.theme.Error("사용법: d <쪽지번호>"))
				continue
			}
			if err := s.app.Store.DeleteDirectMessage(s.userID, msgID); err != nil {
				s.setFlash(s.theme.Error("[삭제 실패] " + err.Error()))
			} else {
				s.setFlash(s.theme.Success(fmt.Sprintf("#%d 쪽지를 삭제했습니다.", msgID)))
			}
			continue
		}

		if strings.HasPrefix(lower, "send ") || strings.HasPrefix(lower, "msg ") {
			rest := strings.TrimSpace(cmd[strings.IndexByte(cmd, ' ')+1:])
			s.quickSendDM(rest)
			continue
		}

		switch lower {
		case "in", "inbox":
			tab = "inbox"
		case "sent", "out":
			tab = "sent"
		case "w":
			if err := s.composeDirectMessage(""); err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return false, err
			}
		case "l", "r":
			// refresh
		case "b", "t":
			return false, nil
		case "x", "quit", "exit":
			return true, nil
		default:
			s.setFlash(s.theme.Error("명령: <번호>(읽기) w(쓰기) in(받은함) sent(보낸함) d <번호>(삭제) b(나가기)"))
		}
	}
}

func (s *sessionState) renderDirectMessages(tab string, instant bool) {
	cw, h := s.termSize()
	var (
		msgs []store.DirectMessage
		err  error
	)
	tabTitle := s.t("dm.tab_inbox")
	if tab == "sent" {
		tabTitle = s.t("dm.tab_sent")
		msgs, err = s.app.Store.ListSentMessages(s.userID, 20)
	} else {
		msgs, err = s.app.Store.ListInboxMessages(s.userID, 20)
	}
	unread, _ := s.app.Store.CountUnreadMessages(s.userID)

	header := []string{
		s.bannerLine(s.t("dm.title", tabTitle, unread), cw),
		s.theme.Divider(cw),
	}

	var body []string
	if err != nil {
		body = append(body, s.theme.Error("  [오류] 쪽지 조회 실패: "+err.Error()))
	} else if len(msgs) == 0 {
		body = append(body, s.theme.Muted("  표시할 쪽지가 없습니다. 'w' 로 새 쪽지를 보내보세요."))
	} else {
		previewBudget := cw - 36
		if cw < 54 {
			previewBudget = cw - 20
		}
		if previewBudget < 8 {
			previewBudget = 8
		}
		for _, m := range msgs {
			mark := "    "
			if tab != "sent" {
				if m.IsRead {
					mark = s.theme.Muted("[읽음]")
				} else {
					mark = s.theme.Accent("[새글]")
				}
			}
			peer := "@" + m.SenderUsername
			if tab == "sent" {
				peer = "@" + m.RecipientUsername
				mark = s.theme.Muted("[보냄]")
			}
			if cw < 54 {
				body = append(body, fmt.Sprintf("  #%-3d %s %s %s",
					m.ID, mark, terminal.FitWidth(peer, 10), terminal.FitWidth(m.Body, previewBudget)))
				continue
			}
			body = append(body, fmt.Sprintf("  #%-3d %s %-12s %s (%s)",
				m.ID,
				mark,
				terminal.FitWidth(peer, 12),
				terminal.FitWidth(m.Body, previewBudget),
				s.theme.Muted(m.CreatedAt.Format("01-02 15:04")),
			))
		}
	}

	footer := []string{
		s.theme.Muted("  " + terminal.FitWidth("번호(읽기) | w(쓰기) | send <@ID> <내용> | in/sent(전환) | d <번호> | b/t(광장)", cw-2)),
	}
	body = fitVisibleBody(body, h-len(header)-len(footer)-4)
	s.renderPage(header, body, footer, instant)
}

func (s *sessionState) viewDirectMessage(msgID int64) (bool, error) {
	instant := false
	for {
		dm, err := s.app.Store.ReadDirectMessage(s.userID, msgID)
		if err != nil {
			s.setFlash(s.theme.Error("[오류] " + err.Error()))
			return false, nil
		}
		cw, _ := s.termSize()
		header := []string{
			s.bannerLine(fmt.Sprintf("  === 쪽지 #%d ===", dm.ID), cw),
			s.theme.Muted(fmt.Sprintf("  보낸사람: %s (@%s) -> 받는사람: %s (@%s)",
				dm.SenderNick, dm.SenderUsername, dm.RecipientNick, dm.RecipientUsername)),
			s.theme.Muted("  보낸시각: " + dm.CreatedAt.Format("2006-01-02 15:04")),
			s.theme.Divider(cw),
		}
		var body []string
		for _, ln := range wrapText(dm.Body, cw-4) {
			body = append(body, "  "+ln)
		}
		footer := []string{
			s.theme.Muted("  r(답장) | d(삭제) | b(쪽지 목록) | x(종료)"),
		}
		s.renderPage(header, body, footer, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt(fmt.Sprintf("[쪽지 #%d] >> ", dm.ID)))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				instant = true
				continue
			}
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "r":
			target := dm.SenderUsername
			if dm.SenderUserID == s.userID {
				target = dm.RecipientUsername
			}
			if err := s.composeDirectMessage(target); err != nil {
				return false, err
			}
			return false, nil
		case "d":
			if err := s.app.Store.DeleteDirectMessage(s.userID, dm.ID); err != nil {
				s.setFlash(s.theme.Error("[삭제 실패] " + err.Error()))
			} else {
				s.setFlash(s.theme.Success(fmt.Sprintf("#%d 쪽지를 삭제했습니다.", dm.ID)))
			}
			return false, nil
		case "x", "quit", "exit":
			return true, nil
		case "b", "t", "":
			return false, nil
		default:
			s.setFlash(s.theme.Error("r(답장), d(삭제), b(목록) 중 하나를 입력하세요."))
		}
	}
}

func (s *sessionState) composeDirectMessage(prefillTarget string) error {
	target := strings.TrimSpace(prefillTarget)
	if target == "" {
		rawTarget, err := s.lr.ReadLine(s.theme.Prompt(s.t("dm.target_prompt")))
		if err != nil {
			return err
		}
		target = strings.TrimSpace(rawTarget)
		if target == "" {
			s.setFlash(s.theme.Muted("쪽지 작성이 취소되었습니다."))
			return nil
		}
	}
	body, err := s.lr.ReadLine(s.theme.Prompt(s.t("dm.body_prompt", strings.TrimPrefix(target, "@"))))
	if err != nil {
		return err
	}
	if strings.TrimSpace(body) == "" {
		s.setFlash(s.theme.Muted("쪽지 작성이 취소되었습니다."))
		return nil
	}
	s.sendDM(target, body)
	return nil
}

func (s *sessionState) quickSendDM(arg string) {
	if s.isGuest || s.userID <= 0 {
		s.setFlash(s.theme.Error("[안내] 1:1 쪽지는 회원 로그인 후 이용할 수 있습니다."))
		return
	}
	parts := strings.SplitN(strings.TrimSpace(arg), " ", 2)
	if len(parts) < 2 || strings.TrimSpace(parts[1]) == "" {
		s.setFlash(s.theme.Error("사용법: msg <@회원ID> <내용> (또는 dm 입력해 쪽지함 열기)"))
		return
	}
	s.sendDM(parts[0], parts[1])
}

func (s *sessionState) sendDM(recipient, body string) {
	if s.app.Limiter != nil {
		if ok, wait := s.app.Limiter.Allow(s.ctx.IPHash, "comment"); !ok {
			s.setFlash(s.theme.Error(fmt.Sprintf("[도배 방지] 잠시 후 다시 보내세요 (%d초 대기).", int(wait.Seconds())+1)))
			return
		}
	}
	dm, err := s.app.Store.SendDirectMessage(s.userID, recipient, body)
	if err != nil {
		s.setFlash(s.theme.Error("[전송 실패] " + err.Error()))
		return
	}
	s.recordAudit("dm_send", "dm", dm.ID)
	s.setFlash(s.theme.Success(s.t("dm.sent_ok", dm.RecipientUsername, dm.ID)))
}
