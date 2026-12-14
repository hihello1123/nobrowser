package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dialup-bbs/internal/terminal"
	_ "modernc.org/sqlite"
)

// Store wraps SQLite persistence for dialup-bbs.
type Store struct {
	db *sql.DB
}

// Open opens (or initializes) a SQLite database at dbPath, configures
// single-writer concurrency, runs migrations, and seeds default data.
func Open(dbPath string) (*Store, error) {
	isMemory := dbPath == ":memory:" || strings.HasPrefix(dbPath, "file::memory:")
	if !isMemory {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", dbPath, err)
	}
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(`PRAGMA foreign_keys = ON; PRAGMA busy_timeout = 5000;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("configure sqlite pragmas: %w", err)
	}
	if !isMemory {
		if _, err := db.Exec(`PRAGMA journal_mode = WAL;`); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("enable WAL mode: %w", err)
		}
	}

	st := &Store{db: db}
	if err := st.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := st.seed(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return st, nil
}

// Close closes the underlying SQLite database connection.
func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			nickname TEXT NOT NULL,
			theme TEXT NOT NULL DEFAULT 'blue',
			output_mode TEXT NOT NULL DEFAULT 'instant',
			lang TEXT NOT NULL DEFAULT 'ko',
			created_at TEXT NOT NULL,
			last_seen_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS channels (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			slug TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			description TEXT NOT NULL,
			owner_id INTEGER NOT NULL REFERENCES users(id),
			created_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS channel_managers (
			channel_id INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			granted_by INTEGER NOT NULL REFERENCES users(id),
			created_at TEXT NOT NULL,
			PRIMARY KEY (channel_id, user_id)
		);`,
		`CREATE TABLE IF NOT EXISTS channel_bans (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			channel_id INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
			target_user_id INTEGER REFERENCES users(id) ON DELETE CASCADE,
			target_ip_hash TEXT NOT NULL DEFAULT '',
			banned_by INTEGER NOT NULL REFERENCES users(id),
			reason TEXT NOT NULL DEFAULT '',
			banned_until TEXT NOT NULL,
			created_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS posts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			channel_id INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
			author_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
			author_nick TEXT NOT NULL,
			author_ip_hash TEXT NOT NULL,
			title TEXT NOT NULL,
			body TEXT NOT NULL,
			is_notice INTEGER NOT NULL DEFAULT 0,
			is_deleted INTEGER NOT NULL DEFAULT 0,
			is_blinded INTEGER NOT NULL DEFAULT 0,
			blind_reason TEXT NOT NULL DEFAULT '',
			blinded_until TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE TABLE IF NOT EXISTS comments (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			post_id INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
			author_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
			author_nick TEXT NOT NULL,
			author_ip_hash TEXT NOT NULL,
			body TEXT NOT NULL,
			is_deleted INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE TABLE IF NOT EXISTS reports (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			reporter_hash TEXT NOT NULL,
			target_hash TEXT NOT NULL,
			target_type TEXT NOT NULL,
			target_id INTEGER NOT NULL DEFAULT 0,
			reason TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		);`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_reports_unique
			ON reports(reporter_hash, target_hash, target_type, target_id);`,
		`CREATE INDEX IF NOT EXISTS idx_reports_target_time
			ON reports(target_hash, created_at);`,
		`CREATE TABLE IF NOT EXISTS global_bans (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			target_hash TEXT NOT NULL,
			reason TEXT NOT NULL,
			banned_until TEXT NOT NULL,
			created_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_global_bans_target
			ON global_bans(target_hash, banned_until);`,
		`CREATE TABLE IF NOT EXISTS audit_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			event_type TEXT NOT NULL,
			actor_user_id INTEGER,
			actor_nick TEXT NOT NULL,
			target_type TEXT NOT NULL DEFAULT '',
			target_id INTEGER NOT NULL DEFAULT 0,
			encrypted_ip TEXT NOT NULL,
			client_port TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_audit_logs_created
			ON audit_logs(created_at);`,
		`CREATE TABLE IF NOT EXISTS user_devices (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			pubkey_fp TEXT NOT NULL UNIQUE,
			label TEXT NOT NULL DEFAULT 'PC',
			created_at TEXT NOT NULL,
			last_used_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS device_link_codes (
			code TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS post_likes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			post_id INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
			voter_key TEXT NOT NULL,
			created_at TEXT NOT NULL,
			UNIQUE(post_id, voter_key)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_post_likes_post
			ON post_likes(post_id);`,
		`CREATE TABLE IF NOT EXISTS direct_messages (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			sender_user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			recipient_user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			body TEXT NOT NULL,
			is_read INTEGER NOT NULL DEFAULT 0,
			deleted_by_sender INTEGER NOT NULL DEFAULT 0,
			deleted_by_recipient INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_dm_recipient
			ON direct_messages(recipient_user_id, deleted_by_recipient, is_read, id DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_dm_sender
			ON direct_messages(sender_user_id, deleted_by_sender, id DESC);`,
		`CREATE TABLE IF NOT EXISTS blocked_terms (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			term TEXT NOT NULL UNIQUE,
			reason TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		);`,
	}

	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate sqlite: %w", err)
		}
	}
	if err := s.ensureColumn("users", "output_mode", "TEXT NOT NULL DEFAULT 'instant'"); err != nil {
		return fmt.Errorf("migrate users.output_mode: %w", err)
	}
	if err := s.ensureColumn("users", "lang", "TEXT NOT NULL DEFAULT 'ko'"); err != nil {
		return fmt.Errorf("migrate users.lang: %w", err)
	}
	if err := s.ensureColumn("posts", "is_blinded", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return fmt.Errorf("migrate posts.is_blinded: %w", err)
	}
	if err := s.ensureColumn("posts", "blind_reason", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return fmt.Errorf("migrate posts.blind_reason: %w", err)
	}
	if err := s.ensureColumn("posts", "blinded_until", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return fmt.Errorf("migrate posts.blinded_until: %w", err)
	}
	if err := s.ensureColumn("posts", "updated_at", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return fmt.Errorf("migrate posts.updated_at: %w", err)
	}
	if err := s.ensureColumn("comments", "updated_at", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return fmt.Errorf("migrate comments.updated_at: %w", err)
	}
	return nil
}

func (s *Store) ensureColumn(table, column, colDef string) error {
	rows, err := s.db.Query(fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid        int
			name, ctype string
			notnull    int
			dflt       sql.NullString
			pk         int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if strings.EqualFold(name, column) {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = s.db.Exec(fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, table, column, colDef))
	return err
}

func (s *Store) seed() error {
	now := formatTime(time.Now())

	// System account owns default seeded channels and cannot be logged into ("!" hash).
	if _, err := s.db.Exec(
		`INSERT OR IGNORE INTO users (username, password_hash, nickname, theme, created_at, last_seen_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		"system", "!", "시스템", terminal.ThemeBlue, now, now,
	); err != nil {
		return fmt.Errorf("seed system user: %w", err)
	}

	var systemID int64
	if err := s.db.QueryRow(`SELECT id FROM users WHERE username = 'system'`).Scan(&systemID); err != nil {
		return fmt.Errorf("load system user id: %w", err)
	}

	seeds := []struct {
		slug string
		name string
		desc string
	}{
		{"notice", "공지사항", "서버 운영 공지 및 이용 안내"},
		{"free", "자유갤러리", "아무 주제나 자유롭게 이야기하는 공간"},
		{"dev", "개발자갤러리", "개발, 트러블슈팅, 장비 잡담 채널"},
	}
	for _, ch := range seeds {
		if _, err := s.db.Exec(
			`INSERT OR IGNORE INTO channels (slug, name, description, owner_id, created_at)
			 VALUES (?, ?, ?, ?, ?)`,
			ch.slug, ch.name, ch.desc, systemID, now,
		); err != nil {
			return fmt.Errorf("seed channel %s: %w", ch.slug, err)
		}
	}

	var noticeChID int64
	if err := s.db.QueryRow(`SELECT id FROM channels WHERE slug = 'notice'`).Scan(&noticeChID); err == nil {
		var postCount int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM posts WHERE channel_id = ?`, noticeChID).Scan(&postCount); err == nil && postCount == 0 {
			_, _ = s.db.Exec(
				`INSERT INTO posts (channel_id, author_user_id, author_nick, author_ip_hash, title, body, is_notice, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, 1, ?)`,
				noticeChID,
				systemID,
				"시스템(@system)",
				"system",
				"DIALUP-BBS 터미널 커뮤니티에 오신 것을 환영합니다",
				"브라우저 없이 SSH로만 접속하는 레트로 PC통신 스타일 커뮤니티입니다.\n\n- 비회원(guest)도 글쓰기/댓글/대화방 참여가 가능합니다.\n- 회원(join)으로 가입하면 누구나 '새 채널 개설'로 주딱이 될 수 있습니다.\n- 어디서든 'go <채널ID>' 로 원하는 채널에 바로 이동할 수 있습니다.",
				now,
			)
		}
	}
	return nil
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTime(s string) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.Local()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.Local()
	}
	if t, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
		return t.Local()
	}
	return time.Time{}
}
