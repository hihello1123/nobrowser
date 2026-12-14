package bbs

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"dialup-bbs/internal/chat"
	"dialup-bbs/internal/i18n"
	"dialup-bbs/internal/moderation"
	"dialup-bbs/internal/sshserver"
	"dialup-bbs/internal/store"
	"dialup-bbs/internal/terminal"
	"github.com/mattn/go-runewidth"
)

// Options configures runtime behavior and compliance features for App.
type Options struct {
	ReportThreshold    int
	BanHours           int
	IntroDelay         time.Duration
	AdminUsers         []string
	OperatorContact    string
	AuditCipher        *moderation.AuditCipher
	AuditRetentionDays int
	AuthGuard          *moderation.AuthGuard
	AuthBackoffEnabled bool
	DefaultLang        string
}

// App coordinates BBS sessions over SSH backed by SQLite, live chat Hub, and rate limiting.
type App struct {
	Store              *store.Store
	Hub                *chat.Hub
	Limiter            *moderation.RateLimiter
	DupGuard           *moderation.DuplicateGuard
	ReportThreshold    int
	BanHours           int
	IntroDelay         time.Duration
	OwnerAdmin         string
	OperatorContact    string
	AuditCipher        *moderation.AuditCipher
	AuditRetentionDays int
	AuthGuard          *moderation.AuthGuard
	AuthBackoffEnabled bool
	DefaultLang        string
}

// NewApp constructs an App with all runtime dependencies.
func NewApp(st *store.Store, hub *chat.Hub, limiter *moderation.RateLimiter, opts Options) *App {
	if opts.ReportThreshold <= 0 {
		opts.ReportThreshold = 3
	}
	if opts.BanHours <= 0 {
		opts.BanHours = 24
	}
	if opts.AuditRetentionDays <= 0 {
		opts.AuditRetentionDays = 90
	}
	if strings.TrimSpace(opts.OperatorContact) == "" {
		opts.OperatorContact = "operator@example.com"
	}
	ownerAdmin := ""
	for _, u := range opts.AdminUsers {
		if clean := strings.ToLower(strings.TrimSpace(u)); clean != "" {
			ownerAdmin = clean
			break
		}
	}
	guard := opts.AuthGuard
	if guard == nil {
		guard = moderation.NewAuthGuard(time.Second)
	}
	return &App{
		Store:              st,
		Hub:                hub,
		Limiter:            limiter,
		DupGuard:           moderation.NewDuplicateGuard(),
		ReportThreshold:    opts.ReportThreshold,
		BanHours:           opts.BanHours,
		IntroDelay:         opts.IntroDelay,
		OwnerAdmin:         ownerAdmin,
		OperatorContact:    strings.TrimSpace(opts.OperatorContact),
		AuditCipher:        opts.AuditCipher,
		AuditRetentionDays: opts.AuditRetentionDays,
		AuthGuard:          guard,
		AuthBackoffEnabled: opts.AuthBackoffEnabled,
		DefaultLang:        i18n.Normalize(opts.DefaultLang),
	}
}

func (a *App) defaultLang() string {
	if a != nil && strings.TrimSpace(a.DefaultLang) != "" {
		return i18n.Normalize(a.DefaultLang)
	}
	return i18n.DefaultLang
}

// IsAdmin reports whether username is the sole configured owner admin.
func (a *App) IsAdmin(username string) bool {
	if a.OwnerAdmin == "" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(username), a.OwnerAdmin)
}

func (s *sessionState) validateContent(scope, text string, checkBlockedTerms bool) string {
	if hasPII, kind := moderation.CheckPII(text); hasPII {
		return s.t("filter.pii_blocked", kind)
	}
	if !s.isAdmin() && checkBlockedTerms && s.app != nil && s.app.Store != nil {
		if terms, err := s.app.Store.ListBlockedTerms(); err == nil && len(terms) > 0 {
			rawTerms := make([]string, len(terms))
			for i, bt := range terms {
				rawTerms[i] = bt.Term
			}
			if matched, _ := moderation.MatchBlockedTerm(text, rawTerms); matched {
				return s.t("filter.spam_blocked")
			}
		}
	}
	if !s.isAdmin() && s.app != nil && s.app.DupGuard != nil {
		win := 60 * time.Second
		if scope == "chat" {
			win = 20 * time.Second
		}
		if ok, rem := s.app.DupGuard.Allow(s.ctx.IPHash, scope, text, win); !ok {
			return s.t("filter.dup_blocked", int(rem.Seconds())+1)
		}
	}
	return ""
}

var errAuthLocked = errors.New("auth locked")

type sessionState struct {
	app               *App
	ctx               sshserver.SessionContext
	rw                *syncReadWriter
	lr                *terminal.LineReader
	theme             terminal.Theme
	outputMode        string
	lang              string
	userID            int64
	username          string
	nickname          string
	isGuest           bool
	flashMsg          string
	sessionLoginFails int
}

// HandleSession runs the interactive CLI lifecycle for one SSH connection.
func (a *App) HandleSession(ctx sshserver.SessionContext) {
	rw := newSyncReadWriter(ctx.Channel)
	s := &sessionState{
		app:        a,
		ctx:        ctx,
		rw:         rw,
		lr:         terminal.NewLineReader(rw),
		theme:      terminal.GetTheme(terminal.ThemeBlue),
		outputMode: terminal.OutputInstant,
		lang:       a.defaultLang(),
		isGuest:    true,
	}

	if ctx.Window != nil {
		s.lr.SetResizeCh(ctx.Window.ResizeCh())
	}

	if ban, err := a.Store.GetActiveGlobalBan(ctx.IPHash); err == nil && ban != nil {
		rem := time.Until(ban.BannedUntil).Truncate(time.Minute)
		if rem < time.Minute {
			rem = time.Minute
		}
		s.writeln(s.theme.Error(fmt.Sprintf("[접속 차단] %s (남은 시간: 약 %s)", ban.Reason, rem)))
		terminal.PlayDisconnect(s.rw, s.theme)
		return
	}

	terminal.PlayIntro(s.rw, s.theme, a.IntroDelay)

	tryAutoLogin := true
	clearLogin := false
	for {
		if tryAutoLogin && ctx.PubKeyFP != "" {
			if u, dev, err := a.Store.GetUserByPubKeyFP(ctx.PubKeyFP); err == nil {
				s.applyMemberUser(u)
				s.recordAudit("login", "session", 0)
				s.setFlash(s.theme.Success(s.t("login.auto_login",
					s.nickname, s.username, dev.Label)))
			}
		}
		tryAutoLogin = false

		if s.isGuest {
			ok, err := s.runLogin(clearLogin)
			if err != nil || !ok {
				if err == nil || errors.Is(err, terminal.ErrInterrupted) || errors.Is(err, errAuthLocked) {
					terminal.PlayDisconnect(s.rw, s.theme)
				}
				return
			}
		}

		s.syncRegistry("메인 광장")
		if !s.runMainMenu() {
			return
		}

		s.isGuest = true
		s.userID = 0
		s.username = ""
		s.nickname = fmt.Sprintf("접속중(%s)", moderation.ShortID(s.ctx.IPHash))
		s.theme = terminal.GetTheme(terminal.ThemeBlue)
		s.outputMode = terminal.OutputInstant
		s.lang = a.defaultLang()
		s.syncRegistry("로그인 대기")
		s.setFlash(s.theme.Success(s.t("login.logout_done")))
		clearLogin = true
	}
}

func (s *sessionState) streamDelay() time.Duration {
	if s.app.IntroDelay <= 0 {
		return 0
	}
	return 4 * time.Millisecond
}

func (s *sessionState) writef(format string, args ...any) {
	_, _ = fmt.Fprintf(s.rw, format, args...)
}

func (s *sessionState) writeln(line string) {
	terminal.WriteText(s.rw, line+"\r\n", s.outputMode, s.streamDelay())
}

func (s *sessionState) clearScreen() {
	s.writef("%s", s.theme.Clear())
}

func (s *sessionState) setFlash(msg string) {
	s.flashMsg = msg
}

func (s *sessionState) renderFlash() {
	if s.flashMsg != "" {
		s.writeln("  " + s.flashMsg)
		s.flashMsg = ""
	}
}

func (s *sessionState) userIDPtr() *int64 {
	if s.isGuest || s.userID <= 0 {
		return nil
	}
	id := s.userID
	return &id
}

func (s *sessionState) authorLabel() string {
	if s.isGuest {
		return s.nickname
	}
	return fmt.Sprintf("%s(@%s)", s.nickname, s.username)
}

func (s *sessionState) isAdmin() bool {
	return !s.isGuest && s.app.IsAdmin(s.username)
}

func (s *sessionState) recordAudit(eventType, targetType string, targetID int64) {
	if s.app.AuditCipher == nil {
		return
	}
	ip, port := moderation.SplitHostPort(s.ctx.RemoteAddr)
	if ip == "" {
		return
	}
	enc, err := s.app.AuditCipher.Encrypt(ip)
	if err != nil {
		return
	}
	_ = s.app.Store.InsertAuditLog(eventType, s.userIDPtr(), s.authorLabel(), targetType, targetID, enc, port)
}

func (s *sessionState) syncRegistry(location string) {
	if s.ctx.Registry == nil {
		return
	}
	s.ctx.Registry.Update(s.ctx.SessionID, func(info *sshserver.SessionInfo) {
		info.Nickname = s.nickname
		info.Username = s.username
		info.IsGuest = s.isGuest
		info.Location = location
	})
}

func (s *sessionState) t(key string, args ...any) string {
	lang := s.lang
	if strings.TrimSpace(lang) == "" && s.app != nil {
		lang = s.app.defaultLang()
	}
	return i18n.T(lang, key, args...)
}

func (s *sessionState) currentLang() string {
	if strings.TrimSpace(s.lang) != "" {
		return i18n.Normalize(s.lang)
	}
	return s.app.defaultLang()
}

func (s *sessionState) formatLangChoices() string {
	codes := i18n.Available()
	parts := make([]string, 0, len(codes))
	for i, code := range codes {
		parts = append(parts, fmt.Sprintf("%d:%s(%s)", i+1, code, i18n.Label(code)))
	}
	return strings.Join(parts, " / ")
}

func (s *sessionState) handleLangCommand(arg string) error {
	raw := strings.TrimSpace(arg)
	if raw == "" {
		in, err := s.lr.ReadLine(s.theme.Prompt(s.t("lang.prompt", s.formatLangChoices(), s.currentLang())))
		if err != nil {
			return err
		}
		raw = strings.TrimSpace(in)
		if raw == "" {
			return nil
		}
	}
	target, ok := i18n.Resolve(raw)
	if !ok {
		s.setFlash(s.theme.Error(s.t("lang.unknown", strings.Join(i18n.Available(), ", "))))
		return nil
	}
	s.lang = target
	if !s.isGuest && s.userID > 0 && s.app != nil && s.app.Store != nil {
		_ = s.app.Store.UpdateLang(s.userID, target)
	}
	s.setFlash(s.theme.Success(s.t("lang.switched", i18n.Label(target), target)))
	return nil
}

func (s *sessionState) applyMemberUser(u store.User) {
	s.isGuest = false
	s.userID = u.ID
	s.username = u.Username
	s.nickname = u.Nickname
	s.theme = terminal.GetTheme(u.Theme)
	s.outputMode, _ = terminal.NormalizeOutputMode(u.OutputMode)
	if strings.TrimSpace(u.Lang) != "" {
		s.lang = i18n.Normalize(u.Lang)
	}
}

func (s *sessionState) recordAuthFailure(uname string) error {
	s.sessionLoginFails++
	locked := false
	fails := s.sessionLoginFails
	var backoff time.Duration
	if s.app.AuthGuard != nil {
		var guardFails int
		locked, guardFails, backoff = s.app.AuthGuard.RecordFailure(s.ctx.IPHash, uname)
		if guardFails > fails {
			fails = guardFails
		}
	}
	if locked || s.sessionLoginFails >= moderation.DefaultMaxAuthFailures {
		s.writeln("")
		s.writeln(s.theme.Error("[보안 잠금] 인증 시도 5회 실패로 5분간 로그인 제한되며 접속을 종료합니다."))
		return errAuthLocked
	}
	if s.app.AuthBackoffEnabled && backoff > 0 {
		time.Sleep(backoff)
	}
	s.setFlash(s.theme.Error(fmt.Sprintf("[인증 실패] 정보가 올바르지 않습니다. (%d/%d회)", fails, moderation.DefaultMaxAuthFailures)))
	return nil
}

func (s *sessionState) recordAuthSuccess(uname string) {
	s.sessionLoginFails = 0
	if s.app.AuthGuard != nil {
		s.app.AuthGuard.RecordSuccess(s.ctx.IPHash, uname)
	}
}

func (s *sessionState) renderLoginScreen(clear, instant bool) {
	cw, _ := s.termSize()
	var keyLine string
	if s.ctx.PubKeyFP != "" {
		keyLine = s.theme.Accent(s.t("login.key_detected", terminal.FitWidth(s.ctx.PubKeyFP, cw-22)))
	} else {
		keyLine = s.theme.Muted("  " + terminal.FitWidth(s.t("login.key_missing"), cw-2))
	}

	header := []string{
		s.bannerLine(s.t("login.banner"), cw),
		s.theme.Divider(cw),
	}
	body := []string{
		keyLine,
		"",
		s.t("login.member_hint"),
		s.t("login.guest_hint"),
		s.t("login.lang_hint", strings.Join(i18n.Available(), "/"), s.currentLang()),
	}
	footer := []string{
		s.theme.Muted("  " + terminal.FitWidth(s.t("login.footer"), cw-2)),
	}
	if clear {
		s.renderPage(header, body, footer, instant)
		return
	}
	s.renderPageBody(header, body, footer, 6, instant)
}

func (s *sessionState) authenticateInteractive(pretypedUsername string) (bool, error) {
	uname := strings.ToLower(strings.TrimSpace(pretypedUsername))
	if uname == "" {
		rawID, err := s.lr.ReadLine(s.theme.Prompt(s.t("login.member_id_prompt")))
		if err != nil {
			return false, err
		}
		uname = strings.ToLower(strings.TrimSpace(rawID))
		if uname == "" {
			s.setFlash(s.theme.Muted(s.t("login.member_cancelled")))
			return false, nil
		}
	}

	if s.app.AuthGuard != nil {
		if blocked, rem := s.app.AuthGuard.CheckBlocked(s.ctx.IPHash, uname); blocked {
			secs := int(rem.Seconds()) + 1
			s.writeln("")
			s.writeln(s.theme.Error(fmt.Sprintf("[보안 잠금] 반복된 로그인 실패로 차단되었습니다. (약 %d초 후 재시도)", secs)))
			return false, errAuthLocked
		}
	}

	pw, err := s.lr.ReadPassword(s.theme.Prompt(s.t("login.member_pw_prompt")))
	if err != nil {
		return false, err
	}
	u, authErr := s.app.Store.AuthenticateUser(uname, pw)
	if authErr != nil {
		if lockErr := s.recordAuthFailure(uname); lockErr != nil {
			return false, lockErr
		}
		return false, nil
	}

	s.recordAuthSuccess(uname)
	s.applyMemberUser(u)
	s.recordAudit("login", "session", 0)
	s.setFlash(s.theme.Success(s.t("login.welcome_user", s.nickname, s.username)))
	return true, nil
}

func (s *sessionState) handleLinkCode(arg string) (bool, error) {
	if s.ctx.PubKeyFP == "" {
		s.setFlash(s.theme.Error("[안내] 기기 연동에는 PC의 SSH 공개키가 필요합니다. (로컬에서 ssh-keygen -t ed25519)"))
		return false, nil
	}
	if s.app.AuthGuard != nil {
		if blocked, rem := s.app.AuthGuard.CheckBlocked(s.ctx.IPHash, ""); blocked {
			s.writeln("")
			s.writeln(s.theme.Error(fmt.Sprintf("[보안 잠금] 반복된 인증 실패로 차단되었습니다. (약 %d초 후 재시도)", int(rem.Seconds())+1)))
			return false, errAuthLocked
		}
	}

	code := strings.TrimSpace(arg)
	if code == "" {
		raw, err := s.lr.ReadLine(s.theme.Prompt("연동 코드 (예: XXXX-XXXX) >> "))
		if err != nil {
			return false, err
		}
		code = strings.TrimSpace(raw)
		if code == "" {
			return false, nil
		}
	}

	u, dev, err := s.app.Store.ConsumeDeviceLinkCode(code, s.ctx.PubKeyFP, "연동 PC")
	if err != nil {
		if errors.Is(err, store.ErrDeviceAlreadyBound) {
			s.setFlash(s.theme.Error("[연동 실패] " + err.Error()))
			return false, nil
		}
		if lockErr := s.recordAuthFailure(""); lockErr != nil {
			return false, lockErr
		}
		return false, nil
	}

	s.recordAuthSuccess("")
	s.applyMemberUser(u)
	s.recordAudit("login", "session", 0)
	s.setFlash(s.theme.Success(fmt.Sprintf("PC 연동 완료! %s (@%s)님으로 로그인되었습니다. [PC: %s]",
		s.nickname, s.username, dev.Label)))
	return true, nil
}

func (s *sessionState) runLogin(clearInitial bool) (bool, error) {
	s.renderLoginScreen(clearInitial, false)

	for {
		raw, err := s.lr.ReadLine(s.theme.Prompt(s.t("login.input_prompt")))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				s.renderLoginScreen(true, true)
				continue
			}
			return false, err
		}
		cmd := strings.TrimSpace(raw)
		lower := strings.ToLower(cmd)

		if lower == "lang" || strings.HasPrefix(lower, "lang ") {
			arg := ""
			if len(cmd) > 5 {
				arg = cmd[5:]
			}
			if err := s.handleLangCommand(arg); err != nil {
				if errors.Is(err, terminal.ErrResized) {
					s.renderLoginScreen(true, true)
					continue
				}
				return false, err
			}
			s.renderLoginScreen(true, false)
			continue
		}

		if lower == "link" || strings.HasPrefix(lower, "link ") {
			arg := ""
			if len(cmd) > 5 {
				arg = cmd[5:]
			}
			ok, err := s.handleLinkCode(arg)
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					s.renderLoginScreen(true, true)
					continue
				}
				return false, err
			}
			if ok {
				return true, nil
			}
			s.renderLoginScreen(true, false)
			continue
		}

		switch lower {
		case "x", "quit", "exit":
			return false, nil
		case "policy":
			if err := s.showPolicy(true); err != nil {
				return false, err
			}
			s.renderLoginScreen(true, false)
			continue
		case "", "guest":
			defaultNick := fmt.Sprintf("익명(%s)", moderation.ShortID(s.ctx.IPHash))
			nickInput, err := s.lr.ReadLine(s.theme.Prompt(s.t("login.guest_nick_prompt", defaultNick)))
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					s.renderLoginScreen(true, true)
					continue
				}
				return false, err
			}
			nick := terminal.SanitizeLine(nickInput, 24)
			if nick == "" {
				nick = defaultNick
			}
			s.isGuest = true
			s.userID = 0
			s.username = ""
			s.nickname = nick
			s.recordAudit("login", "session", 0)
			s.setFlash(s.theme.Success(s.t("login.guest_welcome", s.nickname)))
			return true, nil

		case "join":
			if ok, err := s.handleRegister(); err != nil {
				if errors.Is(err, terminal.ErrResized) {
					s.renderLoginScreen(true, true)
					continue
				}
				return false, err
			} else if ok {
				s.recordAudit("login", "session", 0)
				return true, nil
			}
			s.renderLoginScreen(true, false)

		case "login":
			ok, err := s.authenticateInteractive("")
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					s.renderLoginScreen(true, true)
					continue
				}
				return false, err
			}
			if ok {
				return true, nil
			}
			s.renderLoginScreen(true, false)

		default:
			ok, err := s.authenticateInteractive(lower)
			if err != nil {
				return false, err
			}
			if ok {
				return true, nil
			}
			s.renderLoginScreen(true, false)
		}
	}
}

func (s *sessionState) handleRegister() (bool, error) {
	cw, _ := s.termSize()
	s.clearScreen()
	s.writeln(s.theme.Header(s.t("login.join_title")))
	s.writeln(s.theme.Divider(cw))

	idInput, err := s.lr.ReadLine(s.theme.Prompt(s.t("login.join_id_prompt")))
	if err != nil {
		return false, err
	}
	pw, err := s.lr.ReadPassword(s.theme.Prompt(s.t("login.join_pw_prompt")))
	if err != nil {
		return false, err
	}
	nick, err := s.lr.ReadLine(s.theme.Prompt(s.t("login.join_nick_prompt")))
	if err != nil {
		return false, err
	}

	preLang := s.currentLang()
	u, regErr := s.app.Store.RegisterUser(idInput, pw, nick)
	if regErr != nil {
		s.setFlash(s.theme.Error("[가입 실패] " + regErr.Error()))
		return false, nil
	}
	if preLang != "" && preLang != u.Lang {
		_ = s.app.Store.UpdateLang(u.ID, preLang)
		u.Lang = preLang
	}

	s.applyMemberUser(u)
	bindNote := ""
	if s.ctx.PubKeyFP != "" {
		if _, bindErr := s.app.Store.BindDevice(u.ID, s.ctx.PubKeyFP, "기본 PC"); bindErr == nil {
			bindNote = " [현재 PC 자동 등록됨]"
		} else if errors.Is(bindErr, store.ErrDeviceAlreadyBound) {
			bindNote = " [참고: 이 PC 키는 이미 다른 계정에 등록되어 있음]"
		}
	}
	s.setFlash(s.theme.Success(s.t("login.join_success",
		s.nickname, s.username, bindNote)))
	return true, nil
}

func (s *sessionState) voterKey() string {
	if !s.isGuest && s.userID > 0 {
		return fmt.Sprintf("u:%d", s.userID)
	}
	return "ip:" + s.ctx.IPHash
}

func (s *sessionState) renderMainMenu(instant bool) {
	cw, h := s.termSize()
	onlineCount := 1
	if s.ctx.Registry != nil {
		onlineCount = len(s.ctx.Registry.List())
	}
	identityLabel := "guest"
	if !s.isGuest {
		identityLabel = "@" + s.username
	}
	adminBadge := ""
	if s.isAdmin() {
		adminBadge = " " + s.theme.Success(s.t("plaza.admin_badge"))
	}
	dmBadge := ""
	dmShortBadge := ""
	if !s.isGuest && s.userID > 0 && s.app != nil && s.app.Store != nil {
		if unread, err := s.app.Store.CountUnreadMessages(s.userID); err == nil && unread > 0 {
			dmBadge = "  |  " + s.theme.Accent(s.t("plaza.unread_dm", unread))
			dmShortBadge = " | " + s.theme.Accent(s.t("plaza.unread_dm_short", unread))
		}
	}

	statusLine := s.t("plaza.status_cols",
		s.theme.Accent(s.nickname), s.theme.Muted(identityLabel), adminBadge, onlineCount, dmBadge, cw+1)
	if cw < 52 {
		statusLine = s.t("plaza.status_narrow",
			s.theme.Accent(terminal.FitWidth(s.nickname, 12)),
			s.theme.Muted(terminal.FitWidth(identityLabel, 10)),
			adminBadge, onlineCount, dmShortBadge, cw+1)
	} else if dmBadge == "" {
		statusLine = s.t("plaza.status_screen",
			s.theme.Accent(s.nickname), s.theme.Muted(identityLabel), adminBadge, onlineCount, cw+1)
	}
	header := []string{
		s.bannerLine(s.t("plaza.banner"), cw),
		statusLine,
		s.theme.Divider(cw),
	}

	var body []string
	if cw >= 64 {
		body = []string{
			s.t("plaza.menu_row1_wide"),
			s.t("plaza.menu_row2_wide"),
			s.t("plaza.menu_row3_wide"),
		}
	} else {
		body = []string{
			s.t("plaza.menu_1"),
			s.t("plaza.menu_2"),
			s.t("plaza.menu_3"),
			s.t("plaza.menu_4"),
			s.t("plaza.menu_5"),
			s.t("plaza.menu_6"),
		}
	}

	if s.isAdmin() {
		body = append(body, s.theme.Accent(s.t("plaza.menu_admin")))
	}

	authAction := "login"
	if !s.isGuest {
		authAction = "logout"
	}
	cmdLine := s.t("plaza.cmd_wide", authAction)
	if s.isAdmin() {
		cmdLine = s.t("plaza.cmd_admin", authAction)
	}
	footer := []string{
		s.theme.Muted("  " + terminal.FitWidth(cmdLine, cw-2)),
	}

	// Reserve 4 bottom lines (divider + footer + optional flash + prompt).
	feedBudget := h - len(header) - len(body) - len(footer) - 4
	if feedLines := s.buildPlazaFeedLines(cw, feedBudget); len(feedLines) > 0 {
		body = append(body, feedLines...)
	}

	s.renderPage(header, body, footer, instant)
}

func (s *sessionState) buildPlazaFeedLines(cw, budget int) []string {
	if budget < 3 || s.app == nil || s.app.Store == nil {
		return nil
	}
	hot, errHot := s.app.Store.ListHotPosts(3)
	recentAll, errRecent := s.app.Store.ListRecentPosts(10)
	if errHot != nil && errRecent != nil {
		return nil
	}

	hotIDs := make(map[int64]struct{}, len(hot))
	for _, p := range hot {
		hotIDs[p.ID] = struct{}{}
	}
	var recent []store.Post
	for _, p := range recentAll {
		if _, dup := hotIDs[p.ID]; !dup {
			recent = append(recent, p)
		}
	}
	if len(hot) == 0 && len(recent) == 0 {
		return nil
	}

	lines := []string{""}
	avail := budget - 1

	if len(hot) > 0 && avail >= 2 {
		maxHot := len(hot)
		if maxHot > 3 {
			maxHot = 3
		}
		if len(recent) > 0 && avail >= 4 && maxHot > avail-3 {
			maxHot = avail - 3
		}
		if maxHot > avail-1 {
			maxHot = avail - 1
		}
		if maxHot > 0 {
			hotTitle := s.t("plaza.feed_hot_wide")
			if cw < 60 {
				hotTitle = s.t("plaza.feed_hot_short")
			}
			lines = append(lines, s.theme.Accent(terminal.FitWidth(hotTitle, cw)))
			for i := 0; i < maxHot; i++ {
				lines = append(lines, s.formatPlazaPostLine(hot[i], cw))
			}
			avail -= 1 + maxHot
		}
	}

	if len(recent) > 0 && avail >= 2 {
		maxRecent := len(recent)
		if maxRecent > 6 {
			maxRecent = 6
		}
		if maxRecent > avail-1 {
			maxRecent = avail - 1
		}
		if maxRecent > 0 {
			lines = append(lines, s.theme.Accent(s.t("plaza.feed_recent")))
			for i := 0; i < maxRecent; i++ {
				lines = append(lines, s.formatPlazaPostLine(recent[i], cw))
			}
		}
	}

	if len(lines) <= 1 {
		return nil
	}
	return lines
}

func (s *sessionState) formatPlazaPostLine(p store.Post, cw int) string {
	slug := terminal.FitWidth(p.ChannelSlug, 10)
	prefix := fmt.Sprintf("  #%-3d [/%s] ", p.ID, slug)
	if cw < 50 {
		prefix = fmt.Sprintf("  #%-3d /%s ", p.ID, terminal.FitWidth(p.ChannelSlug, 6))
	}
	stats := ""
	if p.CommentCount > 0 {
		stats += fmt.Sprintf(" [%d]", p.CommentCount)
	}
	if p.LikeCount > 0 {
		stats += fmt.Sprintf(" ★%d", p.LikeCount)
	}
	suffix := stats
	if cw >= 72 && p.AuthorNick != "" {
		suffix += " · " + terminal.FitWidth(p.AuthorNick, 14)
	}

	title := p.Title
	if p.IsNotice {
		title = "[공지] " + title
	}
	availTitle := cw - runewidth.StringWidth(prefix) - runewidth.StringWidth(suffix)
	if availTitle < 10 && cw >= 72 {
		suffix = stats
		availTitle = cw - runewidth.StringWidth(prefix) - runewidth.StringWidth(suffix)
	}
	if availTitle < 6 {
		availTitle = 6
	}
	fittedTitle := terminal.FitWidth(title, availTitle)
	if suffix != "" {
		return prefix + fittedTitle + s.theme.Muted(suffix)
	}
	return prefix + fittedTitle
}

func (s *sessionState) openPostByID(postID int64) (bool, error) {
	post, err := s.app.Store.GetPostByID(postID)
	if err != nil {
		s.setFlash(s.theme.Error(fmt.Sprintf("[오류] #%d 게시글을 찾을 수 없습니다.", postID)))
		return false, nil
	}
	ch, err := s.app.Store.GetChannelByID(post.ChannelID)
	if err != nil {
		s.setFlash(s.theme.Error("[오류] 게시글의 채널 정보를 찾을 수 없습니다."))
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
	s.syncRegistry("#" + ch.Slug)
	return s.viewPost(&ch, role, post.ID)
}

func (s *sessionState) runMainMenu() bool {
	activeView := "menu"
	lastSearchKW := ""
	lastPostKW := ""

	renderActive := func(instant bool) {
		switch activeView {
		case "channels":
			s.showChannelList(instant)
		case "search":
			s.renderSearchResults(lastSearchKW, instant)
		case "post_search":
			s.renderPostSearchResults(lastPostKW, instant)
		case "my":
			s.renderMyActivity(instant)
		case "online":
			s.showOnlineUsers(instant)
		case "help":
			s.showHelp(instant)
		case "policy":
			_ = s.showPolicy(false, instant)
		default:
			activeView = "menu"
			s.renderMainMenu(instant)
		}
	}

	renderActive(false)

	for {
		raw, err := s.lr.ReadLine(s.theme.Prompt(s.t("plaza.prompt")))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				renderActive(true)
				continue
			}
			if errors.Is(err, terminal.ErrInterrupted) {
				terminal.PlayDisconnect(s.rw, s.theme)
			}
			return false
		}
		cmd := strings.TrimSpace(raw)
		if cmd == "" {
			continue
		}
		lower := strings.ToLower(cmd)

		handleSubFlow := func(exitNow bool, err error) bool {
			if err != nil {
				if errors.Is(err, terminal.ErrInterrupted) {
					terminal.PlayDisconnect(s.rw, s.theme)
				}
				return true
			}
			if exitNow {
				terminal.PlayDisconnect(s.rw, s.theme)
				return true
			}
			s.syncRegistry("메인 광장")
			activeView = "menu"
			s.renderMainMenu(false)
			return false
		}

		if lower == "lang" || strings.HasPrefix(lower, "lang ") {
			arg := ""
			if len(cmd) > 5 {
				arg = cmd[5:]
			}
			if err := s.handleLangCommand(arg); err != nil {
				if errors.Is(err, terminal.ErrResized) {
					renderActive(true)
					continue
				}
				if errors.Is(err, terminal.ErrInterrupted) {
					terminal.PlayDisconnect(s.rw, s.theme)
				}
				return false
			}
			renderActive(false)
			continue
		}

		if strings.HasPrefix(lower, "go ") {
			slug := strings.TrimSpace(cmd[3:])
			exitNow, err := s.enterChannel(slug)
			if handleSubFlow(exitNow, err) {
				return false
			}
			continue
		}

		if lower == "find" || strings.HasPrefix(lower, "find ") {
			kw := ""
			if len(cmd) > 5 {
				kw = strings.TrimSpace(cmd[5:])
			} else {
				rawKW, err := s.lr.ReadLine(s.theme.Prompt(s.t("search.post_prompt")))
				if err != nil {
					if errors.Is(err, terminal.ErrResized) {
						renderActive(true)
						continue
					}
					if errors.Is(err, terminal.ErrInterrupted) {
						terminal.PlayDisconnect(s.rw, s.theme)
					}
					return false
				}
				kw = strings.TrimSpace(rawKW)
			}
			if kw == "" {
				renderActive(false)
				continue
			}
			lastPostKW = kw
			activeView = "post_search"
			s.renderPostSearchResults(lastPostKW, false)
			continue
		}

		if lower == "room" || strings.HasPrefix(lower, "room ") {
			arg := ""
			if len(cmd) > 5 {
				arg = strings.TrimSpace(cmd[5:])
			}
			exitNow, err := s.openPrivateRoomCommand(arg)
			if handleSubFlow(exitNow, err) {
				return false
			}
			continue
		}

		if lower == "chat" || strings.HasPrefix(lower, "chat ") {
			if len(cmd) <= 5 {
				s.setFlash(s.theme.Muted("[안내] 1:1 방은 'chat @회원ID', 비밀방은 'room', 전체 광장은 '4' 를 입력하세요."))
				renderActive(false)
				continue
			}
			target := strings.TrimSpace(cmd[5:])
			exitNow, err := s.openDirectChatCommand(target)
			if handleSubFlow(exitNow, err) {
				return false
			}
			continue
		}

		if strings.HasPrefix(lower, "msg ") || strings.HasPrefix(lower, "dm ") {
			arg := strings.TrimSpace(cmd[strings.IndexByte(cmd, ' ')+1:])
			s.quickSendDM(arg)
			renderActive(false)
			continue
		}

		if strings.HasPrefix(lower, "#") || lower == "read" || strings.HasPrefix(lower, "read ") {
			var rawID string
			if strings.HasPrefix(lower, "#") {
				rawID = strings.TrimSpace(cmd[1:])
			} else if len(cmd) > 4 {
				rawID = strings.TrimSpace(cmd[4:])
			}
			postID, numErr := strconv.ParseInt(rawID, 10, 64)
			if numErr != nil || postID <= 0 {
				s.setFlash(s.theme.Error("[안내] #<글번호> 또는 read <글번호> 형식으로 입력하세요. (예: #2)"))
				renderActive(false)
				continue
			}
			exitNow, err := s.openPostByID(postID)
			if handleSubFlow(exitNow, err) {
				return false
			}
			continue
		}

		switch lower {
		case "0":
			if !s.isAdmin() {
				s.setFlash(s.theme.Error(s.t("common.admin_only")))
				renderActive(false)
				continue
			}
			if err := s.runAdminConsole(); err != nil {
				if errors.Is(err, terminal.ErrInterrupted) {
					terminal.PlayDisconnect(s.rw, s.theme)
				}
				return false
			}
			activeView = "menu"
			s.renderMainMenu(false)
		case "1":
			activeView = "channels"
			s.showChannelList(false)
		case "2":
			kw, err := s.promptChannelSearch()
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					renderActive(true)
					continue
				}
				if errors.Is(err, terminal.ErrInterrupted) {
					terminal.PlayDisconnect(s.rw, s.theme)
				}
				return false
			}
			lastSearchKW = kw
			activeView = "search"
			s.renderSearchResults(lastSearchKW, false)
		case "3":
			slug, err := s.createChannelFlow()
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					renderActive(true)
					continue
				}
				if errors.Is(err, terminal.ErrInterrupted) {
					terminal.PlayDisconnect(s.rw, s.theme)
				}
				return false
			}
			if slug != "" {
				exitNow, err := s.enterChannel(slug)
				if err != nil {
					if errors.Is(err, terminal.ErrInterrupted) {
						terminal.PlayDisconnect(s.rw, s.theme)
					}
					return false
				}
				if exitNow {
					terminal.PlayDisconnect(s.rw, s.theme)
					return false
				}
				s.syncRegistry("메인 광장")
			}
			activeView = "menu"
			s.renderMainMenu(false)
		case "4":
			exitNow, err := s.runChatRoom("plaza", "전체 실시간 광장")
			if err != nil {
				if errors.Is(err, terminal.ErrInterrupted) {
					terminal.PlayDisconnect(s.rw, s.theme)
				}
				return false
			}
			if exitNow {
				terminal.PlayDisconnect(s.rw, s.theme)
				return false
			}
			s.syncRegistry("메인 광장")
			activeView = "menu"
			s.renderMainMenu(false)
		case "5":
			activeView = "online"
			s.showOnlineUsers(false)
		case "6":
			if err := s.runSettings(); err != nil {
				if errors.Is(err, terminal.ErrInterrupted) {
					terminal.PlayDisconnect(s.rw, s.theme)
				}
				return false
			}
			activeView = "menu"
			s.renderMainMenu(false)
		case "my":
			if s.isGuest || s.userID <= 0 {
				s.setFlash(s.theme.Error(s.t("common.member_only_my")))
				renderActive(false)
				continue
			}
			activeView = "my"
			s.renderMyActivity(false)
		case "dm", "msg":
			exitNow, err := s.openDirectMessages()
			if handleSubFlow(exitNow, err) {
				return false
			}
		case "login":
			if !s.isGuest {
				s.setFlash(s.theme.Muted(s.t("login.already_logged_in", s.username)))
				activeView = "menu"
				s.renderMainMenu(false)
				continue
			}
			ok, err := s.authenticateInteractive("")
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					renderActive(true)
					continue
				}
				if errors.Is(err, terminal.ErrInterrupted) || errors.Is(err, errAuthLocked) {
					terminal.PlayDisconnect(s.rw, s.theme)
				}
				return false
			}
			if ok {
				s.syncRegistry("메인 광장")
			}
			activeView = "menu"
			s.renderMainMenu(false)
		case "logout":
			return true
		case "t":
			activeView = "menu"
			s.renderMainMenu(false)
		case "policy":
			activeView = "policy"
			_ = s.showPolicy(false, false)
		case "/admin":
			if !s.isAdmin() {
				s.setFlash(s.theme.Error(s.t("common.admin_only")))
				activeView = "menu"
				s.renderMainMenu(false)
				continue
			}
			if err := s.runAdminConsole(); err != nil {
				if errors.Is(err, terminal.ErrInterrupted) {
					terminal.PlayDisconnect(s.rw, s.theme)
				}
				return false
			}
			activeView = "menu"
			s.renderMainMenu(false)
		case "h", "help", "?":
			activeView = "help"
			s.showHelp(false)
		case "x", "quit", "exit":
			terminal.PlayDisconnect(s.rw, s.theme)
			return false
		default:
			s.setFlash(s.theme.Error(s.t("common.unknown_cmd")))
			activeView = "menu"
			s.renderMainMenu(false)
		}
	}
}

func (s *sessionState) showChannelList(instant bool) {
	channels, err := s.app.Store.ListChannels()
	if err != nil {
		s.setFlash(s.theme.Error("[오류] 채널 목록을 불러오지 못했습니다: " + err.Error()))
		s.renderMainMenu(instant)
		return
	}
	cw, h := s.termSize()
	header := []string{
		s.bannerLine(s.t("channel.list_title"), cw),
		s.theme.Divider(cw),
	}
	var body []string
	for i, ch := range channels {
		body = append(body, s.formatChannelRow(i+1, ch, cw))
	}
	body = fitVisibleBody(body, h-6)
	footer := []string{
		s.theme.Muted("  " + terminal.FitWidth(s.t("common.back_footer"), cw-2)),
	}
	s.renderPage(header, body, footer, instant)
}

func (s *sessionState) formatChannelRow(index int, ch store.Channel, cw int) string {
	if cw < 60 {
		nameBudget := cw - 22
		if nameBudget < 8 {
			nameBudget = 8
		}
		return fmt.Sprintf("  %d. %s %s (%d)",
			index,
			terminal.FitWidth(ch.Name, nameBudget),
			s.theme.Accent("/"+terminal.FitWidth(ch.Slug, 10)),
			ch.PostCount,
		)
	}
	descBudget := cw - 48
	if descBudget < 10 {
		descBudget = 10
	}
	return fmt.Sprintf("  %2d. %s (%s) [글 %d] %s - %s",
		index,
		terminal.PadRight(ch.Name, 14),
		s.theme.Accent("/"+terminal.PadRight(ch.Slug, 10)),
		ch.PostCount,
		s.theme.Muted("[주딱:@"+ch.OwnerUsername+"]"),
		terminal.FitWidth(ch.Description, descBudget),
	)
}

func (s *sessionState) promptChannelSearch() (string, error) {
	cw, _ := s.termSize()
	s.renderPage(
		[]string{s.bannerLine("  === 채널 검색 ===", cw), s.theme.Divider(cw)},
		[]string{"  검색할 채널 이름, ID(/slug), 또는 소개 키워드를 입력하세요."},
		[]string{s.theme.Muted("  Enter만 누르면 전체 채널 목록이 표시됩니다.")},
		false,
	)
	return s.lr.ReadLine(s.theme.Prompt(s.t("channel.search_prompt")))
}

func (s *sessionState) renderSearchResults(kw string, instant bool) {
	results, err := s.app.Store.SearchChannels(kw)
	if err != nil {
		s.setFlash(s.theme.Error("[오류] 검색 실패: " + err.Error()))
		s.renderMainMenu(instant)
		return
	}
	cw, h := s.termSize()
	header := []string{
		s.bannerLine(s.t("channel.search_title", len(results)), cw),
		s.theme.Divider(cw),
	}
	var body []string
	if len(results) == 0 {
		body = append(body, s.theme.Muted(s.t("channel.search_empty")))
	} else {
		for i, ch := range results {
			body = append(body, s.formatChannelRow(i+1, ch, cw))
		}
	}
	body = fitVisibleBody(body, h-6)
	footer := []string{
		s.theme.Muted("  " + terminal.FitWidth(s.t("common.back_footer"), cw-2)),
	}
	s.renderPage(header, body, footer, instant)
}

func (s *sessionState) createChannelFlow() (string, error) {
	if s.isGuest {
		s.setFlash(s.theme.Error(s.t("common.member_only_ch")))
		return "", nil
	}

	cw, _ := s.termSize()
	s.clearScreen()
	s.writeln(s.theme.Divider(cw))
	s.writeln(s.theme.Header(s.t("channel.create_title")))
	s.writeln(s.theme.Divider(cw))

	slug, err := s.lr.ReadLine(s.theme.Prompt("채널 ID (영문소문자/숫자/-/_ 2~20자) >> "))
	if err != nil {
		return "", err
	}
	name, err := s.lr.ReadLine(s.theme.Prompt("채널 이름 (예: 야구갤러리) >> "))
	if err != nil {
		return "", err
	}
	desc, err := s.lr.ReadLine(s.theme.Prompt("한 줄 소개 >> "))
	if err != nil {
		return "", err
	}

	ch, createErr := s.app.Store.CreateChannel(slug, name, desc, s.userID)
	if createErr != nil {
		s.setFlash(s.theme.Error("[개설 실패] " + createErr.Error()))
		return "", nil
	}

	msg := fmt.Sprintf("'%s' (/%s) 채널이 개설되었습니다! [주딱: @%s]", ch.Name, ch.Slug, ch.OwnerUsername)
	s.writeln(s.theme.Success(msg))

	jump, err := s.lr.ReadLine(s.theme.Prompt("지금 바로 입장하시겠습니까? (y/n) >> "))
	if err != nil {
		return "", err
	}
	if strings.EqualFold(strings.TrimSpace(jump), "y") {
		return ch.Slug, nil
	}
	s.setFlash(s.theme.Success(msg))
	return "", nil
}

func (s *sessionState) showOnlineUsers(instant bool) {
	cw, h := s.termSize()
	header := []string{
		s.bannerLine(s.t("online.title"), cw),
		s.theme.Divider(cw),
	}
	var body []string
	if s.ctx.Registry == nil {
		body = append(body, s.theme.Muted(s.t("online.unavailable")))
	} else {
		list := s.ctx.Registry.List()
		for i, u := range list {
			kind := "guest"
			if !u.IsGuest && u.Username != "" {
				kind = "@" + u.Username
			}
			elapsed := time.Since(u.ConnectedAt).Truncate(time.Second)
			body = append(body, fmt.Sprintf("  %2d. %s %s  위치: %s (%s)",
				i+1,
				terminal.PadRight(u.Nickname, 14),
				terminal.PadRight("("+kind+")", 12),
				terminal.PadRight(u.Location, 16),
				elapsed,
			))
		}
	}
	body = fitVisibleBody(body, h-6)
	footer := []string{
		s.theme.Muted("  " + terminal.FitWidth(s.t("common.back_footer"), cw-2)),
	}
	s.renderPage(header, body, footer, instant)
}

func (s *sessionState) runSettings() error {
	instant := false
	for {
		cw, _ := s.termSize()
		_, modeLabel := terminal.NormalizeOutputMode(s.outputMode)
		langLabel := i18n.Label(s.currentLang())
		header := []string{
			s.bannerLine(s.t("settings.title"), cw),
			s.t("settings.status", s.nickname, s.theme.Label, modeLabel, langLabel),
			s.theme.Divider(cw),
		}
		body := []string{
			s.t("settings.menu_1"),
			s.t("settings.menu_2"),
			s.t("settings.menu_3"),
		}
		if !s.isGuest {
			body = append(body, s.t("settings.menu_4"))
		}
		body = append(body, s.t("settings.menu_5", langLabel))
		footerLine := s.t("settings.footer_guest")
		if !s.isGuest {
			footerLine = s.t("settings.footer_member")
		}
		footer := []string{
			s.theme.Muted(footerLine),
		}
		s.renderPage(header, body, footer, instant)
		instant = false

		raw, err := s.lr.ReadLine(s.theme.Prompt(s.t("settings.prompt")))
		if err != nil {
			if errors.Is(err, terminal.ErrResized) {
				instant = true
				continue
			}
			return err
		}
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "1":
			nick, err := s.lr.ReadLine(s.theme.Prompt(s.t("settings.nick_prompt")))
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return err
			}
			nick = terminal.SanitizeLine(nick, 24)
			if nick == "" {
				s.setFlash(s.theme.Error(s.t("settings.nick_empty")))
				continue
			}
			if !s.isGuest {
				if err := s.app.Store.UpdateNickname(s.userID, nick); err != nil {
					s.setFlash(s.theme.Error("변경 실패: " + err.Error()))
					continue
				}
			}
			s.nickname = nick
			s.syncRegistry("메인 광장")
			s.setFlash(s.theme.Success(s.t("settings.nick_done", s.nickname)))

		case "2":
			choice, err := s.lr.ReadLine(s.theme.Prompt(s.t("settings.theme_prompt")))
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return err
			}
			selected := terminal.ThemeBlue
			switch strings.TrimSpace(choice) {
			case "2", "green":
				selected = terminal.ThemeGreen
			case "3", "mono":
				selected = terminal.ThemeMono
			}
			s.theme = terminal.GetTheme(selected)
			if !s.isGuest {
				_ = s.app.Store.UpdateTheme(s.userID, s.theme.Name)
			}
			s.setFlash(s.theme.Success(s.t("settings.theme_done", s.theme.Label)))

		case "3":
			choice, err := s.lr.ReadLine(s.theme.Prompt(s.t("settings.output_prompt")))
			if err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return err
			}
			selected := terminal.OutputInstant
			if strings.TrimSpace(choice) == "2" || strings.EqualFold(strings.TrimSpace(choice), terminal.OutputDialup) {
				selected = terminal.OutputDialup
			}
			var label string
			s.outputMode, label = terminal.NormalizeOutputMode(selected)
			if !s.isGuest {
				_ = s.app.Store.UpdateOutputMode(s.userID, s.outputMode)
			}
			s.setFlash(s.theme.Success(s.t("settings.output_done", label)))

		case "4":
			if s.isGuest {
				s.setFlash(s.theme.Error(s.t("common.member_only_dev")))
				continue
			}
			if err := s.manageDevices(); err != nil {
				return err
			}

		case "5":
			if err := s.handleLangCommand(""); err != nil {
				if errors.Is(err, terminal.ErrResized) {
					instant = true
					continue
				}
				return err
			}

		case "b", "t", "":
			return nil
		default:
			s.setFlash(s.theme.Error(s.t("settings.invalid")))
		}
	}
}

func (s *sessionState) showHelp(instant bool) {
	cw, _ := s.termSize()
	header := []string{
		s.bannerLine(s.t("help.title"), cw),
		s.theme.Divider(cw),
	}
	body := []string{
		"  1 ~ 6          : 메인 메뉴 항목 선택",
		"  #<번호>        : 인기/최신/검색 글 바로 읽기 (예: #2, read 2)",
		"  find <키워드>  : 전체 게시글 제목/내용 검색 (채널 내에서도 가능)",
		"  my             : (회원) 내가 쓴 글 · 댓글 모아보기",
		"  dm             : (회원) 1:1 쪽지함 열기 (빠른 전송: msg <@ID> <내용>)",
		"  room [코드]    : 초대코드 비밀 대화방 개설 또는 입장 (비밀번호 선택)",
		"  chat <@회원ID> : (회원) 지정 상대와 1:1 실시간 대화방 입장",
		"  go <채널ID>    : 해당 채널로 즉시 이동 (예: go dev)",
		"  lang [코드]    : 언어 전환 (" + strings.Join(i18n.Available(), " / ") + ")",
		"  login / logout : 회원 로그인 / 로그아웃",
		"  policy         : 이용약관 · 개인정보처리방침 · 임시조치 안내",
		"  t              : 메인 광장 화면 다시 보기",
		"  h              : 도움말",
		"  x              : 모뎀 접속 종료 (NO CARRIER)",
	}
	if s.isAdmin() {
		body = append(body, s.theme.Accent("  /admin         : 서버 최고관리자 콘솔 (임시조치/전체차단/감사로그)"))
	}
	if !s.isGuest && s.username != "" {
		body = append(body, s.theme.Muted("  * 글 상세에서 'u'를 입력하면 게시글 추천/취소가 가능합니다."))
	}
	footer := []string{
		s.theme.Muted("  " + terminal.FitWidth("t(메인 광장) | find | my | dm | 1~6(메뉴) | go <채널ID> | x", cw-2)),
	}
	s.renderPage(header, body, footer, instant)
}

func (s *sessionState) renderPostSearchResults(keyword string, instant bool) {
	cw, h := s.termSize()
	results, err := s.app.Store.SearchPosts(0, keyword, 20)
	header := []string{
		s.bannerLine(s.t("search.post_title", terminal.FitWidth(keyword, 20), len(results)), cw),
		s.theme.Divider(cw),
	}
	var body []string
	if err != nil {
		body = append(body, s.theme.Error("  [오류] 검색 실패: "+err.Error()))
	} else if len(results) == 0 {
		body = append(body, s.theme.Muted(s.t("search.post_empty")))
	} else {
		for _, p := range results {
			body = append(body, s.formatPlazaPostLine(p, cw))
		}
	}
	footer := []string{
		s.theme.Muted("  " + terminal.FitWidth(s.t("search.post_footer"), cw-2)),
	}
	body = fitVisibleBody(body, h-len(header)-len(footer)-4)
	s.renderPage(header, body, footer, instant)
}

func (s *sessionState) renderMyActivity(instant bool) {
	cw, h := s.termSize()
	posts, errP := s.app.Store.ListPostsByUser(s.userID, 10)
	comments, errC := s.app.Store.ListCommentsByUser(s.userID, 10)
	header := []string{
		s.bannerLine(s.t("activity.title", s.nickname, s.username), cw),
		s.theme.Divider(cw),
	}
	var body []string
	if errP != nil || errC != nil {
		body = append(body, s.theme.Error("  [오류] 내 활동 조회 실패"))
	} else {
		body = append(body, s.theme.Accent(s.t("activity.posts_header", len(posts))))
		if len(posts) == 0 {
			body = append(body, s.theme.Muted(s.t("activity.posts_empty")))
		} else {
			for _, p := range posts {
				body = append(body, s.formatPlazaPostLine(p, cw))
			}
		}
		body = append(body, "")
		body = append(body, s.theme.Accent(s.t("activity.comments_header", len(comments))))
		if len(comments) == 0 {
			body = append(body, s.theme.Muted(s.t("activity.comments_empty")))
		} else {
			cmtBudget := cw - 24
			if cmtBudget < 10 {
				cmtBudget = 10
			}
			for _, c := range comments {
				body = append(body, fmt.Sprintf("  #%-3d [/%s] %s (%s)",
					c.PostID,
					terminal.FitWidth(c.ChannelSlug, 8),
					terminal.FitWidth(c.Body, cmtBudget),
					s.theme.Muted(c.CreatedAt.Format("01-02")),
				))
			}
		}
	}
	footer := []string{
		s.theme.Muted("  " + terminal.FitWidth("#<번호>(해당 글 바로 열기) | t(메인 광장) | dm(쪽지) | x(종료)", cw-2)),
	}
	body = fitVisibleBody(body, h-len(header)-len(footer)-4)
	s.renderPage(header, body, footer, instant)
}

func (s *sessionState) showPolicy(waitEnter bool, instantOpt ...bool) error {
	instant := len(instantOpt) > 0 && instantOpt[0]
	for {
		cw, _ := s.termSize()
		header := []string{
			s.bannerLine(s.t("policy.title"), cw),
			s.theme.Divider(cw),
		}
		var body []string
		body = append(body,
			"  1. 수집 항목 및 목적",
			"     - 회원: ID, 비밀번호(bcrypt 해시), 닉네임, 설정값, 등록 PC SSH 키 지문",
			"     - 비회원/공통: 악성 이용 방지용 IP 단방향 해시(HMAC-SHA256)",
			"  2. 접속 로그 보관 정책",
		)
		if s.app.AuditCipher != nil {
			for _, ln := range wrapText(fmt.Sprintf("- 관계 법령(통신비밀보호법 등) 및 수사 협조를 위해 작성·접속 IP를 AES-256 암호화 보관 후 %d일 경과 시 자동 파기합니다.", s.app.AuditRetentionDays), cw-6) {
				body = append(body, s.theme.Accent("     "+ln))
			}
		} else {
			body = append(body, s.theme.Muted("     - 본 서버는 원본 IP를 저장하지 않는 해시 전용 모드로 운영 중입니다."))
		}
		body = append(body, "  3. 권리침해 게시물 임시조치 (정보통신망법 제44조의2)")
		for _, ln := range wrapText("- 명예훼손·사생활 침해 등 권리침해 신고 시 운영자가 최대 30일간 임시조치(블라인드)할 수 있습니다.", cw-6) {
			body = append(body, "     "+ln)
		}
		body = append(body,
			"  4. 운영자 / 개인정보보호 및 권리침해 문의처",
			"     - 연락처: "+s.theme.Accent(s.app.OperatorContact),
		)

		if !waitEnter {
			footer := []string{s.theme.Muted("  t(메인 광장) | 1~6(메뉴) | x(종료)")}
			s.renderPage(header, body, footer, instant)
			return nil
		}

		footer := []string{s.theme.Muted(s.t("policy.wait_footer"))}
		s.renderPage(header, body, footer, instant)
		_, err := s.lr.ReadLine(s.theme.Prompt(s.t("common.press_enter")))
		if errors.Is(err, terminal.ErrResized) {
			instant = true
			continue
		}
		return err
	}
}
