package bbs

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"dialup-bbs/internal/terminal"
)

func (s *sessionState) manageDevices() error {
	instant := false
	for {
		devices, err := s.app.Store.ListUserDevices(s.userID)
		cw, h := s.termSize()
		header := []string{
			s.bannerLine("  === 내 기기(PC) 관리 (계정 1 : N PC 연동) ===", cw),
			s.theme.Muted("  * 등록된 PC에서는 SSH 접속 시 비밀번호 없이 자동 로그인됩니다."),
			s.theme.Divider(cw),
		}
		var body []string
		if err != nil {
			body = append(body, s.theme.Error("  목록 조회 실패: "+err.Error()))
		} else if len(devices) == 0 {
			body = append(body, s.theme.Muted("  등록된 PC가 없습니다. ('bind' 로 현재 PC를 등록할 수 있습니다)"))
		} else {
			for _, d := range devices {
				fpShort := terminal.FitWidth(d.PubKeyFP, 22)
				curTag := ""
				if s.ctx.PubKeyFP != "" && d.PubKeyFP == s.ctx.PubKeyFP {
					curTag = " " + s.theme.Success("[현재 PC]")
				}
				body = append(body, fmt.Sprintf("  [%d] %s (%s)  최근: %s%s",
					d.ID, terminal.PadRight(d.Label, 12), fpShort, d.LastUsedAt.Format("01-02 15:04"), curTag))
			}
		}
		body = fitVisibleBody(body, h-7)
		footer := []string{
			s.theme.Muted("  " + terminal.FitWidth("code(연동코드 발급) | bind [이름](현재PC 등록) | del <번호>(해제) | b(뒤로)", cw-2)),
		}
		s.renderPage(header, body, footer, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt("기기관리 >> "))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				instant = true
				continue
			}
			return err
		}
		cmd := strings.TrimSpace(raw)
		lower := strings.ToLower(cmd)

		if lower == "b" || lower == "t" || lower == "" {
			return nil
		}
		if lower == "code" {
			code, exp, err := s.app.Store.CreateDeviceLinkCode(s.userID, 5*time.Minute)
			if err != nil {
				s.setFlash(s.theme.Error("[발급 실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("연동 코드: %s (만료 %s) → 새 PC에서 'link %s' 입력",
				code, exp.Format("15:04"), code)))
			continue
		}
		if lower == "bind" || strings.HasPrefix(lower, "bind ") {
			if s.ctx.PubKeyFP == "" {
				s.setFlash(s.theme.Error("[안내] 현재 접속에서 SSH 공개키가 감지되지 않았습니다. (로컬에서 ssh-keygen -t ed25519)"))
				continue
			}
			label := "내 PC"
			if len(cmd) > 5 {
				if trimmed := strings.TrimSpace(cmd[5:]); trimmed != "" {
					label = trimmed
				}
			}
			dev, err := s.app.Store.BindDevice(s.userID, s.ctx.PubKeyFP, label)
			if err != nil {
				s.setFlash(s.theme.Error("[등록 실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("현재 PC가 '%s' (#%d)로 계정에 등록되었습니다.", dev.Label, dev.ID)))
			continue
		}
		if strings.HasPrefix(lower, "del ") {
			did, err := strconv.ParseInt(strings.TrimSpace(cmd[4:]), 10, 64)
			if err != nil || did <= 0 {
				s.setFlash(s.theme.Error("사용법: del <기기번호>"))
				continue
			}
			if err := s.app.Store.UnbindDevice(s.userID, did); err != nil {
				s.setFlash(s.theme.Error("[해제 실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("기기 #%d 연결이 해제되었습니다.", did)))
			continue
		}

		s.setFlash(s.theme.Error("code | bind [이름] | del <번호> | b 중 하나를 입력하세요."))
	}
}
