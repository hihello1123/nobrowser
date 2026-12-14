package bbs

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"dialup-bbs/internal/moderation"
	"dialup-bbs/internal/sshserver"
	"dialup-bbs/internal/terminal"
)

func (s *sessionState) runAdminConsole() error {
	if !s.isAdmin() {
		s.setFlash(s.theme.Error("[권한 없음] 서버 운영자 전용 페이지입니다."))
		return nil
	}
	s.syncRegistry("운영자 전용 페이지")
	instant := false
	for {
		cw, _ := s.termSize()
		stats, statsErr := s.app.Store.GetDashboardStats()
		online := 1
		if s.ctx.Registry != nil {
			online = len(s.ctx.Registry.List())
		}

		header := []string{
			s.bannerLine(s.t("admin.title", s.username), cw),
			s.theme.Divider(cw),
		}
		var body []string
		if statsErr != nil {
			body = append(body, s.theme.Error("  현황 조회 실패: "+statsErr.Error()))
		} else {
			body = append(body,
				fmt.Sprintf("  현황: 회원 %d명 | 채널 %d개 | 글 %d건 | 댓글 %d건 | 실시간 접속 %d명",
					stats.Users, stats.Channels, stats.Posts, stats.Comments, online),
				fmt.Sprintf("  보안: 24h 신고 %d건 | 전체차단 %d건 | 금칙어 %d개 | 감사로그 %d건",
					stats.Reports24h, stats.ActiveBans, stats.BlockedTerms, stats.AuditLogCount),
			)
		}
		body = append(body,
			s.theme.Muted("  자동방어: 개인정보(주민/폰번호) 차단 ON | 연속동일도배 차단 ON | 1인 운영자 전용"),
			s.theme.Divider(cw),
			"  1. 신고 대기열 조회 및 즉시 조치 (블라인드/삭제/차단)",
			"  2. 스팸 금칙어 관리 (자동 차단 키워드 추가·삭제)",
			"  3. 게시글 임시조치(블라인드) / 해제 / 강제 삭제",
			"  4. 전체 차단(Global Ban) 목록 및 해제",
			"  5. 실시간 접속자 관리 및 강제 종료 (Kick / Ban)",
			"  6. 암호화 감사 로그 현황 및 만료 정리",
		)
		footer := []string{
			s.theme.Muted("  " + terminal.FitWidth(s.t("admin.footer"), cw-2)),
		}
		s.renderPage(header, body, footer, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt(s.t("admin.prompt")))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				instant = true
				continue
			}
			return err
		}
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "1":
			if err := s.adminReportQueue(); err != nil {
				return err
			}
		case "2":
			if err := s.adminFilterMenu(); err != nil {
				return err
			}
		case "3":
			if err := s.adminPostModeration(); err != nil {
				return err
			}
		case "4":
			if err := s.adminGlobalBanMenu(); err != nil {
				return err
			}
		case "5":
			if err := s.adminLiveSessionsMenu(); err != nil {
				return err
			}
		case "6":
			if err := s.adminAuditMenu(); err != nil {
				return err
			}
		case "r":
			// refresh
		case "b", "t", "":
			s.syncRegistry("메인 광장")
			return nil
		default:
			s.setFlash(s.theme.Error("1~6 또는 b 를 입력하세요."))
		}
	}
}

func (s *sessionState) adminReportQueue() error {
	instant := false
	for {
		reports, err := s.app.Store.ListRecentReports(20)
		cw, h := s.termSize()
		header := []string{
			s.bannerLine("  --- 최근 신고 대기열 (최신 20건) ---", cw),
			s.theme.Divider(cw),
		}
		var body []string
		if err != nil {
			body = append(body, s.theme.Error("  신고 목록 조회 실패: "+err.Error()))
		} else if len(reports) == 0 {
			body = append(body, s.theme.Muted("  최근 접수된 신고가 없습니다."))
		} else {
			for _, r := range reports {
				repShort := r.ReporterHash
				if len(repShort) > 6 {
					repShort = repShort[:6]
				}
				tgtShort := r.TargetHash
				if len(tgtShort) > 6 {
					tgtShort = tgtShort[:6]
				}
				targetLabel := fmt.Sprintf("%s#%d", r.TargetType, r.TargetID)
				if r.TargetID == 0 {
					targetLabel = r.TargetType
				}
				body = append(body, fmt.Sprintf("  [신고#%d] %s | 대상해시:%s | 신고자:%s | 사유:%s (%s)",
					r.ID, targetLabel, tgtShort, repShort,
					terminal.FitWidth(r.Reason, maxInt(10, cw-54)), r.CreatedAt.Format("01-02 15:04")))
			}
		}
		footer := []string{
			s.theme.Muted("  " + terminal.FitWidth("view <글번호> | blind <글번호> | del <글번호> | ban <글번호> | r | b", cw-2)),
		}
		body = fitVisibleBody(body, h-len(header)-len(footer)-4)
		s.renderPage(header, body, footer, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt("신고처리 >> "))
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
		if lower == "r" {
			continue
		}

		switch {
		case strings.HasPrefix(lower, "view "):
			pid, convErr := strconv.ParseInt(strings.TrimSpace(cmd[5:]), 10, 64)
			if convErr != nil || pid <= 0 {
				s.setFlash(s.theme.Error("사용법: view <글번호>"))
				continue
			}
			p, err := s.app.Store.GetPostByID(pid)
			if err != nil {
				s.setFlash(s.theme.Error("[조회 실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Accent(fmt.Sprintf("#%d [%s] %s", p.ID, p.AuthorNick, terminal.FitWidth(p.Title, 40))))

		case strings.HasPrefix(lower, "blind "):
			pid, convErr := strconv.ParseInt(strings.TrimSpace(cmd[6:]), 10, 64)
			if convErr != nil || pid <= 0 {
				s.setFlash(s.theme.Error("사용법: blind <글번호>"))
				continue
			}
			if err := s.app.Store.BlindPost(pid, "신고 검토에 따른 임시조치", 30); err != nil {
				s.setFlash(s.theme.Error("[실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("#%d 게시글을 30일간 임시조치했습니다.", pid)))

		case strings.HasPrefix(lower, "del "):
			pid, convErr := strconv.ParseInt(strings.TrimSpace(cmd[4:]), 10, 64)
			if convErr != nil || pid <= 0 {
				s.setFlash(s.theme.Error("사용법: del <글번호>"))
				continue
			}
			if err := s.app.Store.SoftDeletePostByID(pid); err != nil {
				s.setFlash(s.theme.Error("[삭제 실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("#%d 게시글을 삭제했습니다.", pid)))

		case strings.HasPrefix(lower, "ban "):
			pid, convErr := strconv.ParseInt(strings.TrimSpace(cmd[4:]), 10, 64)
			if convErr != nil || pid <= 0 {
				s.setFlash(s.theme.Error("사용법: ban <글번호>"))
				continue
			}
			p, err := s.app.Store.GetPostByID(pid)
			if err != nil {
				s.setFlash(s.theme.Error("[조회 실패] " + err.Error()))
				continue
			}
			if err := s.app.Store.AddGlobalBan(p.AuthorIPHash, "운영자 신고 검토 차단", s.app.BanHours); err != nil {
				s.setFlash(s.theme.Error("[차단 실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("#%d 작성자(%s)를 %d시간 전체 차단했습니다.", pid, p.AuthorNick, s.app.BanHours)))

		default:
			s.setFlash(s.theme.Error("view / blind / del / ban / r / b 중 하나를 입력하세요."))
		}
	}
}

func (s *sessionState) adminFilterMenu() error {
	instant := false
	for {
		terms, err := s.app.Store.ListBlockedTerms()
		cw, h := s.termSize()
		header := []string{
			s.bannerLine("  --- 스팸 금칙어 / 자동 필터 관리 ---", cw),
			s.theme.Muted("  * 주민등록번호·휴대폰번호 및 연속 동일 도배는 기본으로 자동 차단됩니다."),
			s.theme.Divider(cw),
		}
		var body []string
		if err != nil {
			body = append(body, s.theme.Error("  금칙어 조회 실패: "+err.Error()))
		} else if len(terms) == 0 {
			body = append(body, s.theme.Muted("  등록된 스팸 금칙어가 없습니다. 'add <단어> [사유]' 로 추가하세요."))
		} else {
			for _, bt := range terms {
				body = append(body, fmt.Sprintf("  [%d] %s - %s (%s)",
					bt.ID, s.theme.Accent(bt.Term), terminal.FitWidth(bt.Reason, maxInt(10, cw-36)), bt.CreatedAt.Format("01-02")))
			}
		}
		footer := []string{
			s.theme.Muted("  " + terminal.FitWidth("add <금칙어> [사유] | del <번호> | b(뒤로)", cw-2)),
		}
		body = fitVisibleBody(body, h-len(header)-len(footer)-4)
		s.renderPage(header, body, footer, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt("필터관리 >> "))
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

		if strings.HasPrefix(lower, "add ") {
			rest := strings.TrimSpace(cmd[4:])
			parts := strings.SplitN(rest, " ", 2)
			term := strings.TrimSpace(parts[0])
			reason := ""
			if len(parts) > 1 {
				reason = strings.TrimSpace(parts[1])
			}
			bt, err := s.app.Store.AddBlockedTerm(term, reason)
			if err != nil {
				s.setFlash(s.theme.Error("[추가 실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("금칙어 '[%d] %s' 을(를) 등록했습니다.", bt.ID, bt.Term)))
			continue
		}

		if strings.HasPrefix(lower, "del ") {
			id, convErr := strconv.ParseInt(strings.TrimSpace(cmd[4:]), 10, 64)
			if convErr != nil || id <= 0 {
				s.setFlash(s.theme.Error("사용법: del <금칙어번호>"))
				continue
			}
			if err := s.app.Store.RemoveBlockedTerm(id); err != nil {
				s.setFlash(s.theme.Error("[삭제 실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("금칙어 #%d 을(를) 삭제했습니다.", id)))
			continue
		}

		s.setFlash(s.theme.Error("add <금칙어> [사유] | del <번호> | b 를 입력하세요."))
	}
}

func (s *sessionState) adminLiveSessionsMenu() error {
	instant := false
	for {
		var list []sshserver.SessionInfo
		if s.ctx.Registry != nil {
			list = s.ctx.Registry.List()
		}
		cw, h := s.termSize()
		header := []string{
			s.bannerLine(fmt.Sprintf("  --- 실시간 접속자 관리 (%d명) ---", len(list)), cw),
			s.theme.Divider(cw),
		}
		var body []string
		if len(list) == 0 {
			body = append(body, s.theme.Muted("  현재 접속자가 없습니다."))
		} else {
			for _, u := range list {
				tag := "guest"
				if !u.IsGuest && u.Username != "" {
					tag = "@" + u.Username
				}
				selfMark := ""
				if u.ID == s.ctx.SessionID {
					selfMark = " " + s.theme.Accent("(나)")
				}
				body = append(body, fmt.Sprintf("  [%s] %s (%s) | 위치:%s | 해시:%s%s",
					u.ID, terminal.FitWidth(u.Nickname, 14), tag,
					terminal.FitWidth(u.Location, 14), moderation.ShortID(u.IPHash), selfMark))
			}
		}
		footer := []string{
			s.theme.Muted("  " + terminal.FitWidth("kick <세션ID> | ban <세션ID>(차단+강퇴) | r(새로고침) | b(뒤로)", cw-2)),
		}
		body = fitVisibleBody(body, h-len(header)-len(footer)-4)
		s.renderPage(header, body, footer, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt("접속관리 >> "))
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
		if lower == "r" {
			continue
		}

		if strings.HasPrefix(lower, "kick ") {
			sid := strings.TrimSpace(cmd[5:])
			if sid == s.ctx.SessionID {
				s.setFlash(s.theme.Error("[안내] 현재 접속 중인 본인 세션은 강제 종료할 수 없습니다."))
				continue
			}
			if s.ctx.Registry == nil || !s.ctx.Registry.Kick(sid) {
				s.setFlash(s.theme.Error("[실패] 해당 세션(" + sid + ")을 찾을 수 없습니다."))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("세션 %s 접속을 강제 종료했습니다.", sid)))
			continue
		}

		if strings.HasPrefix(lower, "ban ") {
			sid := strings.TrimSpace(cmd[4:])
			if sid == s.ctx.SessionID {
				s.setFlash(s.theme.Error("[안내] 본인 세션은 차단할 수 없습니다."))
				continue
			}
			var target *sshserver.SessionInfo
			for i := range list {
				if list[i].ID == sid {
					target = &list[i]
					break
				}
			}
			if target == nil {
				s.setFlash(s.theme.Error("[실패] 해당 세션(" + sid + ")을 찾을 수 없습니다."))
				continue
			}
			if err := s.app.Store.AddGlobalBan(target.IPHash, "운영자 실시간 접속 차단", s.app.BanHours); err != nil {
				s.setFlash(s.theme.Error("[차단 실패] " + err.Error()))
				continue
			}
			_ = s.ctx.Registry.Kick(sid)
			s.setFlash(s.theme.Success(fmt.Sprintf("%s (%s) 님을 %d시간 차단 및 강제 종료했습니다.",
				target.Nickname, sid, s.app.BanHours)))
			continue
		}

		s.setFlash(s.theme.Error("kick <세션ID> | ban <세션ID> | r | b 를 입력하세요."))
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (s *sessionState) adminPostModeration() error {
	instant := false
	for {
		cw, _ := s.termSize()
		header := []string{
			s.bannerLine("  --- 게시글 임시조치 / 강제 삭제 ---", cw),
			s.theme.Muted("  * 정보통신망법 제44조의2에 따라 권리침해 요청 시 30일간 임시조치합니다."),
			s.theme.Divider(cw),
		}
		body := []string{
			"  blind <글번호>   : 30일 임시조치(블라인드)",
			"  unblind <글번호> : 임시조치 해제",
			"  del <글번호>     : 게시글 강제 삭제",
		}
		footer := []string{
			s.theme.Muted("  blind <번호> | unblind <번호> | del <번호> | b(뒤로)"),
		}
		s.renderPage(header, body, footer, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt("조치 >> "))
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

		switch {
		case strings.HasPrefix(lower, "blind "):
			pid, err := strconv.ParseInt(strings.TrimSpace(cmd[6:]), 10, 64)
			if err != nil || pid <= 0 {
				s.setFlash(s.theme.Error("사용법: blind <글번호>"))
				continue
			}
			reason, err := s.lr.ReadLine(s.theme.Prompt("임시조치 사유 (Enter=권리침해 신고) >> "))
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return err
			}
			if err := s.app.Store.BlindPost(pid, reason, 30); err != nil {
				s.setFlash(s.theme.Error("[실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("#%d 게시글을 30일간 임시조치(블라인드) 처리했습니다.", pid)))

		case strings.HasPrefix(lower, "unblind "):
			pid, err := strconv.ParseInt(strings.TrimSpace(cmd[8:]), 10, 64)
			if err != nil || pid <= 0 {
				s.setFlash(s.theme.Error("사용법: unblind <글번호>"))
				continue
			}
			if err := s.app.Store.UnblindPost(pid); err != nil {
				s.setFlash(s.theme.Error("[실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("#%d 게시글의 임시조치를 해제했습니다.", pid)))

		case strings.HasPrefix(lower, "del "):
			pid, err := strconv.ParseInt(strings.TrimSpace(cmd[4:]), 10, 64)
			if err != nil || pid <= 0 {
				s.setFlash(s.theme.Error("사용법: del <글번호>"))
				continue
			}
			if err := s.app.Store.SoftDeletePostByID(pid); err != nil {
				s.setFlash(s.theme.Error("[삭제 실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("#%d 게시글을 강제 삭제했습니다.", pid)))

		default:
			s.setFlash(s.theme.Error("blind / unblind / del / b 중 하나를 입력하세요."))
		}
	}
}

func (s *sessionState) adminGlobalBanMenu() error {
	instant := false
	for {
		bans, err := s.app.Store.ListActiveGlobalBans()
		cw, h := s.termSize()
		header := []string{
			s.bannerLine("  --- 전체 차단(Global Ban) 목록 ---", cw),
			s.theme.Divider(cw),
		}
		var body []string
		if err != nil {
			body = append(body, s.theme.Error("  목록 조회 실패: "+err.Error()))
		} else if len(bans) == 0 {
			body = append(body, s.theme.Muted("  현재 전체 차단된 대상이 없습니다."))
		} else {
			for _, b := range bans {
				short := b.TargetHash
				if len(short) > 10 {
					short = short[:10]
				}
				body = append(body, fmt.Sprintf("  [차단#%d] IP해시:%s | 사유: %s | 만료: %s",
					b.ID, short, terminal.FitWidth(b.Reason, cw-44), b.BannedUntil.Format("01-02 15:04")))
			}
		}
		body = fitVisibleBody(body, h-6)
		footer := []string{
			s.theme.Muted("  " + terminal.FitWidth("ban <글번호>: 작성자 전체차단 | unban <차단번호>: 해제 | b: 뒤로", cw-2)),
		}
		s.renderPage(header, body, footer, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt("차단관리 >> "))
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
			pid, err := strconv.ParseInt(strings.TrimSpace(cmd[4:]), 10, 64)
			if err != nil || pid <= 0 {
				s.setFlash(s.theme.Error("사용법: ban <글번호>"))
				continue
			}
			p, err := s.app.Store.GetPostByID(pid)
			if err != nil {
				s.setFlash(s.theme.Error("[조회 실패] " + err.Error()))
				continue
			}
			reason, err := s.lr.ReadLine(s.theme.Prompt("전체 차단 사유 >> "))
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return err
			}
			if err := s.app.Store.AddGlobalBan(p.AuthorIPHash, reason, s.app.BanHours); err != nil {
				s.setFlash(s.theme.Error("[차단 실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("#%d 작성자(%s)를 %d시간 전체 차단했습니다.", pid, p.AuthorNick, s.app.BanHours)))
			continue
		}

		if strings.HasPrefix(lower, "unban ") {
			bid, err := strconv.ParseInt(strings.TrimSpace(cmd[6:]), 10, 64)
			if err != nil || bid <= 0 {
				s.setFlash(s.theme.Error("올바른 차단번호를 입력하세요."))
				continue
			}
			if err := s.app.Store.RemoveGlobalBan(bid); err != nil {
				s.setFlash(s.theme.Error("[해제 실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("차단#%d 이 해제되었습니다.", bid)))
			continue
		}

		s.setFlash(s.theme.Error("ban <글번호> | unban <차단번호> | b 를 입력하세요."))
	}
}

func (s *sessionState) adminAuditMenu() error {
	instant := false
	for {
		count, oldest, err := s.app.Store.AuditLogStats()
		cw, _ := s.termSize()
		status := s.theme.Muted("비활성화 (원본 IP 미저장 · 해시 전용)")
		if s.app.AuditCipher != nil {
			status = s.theme.Success(fmt.Sprintf("활성화 (AES-256-GCM 암호화, 보관 %d일)", s.app.AuditRetentionDays))
		}
		oldestStr := "-"
		if !oldest.IsZero() {
			oldestStr = oldest.Format("2006-01-02 15:04:05")
		}

		header := []string{
			s.bannerLine("  --- 암호화 감사 로그 현황 ---", cw),
			s.theme.Divider(cw),
		}
		var body []string
		body = append(body, "  상태        : "+status)
		if err != nil {
			body = append(body, s.theme.Error("  통계 오류   : "+err.Error()))
		} else {
			body = append(body, fmt.Sprintf("  저장 건수   : %d건", count))
			body = append(body, "  가장 오래된 기록: "+oldestStr)
		}
		body = append(body,
			"",
			s.theme.Muted("  * 보안상 원본 IP 복호화는 SSH 콘솔에서 지원하지 않습니다."),
			s.theme.Muted("  * 영장 등 수사 협조 시 서버 호스트에서 'bbs-server --audit-export' 를 사용하세요."),
		)
		footer := []string{
			s.theme.Muted("  purge: 보관 기간 경과 로그 즉시 삭제 | b: 돌아가기"),
		}
		s.renderPage(header, body, footer, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt("감사로그 >> "))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				instant = true
				continue
			}
			return err
		}
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "purge":
			deleted, err := s.app.Store.PurgeExpiredAuditLogs(s.app.AuditRetentionDays)
			if err != nil {
				s.setFlash(s.theme.Error("[정리 실패] " + err.Error()))
				continue
			}
			s.setFlash(s.theme.Success(fmt.Sprintf("만료된 감사 로그 %d건을 삭제했습니다. (%s)",
				deleted, time.Now().Format("15:04:05"))))
		case "b", "t", "":
			return nil
		default:
			s.setFlash(s.theme.Error("purge 또는 b 를 입력하세요."))
		}
	}
}
