package store

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"dialup-bbs/internal/i18n"
	"dialup-bbs/internal/terminal"
	"golang.org/x/crypto/bcrypt"
)

var dummyBcryptHash []byte

func init() {
	h, err := bcrypt.GenerateFromPassword([]byte("dummy-timing-guard-password"), bcrypt.DefaultCost)
	if err == nil {
		dummyBcryptHash = h
	}
}

// RegisterUser creates a new member account with a bcrypt password hash.
func (s *Store) RegisterUser(username, password, nickname string) (User, error) {
	uname := strings.ToLower(strings.TrimSpace(username))
	if !UsernamePattern.MatchString(uname) || ReservedLoginNames[uname] {
		return User{}, ErrInvalidUser
	}
	if len(password) < 4 {
		return User{}, ErrWeakPassword
	}
	nick := terminal.SanitizeLine(nickname, 24)
	if nick == "" {
		nick = uname
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, err
	}

	now := time.Now()
	nowStr := formatTime(now)

	res, err := s.db.Exec(
		`INSERT INTO users (username, password_hash, nickname, theme, output_mode, lang, created_at, last_seen_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		uname, string(hash), nick, terminal.ThemeBlue, terminal.OutputInstant, i18n.DefaultLang, nowStr, nowStr,
	)
	if err != nil {
		if isUniqueErr(err) {
			return User{}, ErrUserExists
		}
		return User{}, fmt.Errorf("register user: %w", err)
	}

	id, _ := res.LastInsertId()
	return User{
		ID:           id,
		Username:     uname,
		PasswordHash: string(hash),
		Nickname:     nick,
		Theme:        terminal.ThemeBlue,
		OutputMode:   terminal.OutputInstant,
		Lang:         i18n.DefaultLang,
		CreatedAt:    now,
		LastSeenAt:   now,
	}, nil
}

// AuthenticateUser verifies username and password and refreshes last_seen_at.
// It performs a dummy bcrypt comparison on missing/reserved accounts to mitigate timing enumeration.
func (s *Store) AuthenticateUser(username, password string) (User, error) {
	uname := strings.ToLower(strings.TrimSpace(username))
	if uname == "" || ReservedLoginNames[uname] {
		if len(dummyBcryptHash) > 0 {
			_ = bcrypt.CompareHashAndPassword(dummyBcryptHash, []byte(password))
		}
		return User{}, ErrInvalidAuth
	}

	u, err := s.GetUserByUsername(uname)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			if len(dummyBcryptHash) > 0 {
				_ = bcrypt.CompareHashAndPassword(dummyBcryptHash, []byte(password))
			}
			return User{}, ErrInvalidAuth
		}
		return User{}, err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		return User{}, ErrInvalidAuth
	}

	now := time.Now()
	_, _ = s.db.Exec(`UPDATE users SET last_seen_at = ? WHERE id = ?`, formatTime(now), u.ID)
	u.LastSeenAt = now
	return u, nil
}

// GetUserByID fetches a registered user by numeric ID.
func (s *Store) GetUserByID(userID int64) (User, error) {
	var u User
	var createdStr, seenStr string
	err := s.db.QueryRow(
		`SELECT id, username, password_hash, nickname, theme, output_mode, lang, created_at, last_seen_at
		 FROM users WHERE id = ?`,
		userID,
	).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Nickname, &u.Theme, &u.OutputMode, &u.Lang, &createdStr, &seenStr)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrUserNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("get user by id: %w", err)
	}
	u.CreatedAt = parseTime(createdStr)
	u.LastSeenAt = parseTime(seenStr)
	return u, nil
}

// GetUserByUsername fetches a registered user by lowercase username.
func (s *Store) GetUserByUsername(username string) (User, error) {
	uname := strings.ToLower(strings.TrimSpace(username))
	var u User
	var createdStr, seenStr string
	err := s.db.QueryRow(
		`SELECT id, username, password_hash, nickname, theme, output_mode, lang, created_at, last_seen_at
		 FROM users WHERE username = ?`,
		uname,
	).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Nickname, &u.Theme, &u.OutputMode, &u.Lang, &createdStr, &seenStr)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrUserNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("get user: %w", err)
	}
	u.CreatedAt = parseTime(createdStr)
	u.LastSeenAt = parseTime(seenStr)
	return u, nil
}

// UpdateNickname updates a registered user's display nickname.
func (s *Store) UpdateNickname(userID int64, nickname string) error {
	nick := terminal.SanitizeLine(nickname, 24)
	if nick == "" {
		return ErrInvalidField
	}
	res, err := s.db.Exec(`UPDATE users SET nickname = ? WHERE id = ?`, nick, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrUserNotFound
	}
	return nil
}

// UpdateTheme updates a registered user's ANSI theme preference.
func (s *Store) UpdateTheme(userID int64, theme string) error {
	normalized := terminal.GetTheme(theme).Name
	res, err := s.db.Exec(`UPDATE users SET theme = ? WHERE id = ?`, normalized, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrUserNotFound
	}
	return nil
}

// UpdateOutputMode updates a registered user's preferred text output mode.
func (s *Store) UpdateOutputMode(userID int64, mode string) error {
	normalized, _ := terminal.NormalizeOutputMode(mode)
	res, err := s.db.Exec(`UPDATE users SET output_mode = ? WHERE id = ?`, normalized, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrUserNotFound
	}
	return nil
}

// UpdateLang updates a registered user's preferred UI language.
func (s *Store) UpdateLang(userID int64, lang string) error {
	normalized := i18n.Normalize(lang)
	res, err := s.db.Exec(`UPDATE users SET lang = ? WHERE id = ?`, normalized, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrUserNotFound
	}
	return nil
}

// GetUserByPubKeyFP looks up the owner account bound to an SSH public key fingerprint.
func (s *Store) GetUserByPubKeyFP(fp string) (User, Device, error) {
	cleanFP := strings.TrimSpace(fp)
	if cleanFP == "" {
		return User{}, Device{}, ErrDeviceNotFound
	}
	var (
		u                     User
		d                     Device
		uCreated, uSeen       string
		dCreated, dLastUsed   string
	)
	err := s.db.QueryRow(`
		SELECT u.id, u.username, u.password_hash, u.nickname, u.theme, u.output_mode, u.lang, u.created_at, u.last_seen_at,
		       d.id, d.user_id, d.pubkey_fp, d.label, d.created_at, d.last_used_at
		FROM user_devices d
		JOIN users u ON u.id = d.user_id
		WHERE d.pubkey_fp = ?
	`, cleanFP).Scan(
		&u.ID, &u.Username, &u.PasswordHash, &u.Nickname, &u.Theme, &u.OutputMode, &u.Lang, &uCreated, &uSeen,
		&d.ID, &d.UserID, &d.PubKeyFP, &d.Label, &dCreated, &dLastUsed,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, Device{}, ErrDeviceNotFound
	}
	if err != nil {
		return User{}, Device{}, err
	}
	now := time.Now()
	nowStr := formatTime(now)
	_, _ = s.db.Exec(`UPDATE user_devices SET last_used_at = ? WHERE id = ?`, nowStr, d.ID)
	_, _ = s.db.Exec(`UPDATE users SET last_seen_at = ? WHERE id = ?`, nowStr, u.ID)

	u.CreatedAt = parseTime(uCreated)
	u.LastSeenAt = now
	d.CreatedAt = parseTime(dCreated)
	d.LastUsedAt = now
	return u, d, nil
}

// BindDevice attaches an SSH public key fingerprint to userID (1 PC = 1 Account).
func (s *Store) BindDevice(userID int64, pubkeyFP, label string) (Device, error) {
	cleanFP := strings.TrimSpace(pubkeyFP)
	if cleanFP == "" {
		return Device{}, ErrInvalidField
	}
	cleanLabel := terminal.SanitizeLine(label, 32)
	if cleanLabel == "" {
		cleanLabel = "PC"
	}

	var existing Device
	var cStr, lStr string
	err := s.db.QueryRow(
		`SELECT id, user_id, pubkey_fp, label, created_at, last_used_at FROM user_devices WHERE pubkey_fp = ?`,
		cleanFP,
	).Scan(&existing.ID, &existing.UserID, &existing.PubKeyFP, &existing.Label, &cStr, &lStr)
	if err == nil {
		if existing.UserID != userID {
			return Device{}, ErrDeviceAlreadyBound
		}
		existing.CreatedAt = parseTime(cStr)
		existing.LastUsedAt = parseTime(lStr)
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Device{}, err
	}

	now := time.Now()
	nowStr := formatTime(now)
	res, err := s.db.Exec(
		`INSERT INTO user_devices (user_id, pubkey_fp, label, created_at, last_used_at) VALUES (?, ?, ?, ?, ?)`,
		userID, cleanFP, cleanLabel, nowStr, nowStr,
	)
	if err != nil {
		if isUniqueErr(err) {
			return Device{}, ErrDeviceAlreadyBound
		}
		return Device{}, err
	}
	id, _ := res.LastInsertId()
	return Device{
		ID:         id,
		UserID:     userID,
		PubKeyFP:   cleanFP,
		Label:      cleanLabel,
		CreatedAt:  now,
		LastUsedAt: now,
	}, nil
}

// ListUserDevices lists all PCs (SSH keys) bound to userID.
func (s *Store) ListUserDevices(userID int64) ([]Device, error) {
	rows, err := s.db.Query(
		`SELECT id, user_id, pubkey_fp, label, created_at, last_used_at
		 FROM user_devices WHERE user_id = ? ORDER BY id ASC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Device
	for rows.Next() {
		var d Device
		var cStr, lStr string
		if err := rows.Scan(&d.ID, &d.UserID, &d.PubKeyFP, &d.Label, &cStr, &lStr); err != nil {
			return nil, err
		}
		d.CreatedAt = parseTime(cStr)
		d.LastUsedAt = parseTime(lStr)
		out = append(out, d)
	}
	return out, rows.Err()
}

// UnbindDevice removes a PC binding owned by userID.
func (s *Store) UnbindDevice(userID, deviceID int64) error {
	res, err := s.db.Exec(`DELETE FROM user_devices WHERE id = ? AND user_id = ?`, deviceID, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDeviceNotFound
	}
	return nil
}

const linkCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// CreateDeviceLinkCode issues a 1-time XXXX-XXXX pairing code valid for ttl.
func (s *Store) CreateDeviceLinkCode(userID int64, ttl time.Duration) (string, time.Time, error) {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	now := time.Now()
	nowStr := formatTime(now)
	_, _ = s.db.Exec(`DELETE FROM device_link_codes WHERE expires_at <= ?`, nowStr)

	raw := make([]byte, 8)
	maxIdx := big.NewInt(int64(len(linkCodeAlphabet)))
	for i := range raw {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			return "", time.Time{}, err
		}
		raw[i] = linkCodeAlphabet[n.Int64()]
	}
	code := string(raw[:4]) + "-" + string(raw[4:])
	exp := now.Add(ttl)

	if _, err := s.db.Exec(
		`INSERT INTO device_link_codes (code, user_id, expires_at, created_at) VALUES (?, ?, ?, ?)`,
		code, userID, formatTime(exp), nowStr,
	); err != nil {
		return "", time.Time{}, err
	}
	return code, exp, nil
}

// ConsumeDeviceLinkCode atomically validates a 1-time link code and binds pubkeyFP to that account.
func (s *Store) ConsumeDeviceLinkCode(code, pubkeyFP, label string) (User, Device, error) {
	cleanFP := strings.TrimSpace(pubkeyFP)
	if cleanFP == "" {
		return User{}, Device{}, ErrInvalidField
	}
	norm := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))
	norm = strings.ReplaceAll(norm, " ", "")
	if len(norm) != 8 {
		return User{}, Device{}, ErrInvalidLinkCode
	}
	formattedCode := norm[:4] + "-" + norm[4:]

	cleanLabel := strings.TrimSpace(label)
	if cleanLabel == "" {
		cleanLabel = "연동 PC"
	}

	tx, err := s.db.Begin()
	if err != nil {
		return User{}, Device{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var userID int64
	var expStr string
	err = tx.QueryRow(`SELECT user_id, expires_at FROM device_link_codes WHERE code = ?`, formattedCode).Scan(&userID, &expStr)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, Device{}, ErrInvalidLinkCode
	}
	if err != nil {
		return User{}, Device{}, err
	}

	now := time.Now()
	if !now.Before(parseTime(expStr)) {
		_, _ = tx.Exec(`DELETE FROM device_link_codes WHERE code = ?`, formattedCode)
		_ = tx.Commit()
		return User{}, Device{}, ErrInvalidLinkCode
	}

	var existingID, existingUID int64
	err = tx.QueryRow(`SELECT id, user_id FROM user_devices WHERE pubkey_fp = ?`, cleanFP).Scan(&existingID, &existingUID)
	if err == nil {
		if existingUID != userID {
			return User{}, Device{}, ErrDeviceAlreadyBound
		}
		_, _ = tx.Exec(`UPDATE user_devices SET last_used_at = ? WHERE id = ?`, formatTime(now), existingID)
	} else if errors.Is(err, sql.ErrNoRows) {
		nowStr := formatTime(now)
		if _, err := tx.Exec(
			`INSERT INTO user_devices (user_id, pubkey_fp, label, created_at, last_used_at) VALUES (?, ?, ?, ?, ?)`,
			userID, cleanFP, cleanLabel, nowStr, nowStr,
		); err != nil {
			if isUniqueErr(err) {
				return User{}, Device{}, ErrDeviceAlreadyBound
			}
			return User{}, Device{}, err
		}
	} else {
		return User{}, Device{}, err
	}

	if _, err := tx.Exec(`DELETE FROM device_link_codes WHERE code = ?`, formattedCode); err != nil {
		return User{}, Device{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, Device{}, err
	}

	return s.GetUserByPubKeyFP(cleanFP)
}

// ListChannels returns all channels ordered by creation ID with active post counts.
func (s *Store) ListChannels() ([]Channel, error) {
	rows, err := s.db.Query(`
		SELECT c.id, c.slug, c.name, c.description, c.owner_id, u.username, c.created_at,
		       (SELECT COUNT(*) FROM posts p WHERE p.channel_id = c.id AND p.is_deleted = 0) AS post_count
		FROM channels c
		JOIN users u ON u.id = c.owner_id
		ORDER BY c.id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	defer rows.Close()

	var list []Channel
	for rows.Next() {
		var ch Channel
		var createdStr string
		if err := rows.Scan(&ch.ID, &ch.Slug, &ch.Name, &ch.Description, &ch.OwnerID, &ch.OwnerUsername, &createdStr, &ch.PostCount); err != nil {
			return nil, err
		}
		ch.CreatedAt = parseTime(createdStr)
		list = append(list, ch)
	}
	return list, rows.Err()
}

// SearchChannels filters channels by keyword across slug, name, and description.
func (s *Store) SearchChannels(keyword string) ([]Channel, error) {
	all, err := s.ListChannels()
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(keyword))
	if q == "" {
		return all, nil
	}
	var matched []Channel
	for _, ch := range all {
		if strings.Contains(strings.ToLower(ch.Slug), q) ||
			strings.Contains(strings.ToLower(ch.Name), q) ||
			strings.Contains(strings.ToLower(ch.Description), q) {
			matched = append(matched, ch)
		}
	}
	sort.SliceStable(matched, func(i, j int) bool {
		return strings.EqualFold(matched[i].Slug, q) && !strings.EqualFold(matched[j].Slug, q)
	})
	return matched, nil
}

// GetChannelBySlug returns channel details including owner username and managers.
func (s *Store) GetChannelBySlug(slug string) (Channel, error) {
	key := strings.ToLower(strings.TrimSpace(slug))
	return s.getChannelWhere("c.slug = ?", key)
}

// GetChannelByID returns channel details by numeric channel ID.
func (s *Store) GetChannelByID(channelID int64) (Channel, error) {
	return s.getChannelWhere("c.id = ?", channelID)
}

func (s *Store) getChannelWhere(whereClause string, arg any) (Channel, error) {
	var ch Channel
	var createdStr string
	query := fmt.Sprintf(`
		SELECT c.id, c.slug, c.name, c.description, c.owner_id, u.username, c.created_at,
		       (SELECT COUNT(*) FROM posts p WHERE p.channel_id = c.id AND p.is_deleted = 0) AS post_count
		FROM channels c
		JOIN users u ON u.id = c.owner_id
		WHERE %s
	`, whereClause)
	err := s.db.QueryRow(query, arg).Scan(
		&ch.ID, &ch.Slug, &ch.Name, &ch.Description, &ch.OwnerID, &ch.OwnerUsername, &createdStr, &ch.PostCount,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Channel{}, ErrChannelNotFound
	}
	if err != nil {
		return Channel{}, fmt.Errorf("get channel %v: %w", arg, err)
	}
	ch.CreatedAt = parseTime(createdStr)

	managers, err := s.ListChannelManagers(ch.ID)
	if err != nil {
		return Channel{}, err
	}
	ch.Managers = managers
	return ch, nil
}

// CreateChannel creates a new channel owned by ownerID (주딱).
func (s *Store) CreateChannel(slug, name, description string, ownerID int64) (Channel, error) {
	key := strings.ToLower(strings.TrimSpace(slug))
	if !ChannelSlugPattern.MatchString(key) {
		return Channel{}, ErrInvalidSlug
	}
	cleanName := terminal.SanitizeLine(name, 40)
	if cleanName == "" {
		return Channel{}, ErrInvalidField
	}
	cleanDesc := terminal.SanitizeLine(description, 160)
	if cleanDesc == "" {
		cleanDesc = "소개가 아직 없습니다."
	}

	nowStr := formatTime(time.Now())
	_, err := s.db.Exec(
		`INSERT INTO channels (slug, name, description, owner_id, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		key, cleanName, cleanDesc, ownerID, nowStr,
	)
	if err != nil {
		if isUniqueErr(err) {
			return Channel{}, ErrChannelExists
		}
		return Channel{}, fmt.Errorf("create channel: %w", err)
	}
	return s.GetChannelBySlug(key)
}

// UpdateChannelDescription updates a channel's description.
func (s *Store) UpdateChannelDescription(channelID int64, description string) error {
	cleanDesc := terminal.SanitizeLine(description, 160)
	if cleanDesc == "" {
		return ErrInvalidField
	}
	res, err := s.db.Exec(`UPDATE channels SET description = ? WHERE id = ?`, cleanDesc, channelID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrChannelNotFound
	}
	return nil
}

// GetChannelRole returns "owner", "manager", or "" for userID on channelID.
func (s *Store) GetChannelRole(channelID, userID int64) (string, error) {
	if userID <= 0 {
		return "", nil
	}
	var ownerID int64
	err := s.db.QueryRow(`SELECT owner_id FROM channels WHERE id = ?`, channelID).Scan(&ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrChannelNotFound
	}
	if err != nil {
		return "", err
	}
	if ownerID == userID {
		return "owner", nil
	}
	var count int
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM channel_managers WHERE channel_id = ? AND user_id = ?`,
		channelID, userID,
	).Scan(&count); err != nil {
		return "", err
	}
	if count > 0 {
		return "manager", nil
	}
	return "", nil
}

// ListChannelManagers returns usernames of all managers (파딱) for a channel.
func (s *Store) ListChannelManagers(channelID int64) ([]string, error) {
	rows, err := s.db.Query(`
		SELECT u.username
		FROM channel_managers cm
		JOIN users u ON u.id = cm.user_id
		WHERE cm.channel_id = ?
		ORDER BY cm.created_at ASC
	`, channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var managers []string
	for rows.Next() {
		var uname string
		if err := rows.Scan(&uname); err != nil {
			return nil, err
		}
		managers = append(managers, uname)
	}
	return managers, rows.Err()
}

// AddChannelManager grants 파딱 role to username on channelID.
func (s *Store) AddChannelManager(channelID int64, username string, grantedBy int64) error {
	target, err := s.GetUserByUsername(username)
	if err != nil {
		return err
	}
	if target.Username == "system" {
		return ErrForbidden
	}
	var ownerID int64
	if err := s.db.QueryRow(`SELECT owner_id FROM channels WHERE id = ?`, channelID).Scan(&ownerID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrChannelNotFound
		}
		return err
	}
	if ownerID == target.ID {
		return errors.New("채널 주딱은 이미 모든 권한을 가지고 있습니다")
	}

	_, err = s.db.Exec(
		`INSERT OR IGNORE INTO channel_managers (channel_id, user_id, granted_by, created_at)
		 VALUES (?, ?, ?, ?)`,
		channelID, target.ID, grantedBy, formatTime(time.Now()),
	)
	return err
}

// RemoveChannelManager revokes 파딱 role from username on channelID.
func (s *Store) RemoveChannelManager(channelID int64, username string) error {
	target, err := s.GetUserByUsername(username)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(
		`DELETE FROM channel_managers WHERE channel_id = ? AND user_id = ?`,
		channelID, target.ID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("해당 유저는 이 채널의 파딱이 아닙니다")
	}
	return nil
}

// AddChannelBan creates a channel-scoped ban for a member and/or IP hash.
func (s *Store) AddChannelBan(channelID int64, targetUserID *int64, targetIPHash string, bannedBy int64, reason string, hours int) error {
	if targetUserID == nil && strings.TrimSpace(targetIPHash) == "" {
		return ErrInvalidField
	}
	if hours <= 0 {
		hours = 24
	}
	var ownerID int64
	if err := s.db.QueryRow(`SELECT owner_id FROM channels WHERE id = ?`, channelID).Scan(&ownerID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrChannelNotFound
		}
		return err
	}
	if targetUserID != nil && *targetUserID == ownerID {
		return errors.New("채널 주딱은 차단할 수 없습니다")
	}
	cleanReason := terminal.SanitizeLine(reason, 160)
	if cleanReason == "" {
		cleanReason = "채널 관리자 차단"
	}

	now := time.Now()
	until := now.Add(time.Duration(hours) * time.Hour)
	_, err := s.db.Exec(
		`INSERT INTO channel_bans (channel_id, target_user_id, target_ip_hash, banned_by, reason, banned_until, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		channelID, targetUserID, strings.TrimSpace(targetIPHash), bannedBy, cleanReason, formatTime(until), formatTime(now),
	)
	return err
}

// RemoveChannelBan lifts a channel ban by ban ID.
func (s *Store) RemoveChannelBan(channelID, banID int64) error {
	res, err := s.db.Exec(`DELETE FROM channel_bans WHERE channel_id = ? AND id = ?`, channelID, banID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("해당 차단 기록을 찾을 수 없습니다")
	}
	return nil
}

// ListActiveChannelBans returns active bans in channelID.
func (s *Store) ListActiveChannelBans(channelID int64) ([]ChannelBan, error) {
	nowStr := formatTime(time.Now())
	rows, err := s.db.Query(`
		SELECT cb.id, cb.channel_id, cb.target_user_id, COALESCE(u.username, ''), cb.target_ip_hash,
		       cb.banned_by, cb.reason, cb.banned_until, cb.created_at
		FROM channel_bans cb
		LEFT JOIN users u ON u.id = cb.target_user_id
		WHERE cb.channel_id = ? AND cb.banned_until > ?
		ORDER BY cb.id DESC
	`, channelID, nowStr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ChannelBan
	for rows.Next() {
		var b ChannelBan
		var uid sql.NullInt64
		var untilStr, createdStr string
		if err := rows.Scan(&b.ID, &b.ChannelID, &uid, &b.TargetUsername, &b.TargetIPHash, &b.BannedBy, &b.Reason, &untilStr, &createdStr); err != nil {
			return nil, err
		}
		if uid.Valid {
			v := uid.Int64
			b.TargetUserID = &v
		}
		b.BannedUntil = parseTime(untilStr)
		b.CreatedAt = parseTime(createdStr)
		out = append(out, b)
	}
	return out, rows.Err()
}

// IsChannelBanned checks if userID or ipHash is currently banned from channelID.
func (s *Store) IsChannelBanned(channelID int64, userID *int64, ipHash string) (bool, *ChannelBan, error) {
	nowStr := formatTime(time.Now())
	var (
		b          ChannelBan
		uid        sql.NullInt64
		untilStr   string
		createdStr string
		err        error
	)

	query := `
		SELECT cb.id, cb.channel_id, cb.target_user_id, COALESCE(u.username, ''), cb.target_ip_hash,
		       cb.banned_by, cb.reason, cb.banned_until, cb.created_at
		FROM channel_bans cb
		LEFT JOIN users u ON u.id = cb.target_user_id
		WHERE cb.channel_id = ? AND cb.banned_until > ?
		  AND ((? > 0 AND cb.target_user_id = ?) OR (? <> '' AND cb.target_ip_hash = ?))
		ORDER BY cb.banned_until DESC
		LIMIT 1
	`
	uidVal := int64(0)
	if userID != nil {
		uidVal = *userID
	}
	err = s.db.QueryRow(query, channelID, nowStr, uidVal, uidVal, ipHash, ipHash).
		Scan(&b.ID, &b.ChannelID, &uid, &b.TargetUsername, &b.TargetIPHash, &b.BannedBy, &b.Reason, &untilStr, &createdStr)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	if uid.Valid {
		v := uid.Int64
		b.TargetUserID = &v
	}
	b.BannedUntil = parseTime(untilStr)
	b.CreatedAt = parseTime(createdStr)
	return true, &b, nil
}

// ListPosts returns a page of non-deleted posts (notices pinned first) and total count.
func (s *Store) ListPosts(channelID int64, page, pageSize int) ([]Post, int, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 10
	}

	var total int
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM posts WHERE channel_id = ? AND is_deleted = 0`,
		channelID,
	).Scan(&total); err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	rows, err := s.db.Query(`
		SELECT p.id, p.channel_id, p.author_user_id, p.author_nick, p.author_ip_hash,
		       p.title, p.body, p.is_notice, p.is_deleted, p.is_blinded, p.blind_reason, p.blinded_until, p.created_at, p.updated_at,
		       (SELECT COUNT(*) FROM comments c WHERE c.post_id = p.id AND c.is_deleted = 0) AS comment_count,
		       (SELECT COUNT(*) FROM post_likes pl WHERE pl.post_id = p.id) AS like_count
		FROM posts p
		WHERE p.channel_id = ? AND p.is_deleted = 0
		ORDER BY p.is_notice DESC, p.id DESC
		LIMIT ? OFFSET ?
	`, channelID, pageSize, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var posts []Post
	for rows.Next() {
		p, err := scanPost(rows)
		if err != nil {
			return nil, 0, err
		}
		posts = append(posts, p)
	}
	return posts, total, rows.Err()
}

// GetPost returns a single active post inside channelID.
func (s *Store) GetPost(channelID, postID int64) (Post, error) {
	row := s.db.QueryRow(`
		SELECT p.id, p.channel_id, p.author_user_id, p.author_nick, p.author_ip_hash,
		       p.title, p.body, p.is_notice, p.is_deleted, p.is_blinded, p.blind_reason, p.blinded_until, p.created_at, p.updated_at,
		       (SELECT COUNT(*) FROM comments c WHERE c.post_id = p.id AND c.is_deleted = 0) AS comment_count,
		       (SELECT COUNT(*) FROM post_likes pl WHERE pl.post_id = p.id) AS like_count
		FROM posts p
		WHERE p.channel_id = ? AND p.id = ? AND p.is_deleted = 0
	`, channelID, postID)
	p, err := scanPost(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Post{}, ErrPostNotFound
	}
	return p, err
}

// GetPostByID returns an active post by global post ID across channels.
func (s *Store) GetPostByID(postID int64) (Post, error) {
	row := s.db.QueryRow(`
		SELECT p.id, p.channel_id, p.author_user_id, p.author_nick, p.author_ip_hash,
		       p.title, p.body, p.is_notice, p.is_deleted, p.is_blinded, p.blind_reason, p.blinded_until, p.created_at, p.updated_at,
		       (SELECT COUNT(*) FROM comments c WHERE c.post_id = p.id AND c.is_deleted = 0) AS comment_count,
		       (SELECT COUNT(*) FROM post_likes pl WHERE pl.post_id = p.id) AS like_count
		FROM posts p
		WHERE p.id = ? AND p.is_deleted = 0
	`, postID)
	p, err := scanPost(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Post{}, ErrPostNotFound
	}
	return p, err
}

// ListHotPosts returns up to limit recent posts (within 7 days) ranked by likes and comments.
func (s *Store) ListHotPosts(limit int) ([]Post, error) {
	if limit <= 0 {
		return nil, nil
	}
	now := time.Now()
	nowStr := formatTime(now)
	cutoffStr := formatTime(now.Add(-7 * 24 * time.Hour))
	return s.listFeedPosts(`
		SELECT p.id, p.channel_id, p.author_user_id, p.author_nick, p.author_ip_hash,
		       p.title, p.body, p.is_notice, p.is_deleted, p.is_blinded, p.blind_reason, p.blinded_until, p.created_at, p.updated_at,
		       (SELECT COUNT(*) FROM comments cm WHERE cm.post_id = p.id AND cm.is_deleted = 0) AS comment_count,
		       (SELECT COUNT(*) FROM post_likes pl WHERE pl.post_id = p.id) AS like_count,
		       c.slug, c.name
		FROM posts p
		JOIN channels c ON c.id = p.channel_id
		WHERE p.is_deleted = 0
		  AND (p.is_blinded = 0 OR (p.blinded_until <> '' AND p.blinded_until <= ?))
		  AND p.created_at >= ?
		  AND ((SELECT COUNT(*) FROM comments cm WHERE cm.post_id = p.id AND cm.is_deleted = 0) > 0
		       OR (SELECT COUNT(*) FROM post_likes pl WHERE pl.post_id = p.id) > 0)
		ORDER BY (like_count * 2 + comment_count) DESC, p.id DESC
		LIMIT ?
	`, nowStr, cutoffStr, limit)
}

// ListRecentPosts returns up to limit newest non-deleted, non-blinded posts across all channels.
func (s *Store) ListRecentPosts(limit int) ([]Post, error) {
	if limit <= 0 {
		return nil, nil
	}
	nowStr := formatTime(time.Now())
	return s.listFeedPosts(`
		SELECT p.id, p.channel_id, p.author_user_id, p.author_nick, p.author_ip_hash,
		       p.title, p.body, p.is_notice, p.is_deleted, p.is_blinded, p.blind_reason, p.blinded_until, p.created_at, p.updated_at,
		       (SELECT COUNT(*) FROM comments cm WHERE cm.post_id = p.id AND cm.is_deleted = 0) AS comment_count,
		       (SELECT COUNT(*) FROM post_likes pl WHERE pl.post_id = p.id) AS like_count,
		       c.slug, c.name
		FROM posts p
		JOIN channels c ON c.id = p.channel_id
		WHERE p.is_deleted = 0
		  AND (p.is_blinded = 0 OR (p.blinded_until <> '' AND p.blinded_until <= ?))
		ORDER BY p.id DESC
		LIMIT ?
	`, nowStr, limit)
}

// TogglePostLike toggles a vote for postID by voterKey and returns the new state & count.
func (s *Store) TogglePostLike(postID int64, voterKey string) (bool, int, error) {
	cleanVoter := strings.TrimSpace(voterKey)
	if cleanVoter == "" {
		return false, 0, ErrInvalidField
	}
	p, err := s.GetPostByID(postID)
	if err != nil {
		return false, 0, err
	}
	if p.IsActiveBlind(time.Now()) {
		return false, 0, ErrForbidden
	}

	var exists int
	err = s.db.QueryRow(
		`SELECT 1 FROM post_likes WHERE post_id = ? AND voter_key = ?`,
		postID, cleanVoter,
	).Scan(&exists)
	liked := false
	switch {
	case err == nil:
		if _, err := s.db.Exec(
			`DELETE FROM post_likes WHERE post_id = ? AND voter_key = ?`,
			postID, cleanVoter,
		); err != nil {
			return false, 0, err
		}
		liked = false
	case errors.Is(err, sql.ErrNoRows):
		if _, err := s.db.Exec(
			`INSERT INTO post_likes (post_id, voter_key, created_at) VALUES (?, ?, ?)`,
			postID, cleanVoter, formatTime(time.Now()),
		); err != nil {
			return false, 0, err
		}
		liked = true
	default:
		return false, 0, err
	}

	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM post_likes WHERE post_id = ?`, postID).Scan(&count); err != nil {
		return liked, 0, err
	}
	return liked, count, nil
}

// SearchPosts returns active posts matching keyword in title or body (optionally scoped to channelID > 0).
func (s *Store) SearchPosts(channelID int64, keyword string, limit int) ([]Post, error) {
	kw := terminal.SanitizeLine(keyword, 80)
	if kw == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	nowStr := formatTime(time.Now())
	query := `
		SELECT p.id, p.channel_id, p.author_user_id, p.author_nick, p.author_ip_hash,
		       p.title, p.body, p.is_notice, p.is_deleted, p.is_blinded, p.blind_reason, p.blinded_until, p.created_at, p.updated_at,
		       (SELECT COUNT(*) FROM comments cm WHERE cm.post_id = p.id AND cm.is_deleted = 0) AS comment_count,
		       (SELECT COUNT(*) FROM post_likes pl WHERE pl.post_id = p.id) AS like_count,
		       c.slug, c.name
		FROM posts p
		JOIN channels c ON c.id = p.channel_id
		WHERE p.is_deleted = 0
		  AND (p.is_blinded = 0 OR (p.blinded_until <> '' AND p.blinded_until <= ?))
		  AND (INSTR(LOWER(p.title), LOWER(?)) > 0 OR INSTR(LOWER(p.body), LOWER(?)) > 0)`
	args := []any{nowStr, kw, kw}
	if channelID > 0 {
		query += ` AND p.channel_id = ?`
		args = append(args, channelID)
	}
	query += ` ORDER BY p.id DESC LIMIT ?`
	args = append(args, limit)
	return s.listFeedPosts(query, args...)
}

// ListPostsByUser returns active posts written by userID ordered newest first.
func (s *Store) ListPostsByUser(userID int64, limit int) ([]Post, error) {
	if userID <= 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	return s.listFeedPosts(`
		SELECT p.id, p.channel_id, p.author_user_id, p.author_nick, p.author_ip_hash,
		       p.title, p.body, p.is_notice, p.is_deleted, p.is_blinded, p.blind_reason, p.blinded_until, p.created_at, p.updated_at,
		       (SELECT COUNT(*) FROM comments cm WHERE cm.post_id = p.id AND cm.is_deleted = 0) AS comment_count,
		       (SELECT COUNT(*) FROM post_likes pl WHERE pl.post_id = p.id) AS like_count,
		       c.slug, c.name
		FROM posts p
		JOIN channels c ON c.id = p.channel_id
		WHERE p.author_user_id = ? AND p.is_deleted = 0
		ORDER BY p.id DESC
		LIMIT ?
	`, userID, limit)
}

// ListCommentsByUser returns active comments authored by userID along with post context.
func (s *Store) ListCommentsByUser(userID int64, limit int) ([]UserComment, error) {
	if userID <= 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.Query(`
		SELECT cm.id, cm.post_id, p.title, ch.slug, cm.body, cm.created_at
		FROM comments cm
		JOIN posts p ON p.id = cm.post_id
		JOIN channels ch ON ch.id = p.channel_id
		WHERE cm.author_user_id = ? AND cm.is_deleted = 0 AND p.is_deleted = 0
		ORDER BY cm.id DESC
		LIMIT ?
	`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []UserComment
	for rows.Next() {
		var uc UserComment
		var createdStr string
		if err := rows.Scan(&uc.ID, &uc.PostID, &uc.PostTitle, &uc.ChannelSlug, &uc.Body, &createdStr); err != nil {
			return nil, err
		}
		uc.CreatedAt = parseTime(createdStr)
		out = append(out, uc)
	}
	return out, rows.Err()
}

func (s *Store) listFeedPosts(query string, args ...any) ([]Post, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Post
	for rows.Next() {
		p, err := scanPostWithChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CreatePost inserts a new post in channelID.
func (s *Store) CreatePost(channelID int64, authorUserID *int64, authorNick, authorIPHash, title, body string) (Post, error) {
	cleanTitle := terminal.SanitizeLine(title, 120)
	cleanBody := terminal.SanitizeMultiline(body, 8000)
	cleanNick := terminal.SanitizeLine(authorNick, 48)
	if cleanNick == "" {
		cleanNick = "익명"
	}
	if cleanTitle == "" || cleanBody == "" {
		return Post{}, ErrInvalidField
	}

	nowStr := formatTime(time.Now())
	res, err := s.db.Exec(
		`INSERT INTO posts (channel_id, author_user_id, author_nick, author_ip_hash, title, body, is_notice, is_deleted, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, 0, 0, ?)`,
		channelID, authorUserID, cleanNick, authorIPHash, cleanTitle, cleanBody, nowStr,
	)
	if err != nil {
		return Post{}, err
	}
	id, _ := res.LastInsertId()
	return s.GetPost(channelID, id)
}

// UpdatePost updates an active post's title and body and records updated_at.
func (s *Store) UpdatePost(channelID, postID int64, title, body string) error {
	cleanTitle := terminal.SanitizeLine(title, 120)
	cleanBody := terminal.SanitizeMultiline(body, 8000)
	if cleanTitle == "" || cleanBody == "" {
		return ErrInvalidField
	}
	res, err := s.db.Exec(
		`UPDATE posts SET title = ?, body = ?, updated_at = ? WHERE channel_id = ? AND id = ? AND is_deleted = 0`,
		cleanTitle, cleanBody, formatTime(time.Now()), channelID, postID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPostNotFound
	}
	return nil
}

// SoftDeletePost marks a post as deleted.
func (s *Store) SoftDeletePost(channelID, postID int64) error {
	res, err := s.db.Exec(
		`UPDATE posts SET is_deleted = 1 WHERE channel_id = ? AND id = ? AND is_deleted = 0`,
		channelID, postID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPostNotFound
	}
	return nil
}

// SoftDeletePostByID marks a post as deleted across any channel (admin use).
func (s *Store) SoftDeletePostByID(postID int64) error {
	res, err := s.db.Exec(
		`UPDATE posts SET is_deleted = 1 WHERE id = ? AND is_deleted = 0`,
		postID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPostNotFound
	}
	return nil
}

// BlindPost marks a post as temporarily blinded (정보통신망법 제44조의2 임시조치).
func (s *Store) BlindPost(postID int64, reason string, days int) error {
	if days <= 0 {
		days = 30
	}
	cleanReason := terminal.SanitizeLine(reason, 160)
	if cleanReason == "" {
		cleanReason = "권리침해 신고에 따른 임시조치"
	}
	until := time.Now().Add(time.Duration(days) * 24 * time.Hour)
	res, err := s.db.Exec(
		`UPDATE posts SET is_blinded = 1, blind_reason = ?, blinded_until = ? WHERE id = ? AND is_deleted = 0`,
		cleanReason, formatTime(until), postID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPostNotFound
	}
	return nil
}

// UnblindPost removes a temporary blind from a post.
func (s *Store) UnblindPost(postID int64) error {
	res, err := s.db.Exec(
		`UPDATE posts SET is_blinded = 0, blind_reason = '', blinded_until = '' WHERE id = ? AND is_deleted = 0`,
		postID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPostNotFound
	}
	return nil
}

// TogglePostNotice flips the pinned notice flag on a post and returns the new state.
func (s *Store) TogglePostNotice(channelID, postID int64) (bool, error) {
	p, err := s.GetPost(channelID, postID)
	if err != nil {
		return false, err
	}
	next := 1
	if p.IsNotice {
		next = 0
	}
	if _, err := s.db.Exec(`UPDATE posts SET is_notice = ? WHERE id = ?`, next, postID); err != nil {
		return false, err
	}
	return next == 1, nil
}

// ListComments returns active comments for a post in chronological order.
func (s *Store) ListComments(postID int64) ([]Comment, error) {
	rows, err := s.db.Query(`
		SELECT id, post_id, author_user_id, author_nick, author_ip_hash, body, is_deleted, created_at, updated_at
		FROM comments
		WHERE post_id = ? AND is_deleted = 0
		ORDER BY id ASC
	`, postID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Comment
	for rows.Next() {
		c, err := scanComment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetComment returns a single active comment under postID.
func (s *Store) GetComment(postID, commentID int64) (Comment, error) {
	row := s.db.QueryRow(`
		SELECT id, post_id, author_user_id, author_nick, author_ip_hash, body, is_deleted, created_at, updated_at
		FROM comments
		WHERE post_id = ? AND id = ? AND is_deleted = 0
	`, postID, commentID)
	c, err := scanComment(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Comment{}, ErrCommentNotFound
	}
	return c, err
}

// UpdateComment edits an active comment's body and records updated_at.
func (s *Store) UpdateComment(postID, commentID int64, body string) error {
	cleanBody := terminal.SanitizeLine(body, 1000)
	if cleanBody == "" {
		return ErrInvalidField
	}
	res, err := s.db.Exec(
		`UPDATE comments SET body = ?, updated_at = ? WHERE post_id = ? AND id = ? AND is_deleted = 0`,
		cleanBody, formatTime(time.Now()), postID, commentID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrCommentNotFound
	}
	return nil
}

// CreateComment appends a comment to postID.
func (s *Store) CreateComment(postID int64, authorUserID *int64, authorNick, authorIPHash, body string) (Comment, error) {
	cleanBody := terminal.SanitizeLine(body, 1000)
	cleanNick := terminal.SanitizeLine(authorNick, 48)
	if cleanNick == "" {
		cleanNick = "익명"
	}
	if cleanBody == "" {
		return Comment{}, ErrInvalidField
	}
	now := time.Now()
	nowStr := formatTime(now)
	res, err := s.db.Exec(
		`INSERT INTO comments (post_id, author_user_id, author_nick, author_ip_hash, body, is_deleted, created_at)
		 VALUES (?, ?, ?, ?, ?, 0, ?)`,
		postID, authorUserID, cleanNick, authorIPHash, cleanBody, nowStr,
	)
	if err != nil {
		return Comment{}, err
	}
	id, _ := res.LastInsertId()
	return Comment{
		ID:           id,
		PostID:       postID,
		AuthorUserID: authorUserID,
		AuthorNick:   cleanNick,
		AuthorIPHash: authorIPHash,
		Body:         cleanBody,
		CreatedAt:    now,
	}, nil
}

// SoftDeleteComment marks a comment as deleted.
func (s *Store) SoftDeleteComment(postID, commentID int64) error {
	res, err := s.db.Exec(
		`UPDATE comments SET is_deleted = 1 WHERE post_id = ? AND id = ? AND is_deleted = 0`,
		postID, commentID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrCommentNotFound
	}
	return nil
}

// CreateReportAndMaybeBan records a unique report and triggers a server-wide
// temporary ban when distinct reporters in the past 24 hours reach threshold.
func (s *Store) CreateReportAndMaybeBan(reporterHash, targetHash, targetType string, targetID int64, reason string, threshold, banHours int) (int, bool, error) {
	if strings.TrimSpace(reporterHash) == "" || strings.TrimSpace(targetHash) == "" {
		return 0, false, ErrInvalidField
	}
	if threshold <= 0 {
		threshold = 3
	}
	if banHours <= 0 {
		banHours = 24
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now()
	nowStr := formatTime(now)
	if _, err := tx.Exec(
		`INSERT INTO reports (reporter_hash, target_hash, target_type, target_id, reason, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		reporterHash, targetHash, targetType, targetID, terminal.SanitizeLine(reason, 160), nowStr,
	); err != nil {
		if isUniqueErr(err) {
			return 0, false, ErrAlreadyReported
		}
		return 0, false, err
	}

	cutoff := formatTime(now.Add(-24 * time.Hour))
	var distinctCount int
	if err := tx.QueryRow(
		`SELECT COUNT(DISTINCT reporter_hash) FROM reports WHERE target_hash = ? AND created_at >= ?`,
		targetHash, cutoff,
	).Scan(&distinctCount); err != nil {
		return 0, false, err
	}

	autoBanned := false
	if distinctCount >= threshold {
		until := now.Add(time.Duration(banHours) * time.Hour)
		if _, err := tx.Exec(
			`INSERT INTO global_bans (target_hash, reason, banned_until, created_at)
			 VALUES (?, ?, ?, ?)`,
			targetHash,
			fmt.Sprintf("누적 신고 자동 차단 (%d명 신고)", distinctCount),
			formatTime(until),
			nowStr,
		); err != nil {
			return 0, false, err
		}
		autoBanned = true
	}

	if err := tx.Commit(); err != nil {
		return 0, false, err
	}
	return distinctCount, autoBanned, nil
}

// GetActiveGlobalBan returns the latest unexpired global ban for targetHash, if any.
func (s *Store) GetActiveGlobalBan(targetHash string) (*GlobalBan, error) {
	if strings.TrimSpace(targetHash) == "" {
		return nil, nil
	}
	nowStr := formatTime(time.Now())
	var b GlobalBan
	var untilStr, createdStr string
	err := s.db.QueryRow(`
		SELECT id, target_hash, reason, banned_until, created_at
		FROM global_bans
		WHERE target_hash = ? AND banned_until > ?
		ORDER BY banned_until DESC
		LIMIT 1
	`, targetHash, nowStr).Scan(&b.ID, &b.TargetHash, &b.Reason, &untilStr, &createdStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b.BannedUntil = parseTime(untilStr)
	b.CreatedAt = parseTime(createdStr)
	return &b, nil
}

// ListActiveGlobalBans lists unexpired server-wide bans.
func (s *Store) ListActiveGlobalBans() ([]GlobalBan, error) {
	nowStr := formatTime(time.Now())
	rows, err := s.db.Query(`
		SELECT id, target_hash, reason, banned_until, created_at
		FROM global_bans
		WHERE banned_until > ?
		ORDER BY id DESC
	`, nowStr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []GlobalBan
	for rows.Next() {
		var b GlobalBan
		var untilStr, createdStr string
		if err := rows.Scan(&b.ID, &b.TargetHash, &b.Reason, &untilStr, &createdStr); err != nil {
			return nil, err
		}
		b.BannedUntil = parseTime(untilStr)
		b.CreatedAt = parseTime(createdStr)
		out = append(out, b)
	}
	return out, rows.Err()
}

// AddGlobalBan inserts a manual server-wide ban for targetHash.
func (s *Store) AddGlobalBan(targetHash, reason string, hours int) error {
	if strings.TrimSpace(targetHash) == "" || strings.TrimSpace(targetHash) == "system" {
		return ErrInvalidField
	}
	if hours <= 0 {
		hours = 24
	}
	cleanReason := strings.TrimSpace(reason)
	if cleanReason == "" {
		cleanReason = "운영자 전체 차단"
	}
	now := time.Now()
	until := now.Add(time.Duration(hours) * time.Hour)
	_, err := s.db.Exec(
		`INSERT INTO global_bans (target_hash, reason, banned_until, created_at) VALUES (?, ?, ?, ?)`,
		strings.TrimSpace(targetHash), cleanReason, formatTime(until), formatTime(now),
	)
	return err
}

// RemoveGlobalBan deletes a global ban record by ID.
func (s *Store) RemoveGlobalBan(banID int64) error {
	res, err := s.db.Exec(`DELETE FROM global_bans WHERE id = ?`, banID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("해당 전체 차단 기록을 찾을 수 없습니다")
	}
	return nil
}

// InsertAuditLog persists an encrypted IP audit log entry.
func (s *Store) InsertAuditLog(eventType string, actorUserID *int64, actorNick, targetType string, targetID int64, encryptedIP, clientPort string) error {
	if strings.TrimSpace(encryptedIP) == "" {
		return ErrInvalidField
	}
	_, err := s.db.Exec(
		`INSERT INTO audit_logs (event_type, actor_user_id, actor_nick, target_type, target_id, encrypted_ip, client_port, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		eventType, actorUserID, actorNick, targetType, targetID, encryptedIP, clientPort, formatTime(time.Now()),
	)
	return err
}

// ListAuditLogs fetches encrypted audit logs for offline server-host export.
func (s *Store) ListAuditLogs(eventType string, targetID int64, limit int) ([]AuditLog, error) {
	if limit <= 0 {
		limit = 50
	}
	query := `
		SELECT id, event_type, actor_user_id, actor_nick, target_type, target_id, encrypted_ip, client_port, created_at
		FROM audit_logs
		WHERE 1=1
	`
	var args []any
	if et := strings.TrimSpace(eventType); et != "" {
		query += ` AND event_type = ?`
		args = append(args, et)
	}
	if targetID > 0 {
		query += ` AND target_id = ?`
		args = append(args, targetID)
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AuditLog
	for rows.Next() {
		var a AuditLog
		var uid sql.NullInt64
		var createdStr string
		if err := rows.Scan(&a.ID, &a.EventType, &uid, &a.ActorNick, &a.TargetType, &a.TargetID, &a.EncryptedIP, &a.ClientPort, &createdStr); err != nil {
			return nil, err
		}
		if uid.Valid {
			v := uid.Int64
			a.ActorUserID = &v
		}
		a.CreatedAt = parseTime(createdStr)
		out = append(out, a)
	}
	return out, rows.Err()
}

// AuditLogStats returns total audit log count and the oldest entry timestamp.
func (s *Store) AuditLogStats() (int, time.Time, error) {
	var count int
	var minStr sql.NullString
	err := s.db.QueryRow(`SELECT COUNT(*), MIN(created_at) FROM audit_logs`).Scan(&count, &minStr)
	if err != nil {
		return 0, time.Time{}, err
	}
	if !minStr.Valid || minStr.String == "" {
		return count, time.Time{}, nil
	}
	return count, parseTime(minStr.String), nil
}

// PurgeExpiredAuditLogs deletes audit log records older than retentionDays.
func (s *Store) PurgeExpiredAuditLogs(retentionDays int) (int64, error) {
	if retentionDays <= 0 {
		retentionDays = 90
	}
	cutoff := time.Now().Add(-time.Duration(retentionDays) * 24 * time.Hour)
	return s.PurgeAuditLogsBefore(cutoff)
}

// PurgeAuditLogsBefore deletes audit logs created strictly before cutoff.
func (s *Store) PurgeAuditLogsBefore(cutoff time.Time) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM audit_logs WHERE created_at < ?`, formatTime(cutoff))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanPost(r rowScanner) (Post, error) {
	return scanPostRow(r, false)
}

func scanPostWithChannel(r rowScanner) (Post, error) {
	return scanPostRow(r, true)
}

func scanPostRow(r rowScanner, withChannel bool) (Post, error) {
	var p Post
	var uid sql.NullInt64
	var noticeInt, delInt, blindInt int
	var untilStr, createdStr, updatedStr string
	dest := []any{
		&p.ID, &p.ChannelID, &uid, &p.AuthorNick, &p.AuthorIPHash,
		&p.Title, &p.Body, &noticeInt, &delInt, &blindInt, &p.BlindReason, &untilStr, &createdStr, &updatedStr,
		&p.CommentCount, &p.LikeCount,
	}
	if withChannel {
		dest = append(dest, &p.ChannelSlug, &p.ChannelName)
	}
	if err := r.Scan(dest...); err != nil {
		return Post{}, err
	}
	if uid.Valid {
		v := uid.Int64
		p.AuthorUserID = &v
	}
	p.IsNotice = noticeInt != 0
	p.IsDeleted = delInt != 0
	p.IsBlinded = blindInt != 0
	if untilStr != "" {
		p.BlindedUntil = parseTime(untilStr)
	}
	p.CreatedAt = parseTime(createdStr)
	if updatedStr != "" {
		p.UpdatedAt = parseTime(updatedStr)
	}
	return p, nil
}

func scanComment(r rowScanner) (Comment, error) {
	var c Comment
	var uid sql.NullInt64
	var delInt int
	var createdStr, updatedStr string
	if err := r.Scan(&c.ID, &c.PostID, &uid, &c.AuthorNick, &c.AuthorIPHash, &c.Body, &delInt, &createdStr, &updatedStr); err != nil {
		return Comment{}, err
	}
	if uid.Valid {
		v := uid.Int64
		c.AuthorUserID = &v
	}
	c.IsDeleted = delInt != 0
	c.CreatedAt = parseTime(createdStr)
	if updatedStr != "" {
		c.UpdatedAt = parseTime(updatedStr)
	}
	return c, nil
}

func isUniqueErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "PRIMARY KEY constraint failed")
}

// SendDirectMessage stores a 1:1 direct message from senderUserID to recipientUsername.
func (s *Store) SendDirectMessage(senderUserID int64, recipientUsername, body string) (DirectMessage, error) {
	if senderUserID <= 0 {
		return DirectMessage{}, ErrForbidden
	}
	targetName := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(recipientUsername)), "@")
	if targetName == "" {
		return DirectMessage{}, ErrInvalidField
	}
	if targetName == "system" {
		return DirectMessage{}, ErrForbidden
	}
	cleanBody := terminal.SanitizeLine(body, 500)
	if cleanBody == "" {
		return DirectMessage{}, ErrInvalidField
	}
	recipient, err := s.GetUserByUsername(targetName)
	if err != nil {
		return DirectMessage{}, err
	}
	if recipient.ID == senderUserID {
		return DirectMessage{}, errors.New("자기 자신에게는 쪽지를 보낼 수 없습니다")
	}

	nowStr := formatTime(time.Now())
	res, err := s.db.Exec(
		`INSERT INTO direct_messages (sender_user_id, recipient_user_id, body, is_read, deleted_by_sender, deleted_by_recipient, created_at)
		 VALUES (?, ?, ?, 0, 0, 0, ?)`,
		senderUserID, recipient.ID, cleanBody, nowStr,
	)
	if err != nil {
		return DirectMessage{}, err
	}
	id, _ := res.LastInsertId()
	return s.getDirectMessageByID(senderUserID, id)
}

// CountUnreadMessages returns how many unread inbox messages userID currently has.
func (s *Store) CountUnreadMessages(userID int64) (int, error) {
	if userID <= 0 {
		return 0, nil
	}
	var count int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM direct_messages WHERE recipient_user_id = ? AND deleted_by_recipient = 0 AND is_read = 0`,
		userID,
	).Scan(&count)
	return count, err
}

// ListInboxMessages returns up to limit received direct messages for userID.
func (s *Store) ListInboxMessages(userID int64, limit int) ([]DirectMessage, error) {
	return s.listDirectMessages(
		`dm.recipient_user_id = ? AND dm.deleted_by_recipient = 0`,
		userID, limit,
	)
}

// ListSentMessages returns up to limit sent direct messages for userID.
func (s *Store) ListSentMessages(userID int64, limit int) ([]DirectMessage, error) {
	return s.listDirectMessages(
		`dm.sender_user_id = ? AND dm.deleted_by_sender = 0`,
		userID, limit,
	)
}

func (s *Store) listDirectMessages(whereClause string, userID int64, limit int) ([]DirectMessage, error) {
	if userID <= 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 30
	}
	query := fmt.Sprintf(`
		SELECT dm.id, dm.sender_user_id, su.username, su.nickname,
		       dm.recipient_user_id, ru.username, ru.nickname,
		       dm.body, dm.is_read, dm.created_at
		FROM direct_messages dm
		JOIN users su ON su.id = dm.sender_user_id
		JOIN users ru ON ru.id = dm.recipient_user_id
		WHERE %s
		ORDER BY dm.id DESC
		LIMIT ?
	`, whereClause)
	rows, err := s.db.Query(query, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []DirectMessage
	for rows.Next() {
		dm, err := scanDirectMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, dm)
	}
	return out, rows.Err()
}

func (s *Store) getDirectMessageByID(userID, msgID int64) (DirectMessage, error) {
	row := s.db.QueryRow(`
		SELECT dm.id, dm.sender_user_id, su.username, su.nickname,
		       dm.recipient_user_id, ru.username, ru.nickname,
		       dm.body, dm.is_read, dm.created_at
		FROM direct_messages dm
		JOIN users su ON su.id = dm.sender_user_id
		JOIN users ru ON ru.id = dm.recipient_user_id
		WHERE dm.id = ?
		  AND ((dm.recipient_user_id = ? AND dm.deleted_by_recipient = 0)
		       OR (dm.sender_user_id = ? AND dm.deleted_by_sender = 0))
	`, msgID, userID, userID)
	dm, err := scanDirectMessage(row)
	if errors.Is(err, sql.ErrNoRows) {
		return DirectMessage{}, ErrMessageNotFound
	}
	return dm, err
}

// ReadDirectMessage returns a message visible to userID and marks it read if userID is the recipient.
func (s *Store) ReadDirectMessage(userID, msgID int64) (DirectMessage, error) {
	dm, err := s.getDirectMessageByID(userID, msgID)
	if err != nil {
		return DirectMessage{}, err
	}
	if dm.RecipientUserID == userID && !dm.IsRead {
		if _, err := s.db.Exec(
			`UPDATE direct_messages SET is_read = 1 WHERE id = ? AND recipient_user_id = ?`,
			msgID, userID,
		); err != nil {
			return DirectMessage{}, err
		}
		dm.IsRead = true
	}
	return dm, nil
}

// DeleteDirectMessage soft-deletes a direct message for either sender or recipient.
func (s *Store) DeleteDirectMessage(userID, msgID int64) error {
	if userID <= 0 {
		return ErrForbidden
	}
	resRecip, err := s.db.Exec(
		`UPDATE direct_messages SET deleted_by_recipient = 1 WHERE id = ? AND recipient_user_id = ? AND deleted_by_recipient = 0`,
		msgID, userID,
	)
	if err != nil {
		return err
	}
	n1, _ := resRecip.RowsAffected()

	resSender, err := s.db.Exec(
		`UPDATE direct_messages SET deleted_by_sender = 1 WHERE id = ? AND sender_user_id = ? AND deleted_by_sender = 0`,
		msgID, userID,
	)
	if err != nil {
		return err
	}
	n2, _ := resSender.RowsAffected()

	if n1 == 0 && n2 == 0 {
		return ErrMessageNotFound
	}
	return nil
}

func scanDirectMessage(r rowScanner) (DirectMessage, error) {
	var dm DirectMessage
	var readInt int
	var createdStr string
	if err := r.Scan(
		&dm.ID,
		&dm.SenderUserID, &dm.SenderUsername, &dm.SenderNick,
		&dm.RecipientUserID, &dm.RecipientUsername, &dm.RecipientNick,
		&dm.Body, &readInt, &createdStr,
	); err != nil {
		return DirectMessage{}, err
	}
	dm.IsRead = readInt != 0
	dm.CreatedAt = parseTime(createdStr)
	return dm, nil
}

// AddBlockedTerm registers a spam/abuse keyword for automatic filtering.
func (s *Store) AddBlockedTerm(term, reason string) (BlockedTerm, error) {
	cleanTerm := terminal.SanitizeLine(term, 40)
	if cleanTerm == "" {
		return BlockedTerm{}, ErrInvalidField
	}
	cleanReason := terminal.SanitizeLine(reason, 120)
	if cleanReason == "" {
		cleanReason = "스팸/금칙어 차단"
	}
	now := time.Now()
	res, err := s.db.Exec(
		`INSERT INTO blocked_terms (term, reason, created_at) VALUES (?, ?, ?)`,
		cleanTerm, cleanReason, formatTime(now),
	)
	if err != nil {
		if isUniqueErr(err) {
			return BlockedTerm{}, ErrTermExists
		}
		return BlockedTerm{}, err
	}
	id, _ := res.LastInsertId()
	return BlockedTerm{
		ID:        id,
		Term:      cleanTerm,
		Reason:    cleanReason,
		CreatedAt: now,
	}, nil
}

// RemoveBlockedTerm deletes a blocked term by ID.
func (s *Store) RemoveBlockedTerm(id int64) error {
	res, err := s.db.Exec(`DELETE FROM blocked_terms WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrTermNotFound
	}
	return nil
}

// ListBlockedTerms returns all registered blocked terms newest first.
func (s *Store) ListBlockedTerms() ([]BlockedTerm, error) {
	rows, err := s.db.Query(`SELECT id, term, reason, created_at FROM blocked_terms ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []BlockedTerm
	for rows.Next() {
		var bt BlockedTerm
		var createdStr string
		if err := rows.Scan(&bt.ID, &bt.Term, &bt.Reason, &createdStr); err != nil {
			return nil, err
		}
		bt.CreatedAt = parseTime(createdStr)
		out = append(out, bt)
	}
	return out, rows.Err()
}

// ListRecentReports returns the newest user reports for owner review.
func (s *Store) ListRecentReports(limit int) ([]ReportEntry, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.Query(
		`SELECT id, reporter_hash, target_hash, target_type, target_id, reason, created_at
		 FROM reports ORDER BY id DESC LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ReportEntry
	for rows.Next() {
		var r ReportEntry
		var createdStr string
		if err := rows.Scan(&r.ID, &r.ReporterHash, &r.TargetHash, &r.TargetType, &r.TargetID, &r.Reason, &createdStr); err != nil {
			return nil, err
		}
		r.CreatedAt = parseTime(createdStr)
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetDashboardStats returns aggregated BBS counts for the owner management dashboard.
func (s *Store) GetDashboardStats() (DashboardStats, error) {
	var st DashboardStats
	now := time.Now()
	nowStr := formatTime(now)
	since24h := formatTime(now.Add(-24 * time.Hour))

	queries := []struct {
		query string
		args  []any
		dest  *int
	}{
		{`SELECT COUNT(*) FROM users WHERE username <> 'system'`, nil, &st.Users},
		{`SELECT COUNT(*) FROM channels`, nil, &st.Channels},
		{`SELECT COUNT(*) FROM posts WHERE is_deleted = 0`, nil, &st.Posts},
		{`SELECT COUNT(*) FROM comments WHERE is_deleted = 0`, nil, &st.Comments},
		{`SELECT COUNT(*) FROM reports WHERE created_at >= ?`, []any{since24h}, &st.Reports24h},
		{`SELECT COUNT(*) FROM global_bans WHERE banned_until > ?`, []any{nowStr}, &st.ActiveBans},
		{`SELECT COUNT(*) FROM blocked_terms`, nil, &st.BlockedTerms},
		{`SELECT COUNT(*) FROM audit_logs`, nil, &st.AuditLogCount},
	}
	for _, q := range queries {
		if err := s.db.QueryRow(q.query, q.args...).Scan(q.dest); err != nil {
			return DashboardStats{}, err
		}
	}
	return st, nil
}
