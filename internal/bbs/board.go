package bbs

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"dialup-bbs/internal/store"
	"dialup-bbs/internal/terminal"
)

const postsPerPage = 10

func (s *sessionState) enterChannel(slug string) (bool, error) {
	ch, err := s.app.Store.GetChannelBySlug(slug)
	if err != nil {
		s.setFlash(s.theme.Error(fmt.Sprintf("[오류] '/%s' 채널을 찾을 수 없습니다.", strings.TrimSpace(slug))))
		return false, nil
	}

	if banned, ban, err := s.app.Store.IsChannelBanned(ch.ID, s.userIDPtr(), s.ctx.IPHash); err == nil && banned && ban != nil {
		rem := time.Until(ban.BannedUntil).Truncate(time.Minute)
		if rem < time.Minute {
			rem = time.Minute
		}
		s.setFlash(s.theme.Error(fmt.Sprintf("[출입 제한] '/%s' 채널에서 차단되었습니다. 사유: %s (남은 시간: 약 %s)",
			ch.Slug, ban.Reason, rem)))
		return false, nil
	}

	role, _ := s.app.Store.GetChannelRole(ch.ID, s.userID)
	canModerate := func() bool {
		return role == "owner" || role == "manager" || s.isAdmin()
	}
	page := 1
	showingHelp := false

	s.syncRegistry("#" + ch.Slug)
	s.renderChannelBoard(&ch, role, page, false)

	for {
		raw, err := s.lr.ReadLine(s.theme.Prompt(s.t("channel.board_prompt", ch.Slug)))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				if showingHelp {
					s.showChannelHelp(role, true)
				} else {
					s.renderChannelBoard(&ch, role, page, true)
				}
				continue
			}
			return false, err
		}
		cmd := strings.TrimSpace(raw)
		if cmd == "" {
			continue
		}
		showingHelp = false
		lower := strings.ToLower(cmd)

		if strings.HasPrefix(lower, "go ") {
			nextSlug := strings.TrimSpace(cmd[3:])
			nextCh, err := s.app.Store.GetChannelBySlug(nextSlug)
			if err != nil {
				s.setFlash(s.theme.Error(fmt.Sprintf("[오류] '/%s' 채널을 찾을 수 없습니다.", nextSlug)))
				s.renderChannelBoard(&ch, role, page, false)
				continue
			}
			if banned, ban, err := s.app.Store.IsChannelBanned(nextCh.ID, s.userIDPtr(), s.ctx.IPHash); err == nil && banned && ban != nil {
				s.setFlash(s.theme.Error(fmt.Sprintf("[출입 제한] '/%s' 채널에서 차단 상태입니다 (%s).", nextCh.Slug, ban.Reason)))
				s.renderChannelBoard(&ch, role, page, false)
				continue
			}
			ch = nextCh
			role, _ = s.app.Store.GetChannelRole(ch.ID, s.userID)
			page = 1
			s.syncRegistry("#" + ch.Slug)
			s.renderChannelBoard(&ch, role, page, false)
			continue
		}

		// Numeric post ID opens post detail view.
		if postID, numErr := strconv.ParseInt(cmd, 10, 64); numErr == nil && postID > 0 {
			exitNow, err := s.viewPost(&ch, role, postID)
			if err != nil {
				return false, err
			}
			if exitNow {
				return true, nil
			}
			s.renderChannelBoard(&ch, role, page, false)
			continue
		}

		if strings.HasPrefix(lower, "/del ") {
			if !canModerate() {
				s.setFlash(s.theme.Error("[권한 없음] 주딱/파딱/운영자만 게시글을 삭제할 수 있습니다."))
				s.renderChannelBoard(&ch, role, page, false)
				continue
			}
			pid, err := strconv.ParseInt(strings.TrimSpace(cmd[5:]), 10, 64)
			if err != nil || pid <= 0 {
				s.setFlash(s.theme.Error("사용법: /del <글번호>"))
				s.renderChannelBoard(&ch, role, page, false)
				continue
			}
			if err := s.app.Store.SoftDeletePost(ch.ID, pid); err != nil {
				s.setFlash(s.theme.Error("[삭제 실패] " + err.Error()))
				s.renderChannelBoard(&ch, role, page, false)
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("#%d 게시글이 삭제되었습니다.", pid)))
			s.renderChannelBoard(&ch, role, page, false)
			continue
		}

		if strings.HasPrefix(lower, "/blind ") {
			if !s.isAdmin() {
				s.setFlash(s.theme.Error("[권한 없음] 임시조치(블라인드)는 서버 운영자만 실행할 수 있습니다."))
				s.renderChannelBoard(&ch, role, page, false)
				continue
			}
			pid, err := strconv.ParseInt(strings.TrimSpace(cmd[7:]), 10, 64)
			if err != nil || pid <= 0 {
				s.setFlash(s.theme.Error("사용법: /blind <글번호>"))
				s.renderChannelBoard(&ch, role, page, false)
				continue
			}
			reason, err := s.lr.ReadLine(s.theme.Prompt("임시조치 사유 >> "))
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					s.renderChannelBoard(&ch, role, page, true)
					continue
				}
				return false, err
			}
			if err := s.app.Store.BlindPost(pid, reason, 30); err != nil {
				s.setFlash(s.theme.Error("[임시조치 실패] " + err.Error()))
			} else {
				s.setFlash(s.theme.Success(fmt.Sprintf("#%d 게시글을 30일간 임시조치했습니다.", pid)))
			}
			s.renderChannelBoard(&ch, role, page, false)
			continue
		}

		if strings.HasPrefix(lower, "/unblind ") {
			if !s.isAdmin() {
				s.setFlash(s.theme.Error("[권한 없음] 임시조치 해제는 서버 운영자만 실행할 수 있습니다."))
				s.renderChannelBoard(&ch, role, page, false)
				continue
			}
			pid, err := strconv.ParseInt(strings.TrimSpace(cmd[9:]), 10, 64)
			if err != nil || pid <= 0 {
				s.setFlash(s.theme.Error("사용법: /unblind <글번호>"))
				s.renderChannelBoard(&ch, role, page, false)
				continue
			}
			if err := s.app.Store.UnblindPost(pid); err != nil {
				s.setFlash(s.theme.Error("[해제 실패] " + err.Error()))
			} else {
				s.setFlash(s.theme.Success(fmt.Sprintf("#%d 게시글의 임시조치를 해제했습니다.", pid)))
			}
			s.renderChannelBoard(&ch, role, page, false)
			continue
		}

		if strings.HasPrefix(lower, "/notice ") {
			if !canModerate() {
				s.setFlash(s.theme.Error("[권한 없음] 주딱/파딱만 공지를 설정할 수 있습니다."))
				s.renderChannelBoard(&ch, role, page, false)
				continue
			}
			pid, err := strconv.ParseInt(strings.TrimSpace(cmd[8:]), 10, 64)
			if err != nil || pid <= 0 {
				s.setFlash(s.theme.Error("사용법: /notice <글번호>"))
				s.renderChannelBoard(&ch, role, page, false)
				continue
			}
			pinned, err := s.app.Store.TogglePostNotice(ch.ID, pid)
			if err != nil {
				s.setFlash(s.theme.Error("[실패] " + err.Error()))
				s.renderChannelBoard(&ch, role, page, false)
				continue
			}
			if pinned {
				s.setFlash(s.theme.Success(fmt.Sprintf("#%d 게시글을 공지로 고정했습니다.", pid)))
			} else {
				s.setFlash(s.theme.Success(fmt.Sprintf("#%d 게시글의 공지 고정을 해제했습니다.", pid)))
			}
			s.renderChannelBoard(&ch, role, page, false)
			continue
		}

		if strings.HasPrefix(lower, "/ban ") {
			if !canModerate() {
				s.setFlash(s.theme.Error("[권한 없음] 주딱/파딱만 채널 차단을 할 수 있습니다."))
				s.renderChannelBoard(&ch, role, page, false)
				continue
			}
			targetSpec := strings.TrimSpace(cmd[5:])
			msg, err := s.quickChannelBan(&ch, targetSpec, "채널 관리자 차단")
			if err != nil {
				s.setFlash(s.theme.Error("[차단 실패] " + err.Error()))
			} else {
				s.setFlash(s.theme.Success(msg))
			}
			s.renderChannelBoard(&ch, role, page, false)
			continue
		}

		if lower == "find" || lower == "/find" || strings.HasPrefix(lower, "find ") || strings.HasPrefix(lower, "/find ") {
			kw := ""
			if idx := strings.IndexByte(cmd, ' '); idx >= 0 {
				kw = strings.TrimSpace(cmd[idx+1:])
			} else {
				rawKW, err := s.lr.ReadLine(s.theme.Prompt("채널 내 검색어 >> "))
				if err != nil {
					if errors.Is(err, terminal.ErrResized) {
						s.renderChannelBoard(&ch, role, page, true)
						continue
					}
					return false, err
				}
				kw = strings.TrimSpace(rawKW)
			}
			if kw == "" {
				s.renderChannelBoard(&ch, role, page, false)
				continue
			}
			exitNow, err := s.showChannelPostSearch(&ch, role, kw)
			if err != nil {
				return false, err
			}
			if exitNow {
				return true, nil
			}
			s.renderChannelBoard(&ch, role, page, false)
			continue
		}

		switch lower {
		case "w":
			if err := s.composePost(&ch); err != nil {
				if errors.Is(err, terminal.ErrResized) {
					s.renderChannelBoard(&ch, role, page, true)
					continue
				}
				return false, err
			}
			page = 1
			s.renderChannelBoard(&ch, role, page, false)

		case "chat":
			exitNow, err := s.runChatRoom("ch:"+ch.Slug, fmt.Sprintf("%s (/%s) 대화방", ch.Name, ch.Slug))
			if err != nil {
				return false, err
			}
			if exitNow {
				return true, nil
			}
			s.syncRegistry("#" + ch.Slug)
			ch, _ = s.app.Store.GetChannelBySlug(ch.Slug)
			role, _ = s.app.Store.GetChannelRole(ch.ID, s.userID)
			s.renderChannelBoard(&ch, role, page, false)

		case "n":
			page++
			s.renderChannelBoard(&ch, role, page, false)

		case "p":
			if page > 1 {
				page--
			}
			s.renderChannelBoard(&ch, role, page, false)

		case "r":
			if err := s.reportPostPrompt(&ch); err != nil {
				if errors.Is(err, terminal.ErrResized) {
					s.renderChannelBoard(&ch, role, page, true)
					continue
				}
				return false, err
			}
			s.renderChannelBoard(&ch, role, page, false)

		case "/manage":
			if role != "owner" && role != "manager" {
				s.setFlash(s.theme.Error("[권한 없음] 채널 주딱 또는 파딱만 사용할 수 있습니다."))
				s.renderChannelBoard(&ch, role, page, false)
				continue
			}
			if err := s.manageChannel(&ch, role); err != nil {
				return false, err
			}
			ch, _ = s.app.Store.GetChannelBySlug(ch.Slug)
			role, _ = s.app.Store.GetChannelRole(ch.ID, s.userID)
			s.renderChannelBoard(&ch, role, page, false)

		case "l", "list":
			s.renderChannelBoard(&ch, role, page, false)

		case "b", "t":
			return false, nil

		case "x", "quit", "exit":
			return true, nil

		case "h", "help", "?":
			showingHelp = true
			s.showChannelHelp(role, false)

		default:
			s.setFlash(s.theme.Error("알 수 없는 명령입니다. (글번호 / w / chat / n / p / r / b / t / h)"))
			s.renderChannelBoard(&ch, role, page, false)
		}
	}
}

func (s *sessionState) renderChannelBoard(ch *store.Channel, role string, page int, instant bool) {
	cw, h := s.termSize()
	posts, total, err := s.app.Store.ListPosts(ch.ID, page, postsPerPage)
	if err != nil {
		s.renderPage(
			[]string{s.bannerLine("  [채널: "+ch.Name+"] /"+ch.Slug, cw), s.theme.Divider(cw)},
			[]string{s.theme.Error("  [오류] 게시글 목록 조회 실패: " + err.Error())},
			[]string{s.theme.Muted("  b/t(광장) | x(종료)")},
			instant,
		)
		return
	}
	totalPages := (total + postsPerPage - 1) / postsPerPage
	if totalPages < 1 {
		totalPages = 1
	}

	roleBadge := ""
	switch role {
	case "owner":
		roleBadge = " " + s.theme.Success("[내 권한: 주딱]")
	case "manager":
		roleBadge = " " + s.theme.Accent("[내 권한: 파딱]")
	}

	mgrText := "없음"
	if len(ch.Managers) > 0 {
		mgrText = "@" + strings.Join(ch.Managers, ", @")
	}

	infoLine := fmt.Sprintf("  주딱: @%s  |  파딱: %s%s", ch.OwnerUsername, terminal.FitWidth(mgrText, cw-32), roleBadge)
	if cw < 54 {
		infoLine = terminal.FitWidth(fmt.Sprintf("  주딱:@%s | 파딱:%s", ch.OwnerUsername, mgrText), cw-12) + roleBadge
	}
	header := []string{
		s.bannerLine(s.t("channel.board_banner", ch.Name, ch.Slug), cw),
		infoLine,
		s.theme.Muted("  소개: " + terminal.FitWidth(ch.Description, cw-8)),
		s.theme.Divider(cw),
	}

	var body []string
	if len(posts) == 0 {
		body = append(body, s.theme.Muted("  등록된 게시글이 없습니다. 'w' 를 입력해 첫 글을 남겨보세요."))
	} else {
		compact := cw < 54
		titleBudget := cw - 38
		if compact {
			titleBudget = cw - 12
		}
		if titleBudget < 10 {
			titleBudget = 10
		}
		for _, p := range posts {
			prefix := fmt.Sprintf("  %4d", p.ID)
			if compact {
				prefix = fmt.Sprintf("  %-3d", p.ID)
			}
			if p.IsNotice {
				if compact {
					prefix = s.theme.Accent(fmt.Sprintf("  [공]%-2d", p.ID))
				} else {
					prefix = s.theme.Accent(fmt.Sprintf("  [공지] %d", p.ID))
				}
			}
			title := terminal.FitWidth(p.Title, titleBudget)
			if p.IsActiveBlind(time.Now()) {
				if s.isAdmin() {
					title = s.theme.Error("[임시조치] ") + terminal.FitWidth(p.Title, titleBudget-10)
				} else {
					title = s.theme.Muted(terminal.FitWidth("[임시조치] 권리침해 신고로 임시조치된 게시글입니다.", titleBudget))
				}
			}
			stats := ""
			if p.CommentCount > 0 {
				stats += s.theme.Accent(fmt.Sprintf(" [%d]", p.CommentCount))
			}
			if p.LikeCount > 0 {
				stats += s.theme.Success(fmt.Sprintf(" ★%d", p.LikeCount))
			}
			if compact {
				body = append(body, fmt.Sprintf("%s %s%s", prefix, title, stats))
				continue
			}
			body = append(body, fmt.Sprintf("%s  %s%s  %s (%s)",
				prefix,
				title,
				stats,
				s.theme.Muted(terminal.FitWidth(p.AuthorNick, 14)),
				s.theme.Muted(p.CreatedAt.Format("01-02 15:04")),
			))
		}
	}

	footer := []string{
		s.theme.Muted("  " + terminal.FitWidth(fmt.Sprintf("페이지 %d/%d (총 %d건) | 번호(읽기) w(쓰기) find(검색) chat n/p r b/t",
			page, totalPages, total), cw-2)),
	}
	if role == "owner" || role == "manager" {
		footer = append(footer, s.theme.Muted("  "+terminal.FitWidth("관리자 명령: /manage | /del <글번호> | /notice <글번호> | /ban <@ID|글번호>", cw-2)))
	}
	if s.isAdmin() {
		footer = append(footer, s.theme.Muted("  "+terminal.FitWidth("운영자 명령: /blind <글번호> | /unblind <글번호>", cw-2)))
	}

	maxBody := h - len(header) - len(footer) - 4
	body = fitVisibleBody(body, maxBody)
	s.renderPage(header, body, footer, instant)
}

func (s *sessionState) composePost(ch *store.Channel) error {
	if banned, ban, err := s.app.Store.IsChannelBanned(ch.ID, s.userIDPtr(), s.ctx.IPHash); err == nil && banned && ban != nil {
		s.setFlash(s.theme.Error("[작성 제한] 채널 차단 상태입니다: " + ban.Reason))
		return nil
	}
	if s.app.Limiter != nil {
		if ok, wait := s.app.Limiter.Allow(s.ctx.IPHash, "post"); !ok {
			s.setFlash(s.theme.Error(fmt.Sprintf("[도배 방지] 잠시 후 다시 작성하세요 (%d초 대기).", int(wait.Seconds())+1)))
			return nil
		}
	}

	cw, _ := s.termSize()
	s.clearScreen()
	s.writeln(s.bannerLine(s.t("channel.compose_title", ch.Name, ch.Slug), cw))
	s.writeln(s.theme.Divider(cw))

	title, err := s.lr.ReadLine(s.theme.Prompt(s.t("channel.compose_title_prompt")))
	if err != nil {
		return err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		s.setFlash(s.theme.Muted("작성이 취소되었습니다."))
		return nil
	}

	s.writeln(s.theme.Muted("본문을 입력하세요. (완료: '.' | 최대 120줄/8000자 | 취소: /cancel)"))
	lines, _, canceled, err := s.readPostBodyLines(false)
	if err != nil {
		return err
	}
	if canceled {
		s.setFlash(s.theme.Muted("작성이 취소되었습니다."))
		return nil
	}

	body := strings.TrimSpace(strings.Join(lines, "\n"))
	if body == "" {
		s.setFlash(s.theme.Error("본문이 비어 있어 저장하지 않았습니다."))
		return nil
	}
	if reason := s.validateContent("post", title+"\n"+body, true); reason != "" {
		s.setFlash(s.theme.Error(reason))
		return nil
	}

	p, err := s.app.Store.CreatePost(ch.ID, s.userIDPtr(), s.authorLabel(), s.ctx.IPHash, title, body)
	if err != nil {
		s.setFlash(s.theme.Error("[등록 실패] " + err.Error()))
		return nil
	}
	s.recordAudit("post_create", "post", p.ID)
	s.setFlash(s.theme.Success(s.t("channel.post_created", p.ID)))
	return nil
}

func (s *sessionState) viewPost(ch *store.Channel, role string, postID int64) (bool, error) {
	instant := false
	for {
		p, err := s.app.Store.GetPost(ch.ID, postID)
		if err != nil {
			s.setFlash(s.theme.Error("[오류] " + err.Error()))
			return false, nil
		}
		comments, err := s.app.Store.ListComments(p.ID)
		if err != nil {
			s.setFlash(s.theme.Error("[오류] 댓글 조회 실패: " + err.Error()))
			return false, nil
		}

		cw, h := s.termSize()
		blinded := p.IsActiveBlind(time.Now())
		if blinded && !s.isAdmin() {
			header := []string{
				s.bannerLine(fmt.Sprintf("  #%d [임시조치된 게시글]", p.ID), cw),
				s.theme.Divider(cw),
			}
			body := []string{
				"  정보통신망법 제44조의2에 따라 권리침해 요청으로 임시조치(블라인드)된 게시물입니다.",
				fmt.Sprintf("  - 사유  : %s", p.BlindReason),
				fmt.Sprintf("  - 만료일: %s", p.BlindedUntil.Format("2006-01-02 15:04")),
				fmt.Sprintf("  - 문의처: %s", s.app.OperatorContact),
			}
			footer := []string{s.theme.Muted("  b(목록) | t(광장) | x(종료)")}
			s.renderPage(header, body, footer, instant)
			instant = false

			raw, err := s.lr.ReadLine(s.theme.Prompt(fmt.Sprintf("[#%d] >> ", p.ID)))
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return false, err
			}
			switch strings.ToLower(strings.TrimSpace(raw)) {
			case "x", "quit", "exit":
				return true, nil
			default:
				return false, nil
			}
		}

		isPostAuthor := !s.isGuest && p.AuthorUserID != nil && *p.AuthorUserID == s.userID
		canModerate := role == "owner" || role == "manager" || s.isAdmin()

		noticeTag := ""
		if p.IsNotice {
			noticeTag = s.theme.Accent("[공지] ")
		}
		if blinded {
			noticeTag += s.theme.Error("[임시조치중] ")
		}
		editedMark := ""
		if !p.UpdatedAt.IsZero() {
			editedMark = fmt.Sprintf("  |  수정됨: %s", p.UpdatedAt.Format("01-02 15:04"))
		}

		header := []string{
			fmt.Sprintf("  #%d %s%s", p.ID, noticeTag, s.theme.Header(terminal.FitWidth(p.Title, cw-14))),
			s.theme.Muted(fmt.Sprintf("  작성자: %s  |  %s  |  추천: ★%d  |  댓글: %d%s",
				p.AuthorNick, p.CreatedAt.Format("2006-01-02 15:04"), p.LikeCount, len(comments), editedMark)),
		}
		if blinded {
			header = append(header, s.theme.Error(fmt.Sprintf("  [임시조치 정보] 사유: %s | 만료: %s (/unblind 로 해제 가능)",
				p.BlindReason, p.BlindedUntil.Format("2006-01-02 15:04"))))
		}
		header = append(header, s.theme.Divider(cw))

		var body []string
		for _, ln := range wrapText(p.Body, cw-4) {
			body = append(body, "  "+ln)
		}
		body = append(body, s.theme.Divider(cw))
		body = append(body, s.theme.Header(fmt.Sprintf("  댓글 (%d)", len(comments))))
		if len(comments) == 0 {
			body = append(body, s.theme.Muted("  등록된 댓글이 없습니다."))
		} else {
			for _, c := range comments {
				cmtEdited := ""
				if !c.UpdatedAt.IsZero() {
					cmtEdited = " (수정됨)"
				}
				meta := s.theme.Muted("(" + c.CreatedAt.Format("01-02 15:04") + cmtEdited + ")")
				body = append(body, fmt.Sprintf("  [%d] %s: %s %s",
					c.ID,
					s.theme.Accent(c.AuthorNick),
					c.Body,
					meta,
				))
			}
		}

		footer := []string{
			s.theme.Muted("  c(댓글) | u(추천) | r(신고) | b(목록) | t(광장) | x(종료)"),
		}
		if isPostAuthor {
			footer = append(footer, s.theme.Muted("  내 글: e(수정) | d(삭제)"))
		}
		if !s.isGuest {
			footer = append(footer, s.theme.Muted("  내 댓글: ec <번호>(수정) | dc <번호>(삭제)"))
		}
		if canModerate {
			modLine := "  관리: /del | /notice | /delc <번호>"
			if s.isAdmin() {
				modLine += " | /blind | /unblind"
			}
			footer = append(footer, s.theme.Muted("  "+terminal.FitWidth(strings.TrimSpace(modLine), cw-2)))
		}

		_ = h
		s.renderPage(header, body, footer, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt(fmt.Sprintf("[#%d] >> ", p.ID)))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				instant = true
				continue
			}
			return false, err
		}
		cmd := strings.TrimSpace(raw)
		lower := strings.ToLower(cmd)

		if strings.HasPrefix(lower, "ec ") {
			cid, convErr := strconv.ParseInt(strings.TrimSpace(cmd[3:]), 10, 64)
			if convErr != nil || cid <= 0 {
				s.setFlash(s.theme.Error("사용법: ec <댓글번호>"))
				continue
			}
			if err := s.editCommentFlow(ch, p.ID, cid); err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return false, err
			}
			continue
		}

		if strings.HasPrefix(lower, "dc ") || strings.HasPrefix(lower, "/delc ") {
			arg := ""
			if strings.HasPrefix(lower, "dc ") {
				arg = cmd[3:]
			} else {
				arg = cmd[6:]
			}
			cid, convErr := strconv.ParseInt(strings.TrimSpace(arg), 10, 64)
			if convErr != nil || cid <= 0 {
				s.setFlash(s.theme.Error("사용법: dc <댓글번호>"))
				continue
			}
			s.deleteCommentFlow(p.ID, cid, canModerate)
			continue
		}

		switch lower {
		case "c":
			if banned, ban, err := s.app.Store.IsChannelBanned(ch.ID, s.userIDPtr(), s.ctx.IPHash); err == nil && banned && ban != nil {
				s.setFlash(s.theme.Error("[작성 제한] 채널 차단 상태입니다: " + ban.Reason))
				continue
			}
			if s.app.Limiter != nil {
				if ok, wait := s.app.Limiter.Allow(s.ctx.IPHash, "comment"); !ok {
					s.setFlash(s.theme.Error(fmt.Sprintf("[도배 방지] 잠시 후 다시 작성하세요 (%d초 대기).", int(wait.Seconds())+1)))
					continue
				}
			}
			body, err := s.lr.ReadLine(s.theme.Prompt(s.t("channel.comment_prompt")))
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return false, err
			}
			body = strings.TrimSpace(body)
			if body == "" {
				continue
			}
			if reason := s.validateContent("comment", body, true); reason != "" {
				s.setFlash(s.theme.Error(reason))
				continue
			}
			cmt, err := s.app.Store.CreateComment(p.ID, s.userIDPtr(), s.authorLabel(), s.ctx.IPHash, body)
			if err != nil {
				s.setFlash(s.theme.Error("[댓글 실패] " + err.Error()))
				continue
			}
			s.recordAudit("comment_create", "comment", cmt.ID)
			s.setFlash(s.theme.Success(s.t("channel.comment_created")))

		case "u", "like":
			liked, cnt, err := s.app.Store.TogglePostLike(p.ID, s.voterKey())
			if err != nil {
				s.setFlash(s.theme.Error("[추천 실패] " + err.Error()))
				continue
			}
			if liked {
				s.setFlash(s.theme.Success(s.t("channel.post_liked", cnt)))
			} else {
				s.setFlash(s.theme.Muted(s.t("channel.post_unliked", cnt)))
			}

		case "r":
			reason, err := s.lr.ReadLine(s.theme.Prompt("신고 사유 >> "))
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return false, err
			}
			msg, isErr := s.reportTarget("post", p.ID, p.AuthorIPHash, reason)
			if isErr {
				s.setFlash(s.theme.Error(msg))
			} else {
				s.setFlash(s.theme.Success(msg))
			}

		case "e":
			if !isPostAuthor {
				s.setFlash(s.theme.Error("[권한 없음] 회원 본인이 작성한 글만 수정할 수 있습니다."))
				continue
			}
			if err := s.editPostFlow(ch, &p); err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return false, err
			}

		case "d", "/del":
			if !canModerate && !isPostAuthor {
				s.setFlash(s.theme.Error("[권한 없음] 작성자 또는 주딱/파딱/운영자만 삭제할 수 있습니다."))
				continue
			}
			confirm, err := s.lr.ReadLine(s.theme.Prompt("정말 삭제하시겠습니까? (y/n) >> "))
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return false, err
			}
			if !strings.EqualFold(strings.TrimSpace(confirm), "y") {
				s.setFlash(s.theme.Muted("삭제가 취소되었습니다."))
				continue
			}
			if err := s.app.Store.SoftDeletePost(ch.ID, p.ID); err != nil {
				s.setFlash(s.theme.Error("[삭제 실패] " + err.Error()))
				continue
			}
			s.recordAudit("post_delete", "post", p.ID)
			s.setFlash(s.theme.Success(fmt.Sprintf("#%d 게시글이 삭제되었습니다.", p.ID)))
			return false, nil

		case "/notice":
			if !canModerate {
				s.setFlash(s.theme.Error("[권한 없음] 주딱/파딱만 공지 설정이 가능합니다."))
				continue
			}
			pinned, err := s.app.Store.TogglePostNotice(ch.ID, p.ID)
			if err != nil {
				s.setFlash(s.theme.Error("[실패] " + err.Error()))
				continue
			}
			if pinned {
				s.setFlash(s.theme.Success("공지로 고정되었습니다."))
			} else {
				s.setFlash(s.theme.Success("공지 고정이 해제되었습니다."))
			}

		case "/blind":
			if !s.isAdmin() {
				s.setFlash(s.theme.Error("[권한 없음] 임시조치는 서버 운영자만 실행할 수 있습니다."))
				continue
			}
			reason, err := s.lr.ReadLine(s.theme.Prompt("임시조치 사유 >> "))
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return false, err
			}
			if err := s.app.Store.BlindPost(p.ID, reason, 30); err != nil {
				s.setFlash(s.theme.Error("[임시조치 실패] " + err.Error()))
			} else {
				s.setFlash(s.theme.Success("30일간 임시조치(블라인드) 처리되었습니다."))
			}

		case "/unblind":
			if !s.isAdmin() {
				s.setFlash(s.theme.Error("[권한 없음] 임시조치 해제는 서버 운영자만 실행할 수 있습니다."))
				continue
			}
			if err := s.app.Store.UnblindPost(p.ID); err != nil {
				s.setFlash(s.theme.Error("[해제 실패] " + err.Error()))
			} else {
				s.setFlash(s.theme.Success("임시조치가 해제되었습니다."))
			}

		case "b", "t", "":
			return false, nil
		case "x", "quit", "exit":
			return true, nil
		default:
			s.setFlash(s.theme.Error("알 수 없는 명령입니다. (c: 댓글, e: 수정, d: 삭제, b: 목록, x: 종료)"))
		}
	}
}

func (s *sessionState) editPostFlow(ch *store.Channel, p *store.Post) error {
	if banned, ban, err := s.app.Store.IsChannelBanned(ch.ID, s.userIDPtr(), s.ctx.IPHash); err == nil && banned && ban != nil {
		s.setFlash(s.theme.Error("[수정 제한] 채널 차단 상태입니다: " + ban.Reason))
		return nil
	}

	cw, _ := s.termSize()
	s.clearScreen()
	s.writeln(s.bannerLine(fmt.Sprintf("  === 게시글 수정 : #%d ===", p.ID), cw))
	s.writeln(s.theme.Muted("  현재 제목: " + terminal.FitWidth(p.Title, cw-14)))
	s.writeln(s.theme.Divider(cw))

	newTitle, err := s.lr.ReadLine(s.theme.Prompt("새 제목 (Enter=기존 유지) >> "))
	if err != nil {
		return err
	}
	newTitle = strings.TrimSpace(newTitle)
	if newTitle == "" {
		newTitle = p.Title
	}

	s.writeln(s.theme.Muted("새 본문을 입력하세요. (완료: '.' | 기존 유지: /keep | 최대 120줄/8000자 | 취소: /cancel)"))
	lines, keepBody, canceled, err := s.readPostBodyLines(true)
	if err != nil {
		return err
	}
	if canceled {
		s.setFlash(s.theme.Muted("수정이 취소되었습니다."))
		return nil
	}

	newBody := p.Body
	if !keepBody {
		joined := strings.TrimSpace(strings.Join(lines, "\n"))
		if joined == "" {
			s.setFlash(s.theme.Error("본문이 비어 있어 수정하지 않았습니다."))
			return nil
		}
		newBody = joined
	}
	if reason := s.validateContent("post", newTitle+"\n"+newBody, true); reason != "" {
		s.setFlash(s.theme.Error(reason))
		return nil
	}

	if err := s.app.Store.UpdatePost(ch.ID, p.ID, newTitle, newBody); err != nil {
		s.setFlash(s.theme.Error("[수정 실패] " + err.Error()))
		return nil
	}
	s.recordAudit("post_edit", "post", p.ID)
	s.setFlash(s.theme.Success("게시글이 수정되었습니다."))
	return nil
}

const (
	maxPostBodyLines = 120
	maxPostBodyRunes = 8000
)

func (s *sessionState) readPostBodyLines(allowKeep bool) (lines []string, keepBody bool, canceled bool, err error) {
	totalRunes := 0
	for len(lines) < maxPostBodyLines {
		line, err := s.lr.ReadLine(s.theme.Muted("| "))
		if err != nil {
			return nil, false, false, err
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "/cancel" {
			return nil, false, true, nil
		}
		if allowKeep && trimmed == "/keep" {
			return nil, true, false, nil
		}
		if trimmed == "." {
			break
		}
		lineRunes := len([]rune(line))
		if totalRunes+lineRunes > maxPostBodyRunes {
			s.writeln(s.theme.Error(fmt.Sprintf("[안내] 본문 최대 길이(%d자)에 도달하여 입력을 마칩니다.", maxPostBodyRunes)))
			break
		}
		totalRunes += lineRunes + 1
		lines = append(lines, line)
	}
	if len(lines) >= maxPostBodyLines {
		s.writeln(s.theme.Error(fmt.Sprintf("[안내] 최대 줄 수(%d줄)에 도달하여 입력을 마칩니다.", maxPostBodyLines)))
	}
	return lines, false, false, nil
}

func (s *sessionState) editCommentFlow(ch *store.Channel, postID, commentID int64) error {
	if s.isGuest {
		s.setFlash(s.theme.Error("[권한 없음] 회원 본인이 작성한 댓글만 수정할 수 있습니다."))
		return nil
	}
	c, err := s.app.Store.GetComment(postID, commentID)
	if err != nil {
		s.setFlash(s.theme.Error("[오류] " + err.Error()))
		return nil
	}
	if c.AuthorUserID == nil || *c.AuthorUserID != s.userID {
		s.setFlash(s.theme.Error("[권한 없음] 본인이 작성한 댓글만 수정할 수 있습니다."))
		return nil
	}
	if banned, ban, err := s.app.Store.IsChannelBanned(ch.ID, s.userIDPtr(), s.ctx.IPHash); err == nil && banned && ban != nil {
		s.setFlash(s.theme.Error("[수정 제한] 채널 차단 상태입니다: " + ban.Reason))
		return nil
	}

	s.writeln(s.theme.Muted(fmt.Sprintf("  기존 댓글 [%d]: %s", c.ID, c.Body)))
	newBody, err := s.lr.ReadLine(s.theme.Prompt("새 댓글 내용 (Enter=취소) >> "))
	if err != nil {
		return err
	}
	newBody = strings.TrimSpace(newBody)
	if newBody == "" {
		s.setFlash(s.theme.Muted("수정이 취소되었습니다."))
		return nil
	}
	if reason := s.validateContent("comment", newBody, true); reason != "" {
		s.setFlash(s.theme.Error(reason))
		return nil
	}
	if err := s.app.Store.UpdateComment(postID, commentID, newBody); err != nil {
		s.setFlash(s.theme.Error("[수정 실패] " + err.Error()))
		return nil
	}
	s.recordAudit("comment_edit", "comment", commentID)
	s.setFlash(s.theme.Success("댓글이 수정되었습니다."))
	return nil
}

func (s *sessionState) deleteCommentFlow(postID, commentID int64, canModerate bool) {
	c, err := s.app.Store.GetComment(postID, commentID)
	if err != nil {
		s.setFlash(s.theme.Error("[오류] " + err.Error()))
		return
	}
	isAuthor := !s.isGuest && c.AuthorUserID != nil && *c.AuthorUserID == s.userID
	if !isAuthor && !canModerate {
		s.setFlash(s.theme.Error("[권한 없음] 작성자 또는 주딱/파딱/운영자만 삭제할 수 있습니다."))
		return
	}
	if err := s.app.Store.SoftDeleteComment(postID, commentID); err != nil {
		s.setFlash(s.theme.Error("[삭제 실패] " + err.Error()))
		return
	}
	s.recordAudit("comment_delete", "comment", commentID)
	s.setFlash(s.theme.Success(fmt.Sprintf("[%d] 댓글이 삭제되었습니다.", commentID)))
}

func (s *sessionState) reportPostPrompt(ch *store.Channel) error {
	raw, err := s.lr.ReadLine(s.theme.Prompt("신고할 글번호 >> "))
	if err != nil {
		return err
	}
	pid, convErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if convErr != nil || pid <= 0 {
		s.setFlash(s.theme.Error("올바른 글번호를 입력하세요."))
		return nil
	}
	p, err := s.app.Store.GetPost(ch.ID, pid)
	if err != nil {
		s.setFlash(s.theme.Error("[오류] " + err.Error()))
		return nil
	}
	reason, err := s.lr.ReadLine(s.theme.Prompt("신고 사유 >> "))
	if err != nil {
		return err
	}
	msg, isErr := s.reportTarget("post", p.ID, p.AuthorIPHash, reason)
	if isErr {
		s.setFlash(s.theme.Error(msg))
	} else {
		s.setFlash(s.theme.Success(msg))
	}
	return nil
}

func (s *sessionState) reportTarget(targetType string, targetID int64, targetHash, reason string) (string, bool) {
	if targetHash == "" || targetHash == "system" {
		return "[안내] 시스템 게시물은 신고할 수 없습니다.", true
	}
	if targetHash == s.ctx.IPHash {
		return "[안내] 자기 자신은 신고할 수 없습니다.", true
	}
	count, autoBanned, err := s.app.Store.CreateReportAndMaybeBan(
		s.ctx.IPHash,
		targetHash,
		targetType,
		targetID,
		reason,
		s.app.ReportThreshold,
		s.app.BanHours,
	)
	if err != nil {
		if errors.Is(err, store.ErrAlreadyReported) {
			return "[안내] 이미 신고한 대상입니다.", true
		}
		return "[신고 실패] " + err.Error(), true
	}
	msg := fmt.Sprintf("신고가 접수되었습니다. (최근 24시간 누적 신고자 %d/%d명)", count, s.app.ReportThreshold)
	if autoBanned {
		msg += fmt.Sprintf(" → 임계치 도달로 %d시간 전체 접속 차단 처리되었습니다.", s.app.BanHours)
	}
	return msg, false
}

func (s *sessionState) manageChannel(ch *store.Channel, role string) error {
	instant := false
	for {
		cw, _ := s.termSize()
		header := []string{
			s.bannerLine(fmt.Sprintf("  === 채널 관리: %s (/%s) ===", ch.Name, ch.Slug), cw),
			s.theme.Divider(cw),
		}
		var body []string
		if role == "owner" {
			body = append(body, "  1. 채널 소개 수정 (주딱)")
			body = append(body, "  2. 파딱(부관리자) 관리 (주딱)")
		}
		body = append(body, "  3. 채널 차단 관리 (주딱/파딱)")
		footer := []string{
			s.theme.Muted("  1~3(선택) | b(채널로 돌아가기)"),
		}
		s.renderPage(header, body, footer, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt("관리 >> "))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				instant = true
				continue
			}
			return err
		}
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "1":
			if role != "owner" {
				s.setFlash(s.theme.Error("[권한 없음] 주딱만 채널 소개를 수정할 수 있습니다."))
				continue
			}
			desc, err := s.lr.ReadLine(s.theme.Prompt("새 채널 소개 >> "))
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return err
			}
			if err := s.app.Store.UpdateChannelDescription(ch.ID, desc); err != nil {
				s.setFlash(s.theme.Error("[수정 실패] " + err.Error()))
				continue
			}
			ch.Description = strings.TrimSpace(desc)
			s.setFlash(s.theme.Success("채널 소개가 변경되었습니다."))

		case "2":
			if role != "owner" {
				s.setFlash(s.theme.Error("[권한 없음] 주딱만 파딱을 임명/해제할 수 있습니다."))
				continue
			}
			if err := s.manageManagers(ch); err != nil {
				return err
			}

		case "3":
			if err := s.manageChannelBans(ch); err != nil {
				return err
			}

		case "b", "t", "":
			return nil
		default:
			s.setFlash(s.theme.Error("올바른 메뉴 번호를 선택하세요."))
		}
	}
}

func (s *sessionState) manageManagers(ch *store.Channel) error {
	instant := false
	for {
		mgrs, _ := s.app.Store.ListChannelManagers(ch.ID)
		cw, h := s.termSize()
		header := []string{
			s.bannerLine(fmt.Sprintf("  --- %s (/%s) 파딱 목록 ---", ch.Name, ch.Slug), cw),
			s.theme.Divider(cw),
		}
		var body []string
		if len(mgrs) == 0 {
			body = append(body, s.theme.Muted("  임명된 파딱이 없습니다."))
		} else {
			for i, m := range mgrs {
				body = append(body, fmt.Sprintf("  %d. @%s", i+1, m))
			}
		}
		body = fitVisibleBody(body, h-6)
		footer := []string{
			s.theme.Muted("  a <ID>: 파딱 임명 | d <ID>: 파딱 해제 | b: 뒤로"),
		}
		s.renderPage(header, body, footer, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt("파딱 관리 >> "))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				instant = true
				continue
			}
			return err
		}
		cmd := strings.TrimSpace(raw)
		lower := strings.ToLower(cmd)
		if lower == "b" || lower == "" {
			return nil
		}
		if strings.HasPrefix(lower, "a ") {
			target := strings.TrimPrefix(strings.TrimSpace(cmd[2:]), "@")
			if err := s.app.Store.AddChannelManager(ch.ID, target, s.userID); err != nil {
				s.setFlash(s.theme.Error("[임명 실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("@%s 님을 파딱으로 임명했습니다.", target)))
			continue
		}
		if strings.HasPrefix(lower, "d ") {
			target := strings.TrimPrefix(strings.TrimSpace(cmd[2:]), "@")
			if err := s.app.Store.RemoveChannelManager(ch.ID, target); err != nil {
				s.setFlash(s.theme.Error("[해제 실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("@%s 님의 파딱 권한을 해제했습니다.", target)))
			continue
		}
		s.setFlash(s.theme.Error("사용법: a <ID> | d <ID> | b"))
	}
}

func (s *sessionState) manageChannelBans(ch *store.Channel) error {
	instant := false
	for {
		bans, _ := s.app.Store.ListActiveChannelBans(ch.ID)
		cw, h := s.termSize()
		header := []string{
			s.bannerLine(fmt.Sprintf("  --- %s (/%s) 채널 차단 목록 ---", ch.Name, ch.Slug), cw),
			s.theme.Divider(cw),
		}
		var body []string
		if len(bans) == 0 {
			body = append(body, s.theme.Muted("  현재 차단된 대상이 없습니다."))
		} else {
			for _, b := range bans {
				who := b.TargetIPHash
				if len(who) > 8 {
					who = "IP#" + who[:8]
				}
				if b.TargetUsername != "" {
					who = "@" + b.TargetUsername
				}
				body = append(body, fmt.Sprintf("  [차단#%d] %s | 사유: %s | 만료: %s",
					b.ID, who, terminal.FitWidth(b.Reason, cw-44), b.BannedUntil.Format("01-02 15:04")))
			}
		}
		body = fitVisibleBody(body, h-6)
		footer := []string{
			s.theme.Muted("  " + terminal.FitWidth("ban <@ID|글번호>: 차단(24h) | unban <차단번호>: 해제 | b: 뒤로", cw-2)),
		}
		s.renderPage(header, body, footer, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt("차단 관리 >> "))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				instant = true
				continue
			}
			return err
		}
		cmd := strings.TrimSpace(raw)
		lower := strings.ToLower(cmd)
		if lower == "b" || lower == "" {
			return nil
		}
		if strings.HasPrefix(lower, "ban ") {
			spec := strings.TrimSpace(cmd[4:])
			reason, err := s.lr.ReadLine(s.theme.Prompt("차단 사유 >> "))
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return err
			}
			msg, err := s.quickChannelBan(ch, spec, reason)
			if err != nil {
				s.setFlash(s.theme.Error("[차단 실패] " + err.Error()))
			} else {
				s.setFlash(s.theme.Success(msg))
			}
			continue
		}
		if strings.HasPrefix(lower, "unban ") {
			bid, err := strconv.ParseInt(strings.TrimSpace(cmd[6:]), 10, 64)
			if err != nil || bid <= 0 {
				s.setFlash(s.theme.Error("올바른 차단번호를 입력하세요."))
				continue
			}
			if err := s.app.Store.RemoveChannelBan(ch.ID, bid); err != nil {
				s.setFlash(s.theme.Error("[해제 실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success("채널 차단이 해제되었습니다."))
			continue
		}
		s.setFlash(s.theme.Error("사용법: ban <@ID|글번호> | unban <차단번호> | b"))
	}
}

func (s *sessionState) quickChannelBan(ch *store.Channel, targetSpec, reason string) (string, error) {
	spec := strings.TrimSpace(targetSpec)
	if spec == "" {
		return "", store.ErrInvalidField
	}
	if pid, err := strconv.ParseInt(spec, 10, 64); err == nil && pid > 0 {
		p, err := s.app.Store.GetPost(ch.ID, pid)
		if err != nil {
			return "", err
		}
		if err := s.app.Store.AddChannelBan(ch.ID, p.AuthorUserID, p.AuthorIPHash, s.userID, reason, s.app.BanHours); err != nil {
			return "", err
		}
		return fmt.Sprintf("#%d 게시글 작성자(%s)를 %d시간 채널 차단했습니다.", pid, p.AuthorNick, s.app.BanHours), nil
	}

	uname := strings.TrimPrefix(spec, "@")
	u, err := s.app.Store.GetUserByUsername(uname)
	if err != nil {
		return "", err
	}
	if err := s.app.Store.AddChannelBan(ch.ID, &u.ID, "", s.userID, reason, s.app.BanHours); err != nil {
		return "", err
	}
	return fmt.Sprintf("@%s 님을 %d시간 채널 차단했습니다.", u.Username, s.app.BanHours), nil
}

func (s *sessionState) showChannelPostSearch(ch *store.Channel, role, keyword string) (bool, error) {
	instant := false
	for {
		cw, h := s.termSize()
		results, err := s.app.Store.SearchPosts(ch.ID, keyword, 20)
		header := []string{
			s.bannerLine(fmt.Sprintf("  === /%s 검색 결과: '%s' (%d건) ===", ch.Slug, terminal.FitWidth(keyword, 20), len(results)), cw),
			s.theme.Divider(cw),
		}
		var body []string
		if err != nil {
			body = append(body, s.theme.Error("  [오류] 검색 실패: "+err.Error()))
		} else if len(results) == 0 {
			body = append(body, s.theme.Muted("  일치하는 게시글이 없습니다."))
		} else {
			for _, p := range results {
				body = append(body, s.formatPlazaPostLine(p, cw))
			}
		}
		footer := []string{
			s.theme.Muted("  " + terminal.FitWidth("<글번호>(읽기) | find <검색어> | b(게시판) | x(종료)", cw-2)),
		}
		body = fitVisibleBody(body, h-len(header)-len(footer)-4)
		s.renderPage(header, body, footer, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt(fmt.Sprintf("[%s 검색] >> ", ch.Slug)))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				instant = true
				continue
			}
			return false, err
		}
		cmd := strings.TrimSpace(raw)
		lower := strings.ToLower(cmd)
		if cmd == "" || lower == "b" || lower == "t" {
			return false, nil
		}
		if lower == "x" || lower == "quit" || lower == "exit" {
			return true, nil
		}
		if strings.HasPrefix(lower, "find ") || strings.HasPrefix(lower, "/find ") {
			nextKW := strings.TrimSpace(cmd[strings.IndexByte(cmd, ' ')+1:])
			if nextKW != "" {
				keyword = nextKW
			}
			continue
		}
		rawID := strings.TrimPrefix(cmd, "#")
		if pid, numErr := strconv.ParseInt(rawID, 10, 64); numErr == nil && pid > 0 {
			exitNow, err := s.viewPost(ch, role, pid)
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
		s.setFlash(s.theme.Error("글번호 또는 b(돌아가기)를 입력하세요."))
	}
}

func (s *sessionState) showChannelHelp(role string, instant bool) {
	cw, _ := s.termSize()
	header := []string{
		s.bannerLine(s.t("channel.help_title"), cw),
		s.theme.Divider(cw),
	}
	body := []string{
		"  <글번호>    : 해당 글 읽기 및 댓글 달기",
		"  w           : 새 글 작성 (본문 마지막 줄에 '.' 입력)",
		"  find <단어> : 현재 채널 게시글 제목/내용 검색",
		"  u / like    : (글 상세에서) 게시글 추천/취소",
		"  chat        : 현재 채널 전용 실시간 대화방 입장",
		"  n / p       : 다음 / 이전 페이지",
		"  r           : 게시글 신고 (누적 신고 시 전체 차단)",
		"  go <채널ID> : 다른 채널로 바로 이동",
		"  l           : 게시글 목록 다시 보기",
		"  b / t       : 메인 광장으로 나가기",
		"  x           : 접속 종료 (NO CARRIER)",
	}
	if role == "owner" || role == "manager" || s.isAdmin() {
		body = append(body, s.theme.Accent("  [/manage] 채널 관리 | [/del 번호] 삭제 | [/notice 번호] 공지 | [/ban 대상] 차단"))
	}
	if s.isAdmin() {
		body = append(body, s.theme.Accent("  [/blind 번호] 30일 임시조치 | [/unblind 번호] 임시조치 해제"))
	}
	footer := []string{
		s.theme.Muted("  l(목록 새로고침) | w(글쓰기) | b/t(광장) | x(종료)"),
	}
	s.renderPage(header, body, footer, instant)
}
