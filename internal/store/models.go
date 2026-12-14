package store

import (
	"errors"
	"regexp"
	"time"
)

var (
	UsernamePattern    = regexp.MustCompile(`^[a-z0-9_]{3,16}$`)
	ChannelSlugPattern = regexp.MustCompile(`^[a-z0-9_-]{2,20}$`)
)

var ReservedLoginNames = map[string]bool{
	"guest":  true,
	"join":   true,
	"login":  true,
	"logout": true,
	"link":   true,
	"lang":   true,
	"policy": true,
	"x":      true,
	"quit":   true,
	"exit":   true,
	"system": true,
}

var (
	ErrUserExists      = errors.New("이미 사용 중인 ID입니다")
	ErrInvalidUser     = errors.New("ID는 영문 소문자, 숫자, 밑줄(_) 3~16자여야 합니다")
	ErrWeakPassword    = errors.New("비밀번호는 4자 이상이어야 합니다")
	ErrInvalidAuth     = errors.New("ID 또는 비밀번호가 올바르지 않습니다")
	ErrUserNotFound    = errors.New("사용자를 찾을 수 없습니다")
	ErrChannelExists   = errors.New("이미 존재하는 채널 ID입니다")
	ErrInvalidSlug     = errors.New("채널 ID는 영문 소문자, 숫자, -, _ 조합 2~20자여야 합니다")
	ErrInvalidField    = errors.New("입력 값이 비어 있습니다")
	ErrMessageNotFound = errors.New("쪽지를 찾을 수 없습니다")
	ErrTermExists      = errors.New("이미 등록된 금칙어입니다")
	ErrTermNotFound    = errors.New("금칙어를 찾을 수 없습니다")
	ErrChannelNotFound = errors.New("존재하지 않는 채널입니다")
	ErrPostNotFound    = errors.New("게시글을 찾을 수 없습니다")
	ErrCommentNotFound    = errors.New("댓글을 찾을 수 없습니다")
	ErrAlreadyReported    = errors.New("이미 신고한 대상입니다")
	ErrForbidden          = errors.New("권한이 없습니다")
	ErrDeviceNotFound     = errors.New("등록되지 않은 PC입니다")
	ErrDeviceAlreadyBound = errors.New("이미 다른 계정에 귀속된 PC(SSH 키)입니다")
	ErrInvalidLinkCode    = errors.New("유효하지 않거나 만료된 연동 코드입니다")
)

// User represents a registered BBS account.
type User struct {
	ID           int64
	Username     string
	PasswordHash string
	Nickname     string
	Theme        string
	OutputMode   string
	Lang         string
	CreatedAt    time.Time
	LastSeenAt   time.Time
}

// Channel represents a user-created community gallery.
type Channel struct {
	ID            int64
	Slug          string
	Name          string
	Description   string
	OwnerID       int64
	OwnerUsername string
	Managers      []string
	PostCount     int
	CreatedAt     time.Time
}

// ChannelBan represents a channel-scoped user or IP-hash ban.
type ChannelBan struct {
	ID             int64
	ChannelID      int64
	TargetUserID   *int64
	TargetUsername string
	TargetIPHash   string
	BannedBy       int64
	Reason         string
	BannedUntil    time.Time
	CreatedAt      time.Time
}

// Post represents a post inside a channel board.
type Post struct {
	ID           int64
	ChannelID    int64
	ChannelSlug  string
	ChannelName  string
	AuthorUserID *int64
	AuthorNick   string
	AuthorIPHash string
	Title        string
	Body         string
	IsNotice     bool
	IsDeleted    bool
	IsBlinded    bool
	BlindReason  string
	BlindedUntil time.Time
	CommentCount int
	LikeCount    int
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// IsActiveBlind reports whether the post is currently blinded under temporary takedown.
func (p Post) IsActiveBlind(now time.Time) bool {
	if !p.IsBlinded {
		return false
	}
	return p.BlindedUntil.IsZero() || now.Before(p.BlindedUntil)
}

// Comment represents a comment attached to a post.
type Comment struct {
	ID           int64
	PostID       int64
	AuthorUserID *int64
	AuthorNick   string
	AuthorIPHash string
	Body         string
	IsDeleted    bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// GlobalBan represents a server-wide temporary ban triggered by report thresholds.
type GlobalBan struct {
	ID          int64
	TargetHash  string
	Reason      string
	BannedUntil time.Time
	CreatedAt   time.Time
}

// AuditLog stores an encrypted IP event for legal/security retention.
type AuditLog struct {
	ID          int64
	EventType   string
	ActorUserID *int64
	ActorNick   string
	TargetType  string
	TargetID    int64
	EncryptedIP string
	ClientPort  string
	CreatedAt   time.Time
}

// Device represents an SSH public key bound to a user account (Account 1 : N PC).
type Device struct {
	ID         int64
	UserID     int64
	PubKeyFP   string
	Label      string
	CreatedAt  time.Time
	LastUsedAt time.Time
}

// UserComment represents a comment authored by a member with parent post context.
type UserComment struct {
	ID          int64
	PostID      int64
	PostTitle   string
	ChannelSlug string
	Body        string
	CreatedAt   time.Time
}

// DirectMessage represents a 1:1 offline message between registered members.
type DirectMessage struct {
	ID                int64
	SenderUserID      int64
	SenderUsername    string
	SenderNick        string
	RecipientUserID   int64
	RecipientUsername string
	RecipientNick     string
	Body              string
	IsRead            bool
	CreatedAt         time.Time
}

// BlockedTerm represents a spam/abuse term blocked automatically by content filter.
type BlockedTerm struct {
	ID        int64
	Term      string
	Reason    string
	CreatedAt time.Time
}

// ReportEntry represents a single submitted user report for owner review.
type ReportEntry struct {
	ID           int64
	ReporterHash string
	TargetHash   string
	TargetType   string
	TargetID     int64
	Reason       string
	CreatedAt    time.Time
}

// DashboardStats summarizes overall BBS activity for the owner management console.
type DashboardStats struct {
	Users         int
	Channels      int
	Posts         int
	Comments      int
	Reports24h    int
	ActiveBans    int
	BlockedTerms  int
	AuditLogCount int
}
