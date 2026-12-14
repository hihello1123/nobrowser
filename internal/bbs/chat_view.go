package bbs

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"dialup-bbs/internal/chat"
	"dialup-bbs/internal/terminal"
)

func (s *sessionState) renderChatChrome(title string) {
	cw, h := s.termSize()
	if h < 10 {
		s.writef("%s%s\r\n%s\r\n",
			s.theme.Clear(),
			s.bannerLine("  "+title, cw),
			s.theme.Divider(cw),
		)
		return
	}

	header := s.bannerLine("  "+title, cw)
	sub := s.theme.Muted("  " + terminal.FitWidth("명령: /who /rooms /join <방|코드|@ID> /mkroom /invite <@ID> /leave", cw-2))
	topDiv := s.theme.Divider(cw)
	botDiv := s.theme.Divider(cw)
	guide := s.theme.Muted("  " + terminal.FitWidth(fmt.Sprintf("메시지 입력 후 Enter | /leave(나가기) | /help(도움말) | %d cols", cw+1), cw-2))

	s.writef("\x1b[r\x1b[2J\x1b[H%s\r\n%s\r\n%s\x1b[%d;1H%s\r\n%s\x1b[4;%dr\x1b[%d;1H",
		header, sub, topDiv, h-2, botDiv, guide, h-3, h,
	)
}

func (s *sessionState) chatPrint(line string) {
	_, h := s.termSize()
	if h < 10 {
		s.writelnInstant(line)
		return
	}
	s.writef("\x1b[s\x1b[%d;1H\r\n%s\x1b[u", h-3, line)
}

func (s *sessionState) readChatInput(styledPrompt string, masked bool) (string, error) {
	_, h := s.termSize()
	if h >= 10 {
		s.writef("\x1b[%d;1H\x1b[2K", h)
	}
	if masked {
		return s.lr.ReadPassword(styledPrompt)
	}
	return s.lr.ReadLine(styledPrompt)
}

func (s *sessionState) runChatRoom(initialRoom, title string) (bool, error) {
	if s.app.Hub == nil {
		s.setFlash(s.theme.Error("[오류] 대화방 서버가 활성화되지 않았습니다."))
		return false, nil
	}

	client := &chat.Client{
		SessionID: s.ctx.SessionID,
		Nickname:  s.nickname,
		Username:  s.username,
		IsGuest:   s.isGuest,
		IPHash:    s.ctx.IPHash,
		Room:      initialRoom,
		Send:      make(chan chat.Message, 32),
	}

	var currentRoom atomic.Value
	currentRoom.Store(initialRoom)
	var currentTitle atomic.Value
	currentTitle.Store(title)

	getPrompt := func() string {
		r, _ := currentRoom.Load().(string)
		return s.theme.Prompt(s.t("chat.prompt", displayRoomName(r)))
	}

	s.lr.SetSuppressSubmitNewline(true)
	s.syncRegistry(chatLocationLabel(initialRoom))
	s.renderChatChrome(title)

	stopWriter := make(chan struct{})
	var writerWG sync.WaitGroup
	writerWG.Add(1)
	go func() {
		defer writerWG.Done()
		for {
			select {
			case <-stopWriter:
				return
			case msg := <-client.Send:
				cw, _ := s.termSize()
				ts := msg.Timestamp.Format("15:04")
				if msg.System {
					line := s.theme.Muted(terminal.FitWidth(fmt.Sprintf("[%s] * %s", ts, msg.Body), cw))
					s.chatPrint(line)
				} else {
					prefix := fmt.Sprintf("[%s] %s: ", ts, msg.SenderNick)
					wrapped := wrapText(msg.Body, cw-len([]rune(prefix))-4)
					for idx, part := range wrapped {
						if idx == 0 {
							s.chatPrint(fmt.Sprintf("%s %s: %s",
								s.theme.Muted("["+ts+"]"),
								s.theme.Accent(msg.SenderNick),
								part,
							))
						} else {
							s.chatPrint("        " + part)
						}
					}
				}
			}
		}
	}()

	s.app.Hub.Join(client)
	if strings.HasPrefix(initialRoom, "priv:") {
		code := strings.TrimPrefix(initialRoom, "priv:")
		s.chatPrint(s.theme.Accent(fmt.Sprintf("[비밀방 초대코드: %s] 상대에게 'room %s' 또는 '/join %s' 를 전달하세요.", code, code, code)))
	}
	defer func() {
		s.app.Hub.Leave(client)
		close(stopWriter)
		writerWG.Wait()
		s.lr.SetSuppressSubmitNewline(false)
		s.writef("\x1b[r")
	}()

	switchRoomTo := func(targetRoom, newTitle string) {
		currentRoom.Store(targetRoom)
		currentTitle.Store(newTitle)
		s.renderChatChrome(newTitle)
		s.app.Hub.SwitchRoom(client, targetRoom)
		s.syncRegistry(chatLocationLabel(targetRoom))
	}

	for {
		raw, err := s.readChatInput(getPrompt(), false)
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				curTitle, _ := currentTitle.Load().(string)
				s.renderChatChrome(curTitle)
				continue
			}
			return false, err
		}
		text := strings.TrimSpace(raw)
		if text == "" {
			continue
		}

		if strings.HasPrefix(text, "/") {
			parts := strings.Fields(text)
			cmd := strings.ToLower(parts[0])
			arg := ""
			if len(parts) > 1 {
				arg = strings.TrimSpace(strings.TrimPrefix(text, parts[0]))
			}

			switch cmd {
			case "/leave", "/q", "/back":
				return false, nil

			case "/exit", "/x":
				return true, nil

			case "/who":
				r, _ := currentRoom.Load().(string)
				who := s.app.Hub.Who(r)
				s.chatPrint(s.theme.Header(fmt.Sprintf("--- %s 접속자 (%d명) ---", displayRoomName(r), len(who))))
				for i, m := range who {
					tag := "guest"
					if !m.IsGuest && m.Username != "" {
						tag = "@" + m.Username
					}
					s.chatPrint(fmt.Sprintf("  %d. %s (%s)", i+1, m.Nickname, tag))
				}

			case "/rooms":
				rooms := s.app.Hub.Rooms()
				s.chatPrint(s.theme.Header("--- 활성 공개 대화방 목록 ---"))
				if len(rooms) == 0 {
					s.chatPrint(s.theme.Muted("  활성 공개 대화방이 없습니다."))
				}
				for _, rm := range rooms {
					s.chatPrint(fmt.Sprintf("  - %-16s (%d명)", displayRoomName(rm.Room), rm.Count))
				}

			case "/mkroom":
				pw, err := s.readChatInput(s.theme.Prompt("비밀방 비밀번호 (Enter=비밀번호 없음) >> "), true)
				if err != nil {
					if errors.Is(err, terminal.ErrResized) {
						curTitle, _ := currentTitle.Load().(string)
						s.renderChatChrome(curTitle)
						continue
					}
					return false, err
				}
				pr, err := s.app.Hub.CreatePrivateRoom(arg, pw, s.nickname)
				if err != nil {
					s.chatPrint(s.theme.Error("[비밀방 개설 실패] " + err.Error()))
					continue
				}
				targetRoom := chat.PrivateRoomKey(pr.Code)
				switchRoomTo(targetRoom, fmt.Sprintf("비밀방: %s [%s]", pr.Title, pr.Code))
				s.chatPrint(s.theme.Success(fmt.Sprintf("비밀방 '%s' 개설! 초대코드: %s", pr.Title, pr.Code)))

			case "/invite":
				if s.isGuest || s.userID <= 0 {
					s.chatPrint(s.theme.Error("[안내] 회원 초대는 회원 로그인 후 이용할 수 있습니다."))
					continue
				}
				r, _ := currentRoom.Load().(string)
				if !strings.HasPrefix(r, "priv:") {
					s.chatPrint(s.theme.Error("[안내] 비밀방 내부에서만 /invite <@회원ID> 를 사용할 수 있습니다."))
					continue
				}
				if arg == "" {
					s.chatPrint(s.theme.Error("사용법: /invite <@회원ID>"))
					continue
				}
				if s.app.Limiter != nil {
					if ok, wait := s.app.Limiter.Allow(s.ctx.IPHash, "comment"); !ok {
						s.chatPrint(s.theme.Error(fmt.Sprintf("[도배 방지] 잠시 후 다시 초대하세요 (%d초 대기).", int(wait.Seconds())+1)))
						continue
					}
				}
				code := strings.TrimPrefix(r, "priv:")
				dm, err := s.app.Store.SendDirectMessage(
					s.userID,
					arg,
					fmt.Sprintf("[비밀방 초대] 'room %s' 또는 대화방에서 '/join %s' 로 입장하세요!", code, code),
				)
				if err != nil {
					s.chatPrint(s.theme.Error("[초대 실패] " + err.Error()))
					continue
				}
				s.chatPrint(s.theme.Success(fmt.Sprintf("@%s 님에게 초대 쪽지(코드: %s)를 보냈습니다.", dm.RecipientUsername, code)))

			case "/join":
				targetRoom, roomLabel, ok, err := s.resolveChatRoomInteractive(arg)
				if err != nil {
					if errors.Is(err, terminal.ErrResized) {
						curTitle, _ := currentTitle.Load().(string)
						s.renderChatChrome(curTitle)
						continue
					}
					return false, err
				}
				if !ok {
					continue
				}
				newTitle := roomLabel
				if !strings.HasPrefix(targetRoom, "priv:") && !strings.HasPrefix(targetRoom, "dm:") {
					newTitle = roomLabel + " 대화방"
				}
				switchRoomTo(targetRoom, newTitle)
				s.chatPrint(s.theme.Success(fmt.Sprintf("'%s' 방으로 이동했습니다.", roomLabel)))

			case "/report":
				if arg == "" {
					s.chatPrint(s.theme.Error("사용법: /report <닉네임 또는 ID>"))
					continue
				}
				r, _ := currentRoom.Load().(string)
				target := s.app.Hub.FindInRoom(r, arg)
				if target == nil {
					s.chatPrint(s.theme.Error(fmt.Sprintf("현재 방에서 '%s' 님을 찾을 수 없습니다.", arg)))
					continue
				}
				reason, err := s.readChatInput(s.theme.Prompt("신고 사유 >> "), false)
				if err != nil {
					if errors.Is(err, terminal.ErrResized) {
						curTitle, _ := currentTitle.Load().(string)
						s.renderChatChrome(curTitle)
						continue
					}
					return false, err
				}
				msg, isErr := s.reportTarget("chat", 0, target.IPHash, reason)
				if isErr {
					s.chatPrint(s.theme.Error(msg))
				} else {
					s.chatPrint(s.theme.Success(msg))
				}

			case "/help", "/?":
				s.chatPrint(s.theme.Muted("명령: /who | /rooms | /join <plaza|채널|코드|@ID> | /mkroom [제목] | /invite <@ID> | /leave | /exit"))

			default:
				s.chatPrint(s.theme.Error("알 수 없는 대화방 명령입니다. (/help 로 확인)"))
			}
			continue
		}

		if s.app.Limiter != nil {
			if ok, wait := s.app.Limiter.Allow(s.ctx.IPHash, "chat"); !ok {
				s.chatPrint(s.theme.Error(fmt.Sprintf("[도배 방지] 잠시 후 입력하세요 (%d초 대기).", int(wait.Seconds())+1)))
				continue
			}
		}

		r, _ := currentRoom.Load().(string)
		if reason := s.validateContent("chat", text, !chat.IsPrivateRoomKey(r)); reason != "" {
			s.chatPrint(s.theme.Error(reason))
			continue
		}

		s.recordAudit("chat_msg", "chat", 0)
		s.app.Hub.Broadcast(chat.Message{
			Room:         r,
			SenderNick:   s.nickname,
			SenderID:     s.username,
			SenderIPHash: s.ctx.IPHash,
			Body:         text,
		})
	}
}

func (s *sessionState) resolveChatRoomInteractive(input string) (string, string, bool, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		s.chatPrint(s.theme.Error("사용법: /join <plaza | 채널ID | 비밀방코드 | @회원ID>"))
		return "", "", false, nil
	}
	lower := strings.ToLower(trimmed)
	if lower == "plaza" || lower == "광장" {
		return "plaza", "전체 광장", true, nil
	}
	if strings.HasPrefix(trimmed, "@") {
		roomKey, label, errMsg := s.resolveDirectChatTarget(trimmed)
		if errMsg != "" {
			s.chatPrint(s.theme.Error(errMsg))
			return "", "", false, nil
		}
		return roomKey, label, true, nil
	}
	if pr, exists := s.app.Hub.GetPrivateRoom(trimmed); exists {
		pw := ""
		if pr.HasPassword {
			var err error
			pw, err = s.readChatInput(s.theme.Prompt("비밀방 비밀번호 >> "), true)
			if err != nil {
				return "", "", false, err
			}
		}
		verified, err := s.app.Hub.VerifyPrivateRoom(pr.Code, pw)
		if err != nil {
			s.chatPrint(s.theme.Error("[입장 실패] " + err.Error()))
			return "", "", false, nil
		}
		return chat.PrivateRoomKey(verified.Code), s.t("chat.secret_title", verified.Title, verified.Code), true, nil
	}

	slug := strings.ToLower(strings.TrimPrefix(trimmed, "ch:"))
	ch, err := s.app.Store.GetChannelBySlug(slug)
	if err != nil {
		s.chatPrint(s.theme.Error(fmt.Sprintf("[오류] '/%s' 채널 또는 비밀방을 찾을 수 없습니다.", trimmed)))
		return "", "", false, nil
	}
	if banned, ban, err := s.app.Store.IsChannelBanned(ch.ID, s.userIDPtr(), s.ctx.IPHash); err == nil && banned && ban != nil {
		s.chatPrint(s.theme.Error(fmt.Sprintf("[출입 제한] '/%s' 채널에서 차단되었습니다: %s", ch.Slug, ban.Reason)))
		return "", "", false, nil
	}
	return "ch:" + ch.Slug, "#" + ch.Slug, true, nil
}

func (s *sessionState) resolveDirectChatTarget(rawTarget string) (string, string, string) {
	if s.isGuest || s.userID <= 0 {
		return "", "", "[안내] 1:1 실시간 대화방은 회원 로그인 후 이용할 수 있습니다."
	}
	uname := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(rawTarget)), "@")
	if uname == "" || uname == "system" {
		return "", "", "[오류] 대화할 회원 ID를 입력하세요. (예: @alice)"
	}
	target, err := s.app.Store.GetUserByUsername(uname)
	if err != nil {
		return "", "", fmt.Sprintf("[오류] @%s 회원을 찾을 수 없습니다.", uname)
	}
	if target.ID == s.userID {
		return "", "", "[오류] 자기 자신과는 1:1 대화방을 열 수 없습니다."
	}
	roomKey := chat.DirectRoomKey(s.userID, target.ID)
	if s.app.Hub != nil && len(s.app.Hub.Who(roomKey)) == 0 {
		_, _ = s.app.Store.SendDirectMessage(
			s.userID,
			target.Username,
			fmt.Sprintf("[1:1 실시간 대화방 초대] 광장에서 'chat @%s' 또는 대화방에서 '/join @%s' 로 입장하세요!", s.username, s.username),
		)
	}
	return roomKey, s.t("chat.dm_title", s.username, target.Username), ""
}

func (s *sessionState) openPrivateRoomCommand(arg string) (bool, error) {
	if s.app.Hub == nil {
		s.setFlash(s.theme.Error("[오류] 대화방 서버가 활성화되지 않았습니다."))
		return false, nil
	}
	trimmed := strings.TrimSpace(arg)
	if trimmed == "" {
		choice, err := s.lr.ReadLine(s.theme.Prompt(s.t("chat.secret_code_prompt")))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				return false, nil
			}
			return false, err
		}
		trimmed = strings.TrimSpace(choice)
	}
	if trimmed == "" || strings.EqualFold(trimmed, "new") {
		return s.createAndEnterPrivateRoom("")
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "new ") {
		return s.createAndEnterPrivateRoom(strings.TrimSpace(trimmed[4:]))
	}
	return s.joinPrivateRoomByCode(trimmed)
}

func (s *sessionState) createAndEnterPrivateRoom(prefillTitle string) (bool, error) {
	title := strings.TrimSpace(prefillTitle)
	if title == "" {
		rawTitle, err := s.lr.ReadLine(s.theme.Prompt(s.t("chat.secret_name_prompt")))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				return false, nil
			}
			return false, err
		}
		title = strings.TrimSpace(rawTitle)
	}
	pw, err := s.lr.ReadPassword(s.theme.Prompt(s.t("chat.secret_pw_set_prompt")))
	if err != nil {
		if errors.Is(err, terminal.ErrResized) {
			return false, nil
		}
		return false, err
	}
	pr, err := s.app.Hub.CreatePrivateRoom(title, pw, s.nickname)
	if err != nil {
		s.setFlash(s.theme.Error("[비밀방 개설 실패] " + err.Error()))
		return false, nil
	}
	return s.runChatRoom(chat.PrivateRoomKey(pr.Code), s.t("chat.secret_title", pr.Title, pr.Code))
}

func (s *sessionState) joinPrivateRoomByCode(code string) (bool, error) {
	pr, ok := s.app.Hub.GetPrivateRoom(code)
	if !ok {
		s.setFlash(s.theme.Error("[입장 실패] " + chat.ErrRoomNotFound.Error()))
		return false, nil
	}
	pw := ""
	if pr.HasPassword {
		var err error
		pw, err = s.lr.ReadPassword(s.theme.Prompt(s.t("chat.secret_pw_prompt")))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				return false, nil
			}
			return false, err
		}
	}
	verified, err := s.app.Hub.VerifyPrivateRoom(pr.Code, pw)
	if err != nil {
		s.setFlash(s.theme.Error("[입장 실패] " + err.Error()))
		return false, nil
	}
	return s.runChatRoom(chat.PrivateRoomKey(verified.Code), s.t("chat.secret_title", verified.Title, verified.Code))
}

func (s *sessionState) openDirectChatCommand(target string) (bool, error) {
	roomKey, label, errMsg := s.resolveDirectChatTarget(target)
	if errMsg != "" {
		s.setFlash(s.theme.Error(errMsg))
		return false, nil
	}
	return s.runChatRoom(roomKey, label)
}

func chatLocationLabel(room string) string {
	if chat.IsPrivateRoomKey(room) {
		return "비밀 대화방"
	}
	return "대화방:" + displayRoomName(room)
}

func displayRoomName(room string) string {
	if room == "plaza" {
		return "전체광장"
	}
	if strings.HasPrefix(room, "ch:") {
		return "#" + strings.TrimPrefix(room, "ch:")
	}
	if strings.HasPrefix(room, "priv:") {
		return "비밀방"
	}
	if strings.HasPrefix(room, "dm:") {
		return "1:1대화"
	}
	return room
}
