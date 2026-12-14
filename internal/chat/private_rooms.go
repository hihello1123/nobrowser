package chat

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"dialup-bbs/internal/terminal"
)

const (
	privateRoomAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	privateRoomCodeLen  = 6
	maxPrivateRooms     = 200
)

var (
	ErrRoomNotFound        = errors.New("존재하지 않거나 이미 종료된 비밀방입니다")
	ErrWrongRoomPassword   = errors.New("비밀방 비밀번호가 올바르지 않습니다")
	ErrTooManyPrivateRooms = errors.New("현재 활성 비밀방이 너무 많습니다. 잠시 후 다시 시도하세요")
)

// PrivateRoom describes an invite-code ephemeral chat room.
type PrivateRoom struct {
	Code        string
	Title       string
	HasPassword bool
	passHash    [32]byte
	CreatorNick string
	CreatedAt   time.Time
}

// IsPrivateRoomKey reports whether room is a hidden secret or 1:1 room key.
func IsPrivateRoomKey(room string) bool {
	return strings.HasPrefix(room, "priv:") || strings.HasPrefix(room, "dm:")
}

// PrivateRoomKey converts an invite code into its normalized Hub room key.
func PrivateRoomKey(code string) string {
	return "priv:" + strings.ToUpper(strings.TrimSpace(code))
}

// DirectRoomKey returns the deterministic symmetric room key for two registered user IDs.
func DirectRoomKey(userA, userB int64) string {
	if userA > userB {
		userA, userB = userB, userA
	}
	return fmt.Sprintf("dm:%d:%d", userA, userB)
}

func generatePrivateRoomCode() (string, error) {
	maxIdx := big.NewInt(int64(len(privateRoomAlphabet)))
	var b strings.Builder
	b.Grow(privateRoomCodeLen)
	for i := 0; i < privateRoomCodeLen; i++ {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			return "", err
		}
		b.WriteByte(privateRoomAlphabet[n.Int64()])
	}
	return b.String(), nil
}

// CreatePrivateRoom registers a new ephemeral invite-code room on the Hub.
func (h *Hub) CreatePrivateRoom(title, password, creatorNick string) (PrivateRoom, error) {
	cleanTitle := terminal.SanitizeLine(title, 32)
	if cleanTitle == "" {
		cleanTitle = "비밀 대화방"
	}
	cleanCreator := terminal.SanitizeLine(creatorNick, 32)
	if cleanCreator == "" {
		cleanCreator = "익명"
	}

	h.privMu.Lock()
	defer h.privMu.Unlock()

	if len(h.privateRooms) >= maxPrivateRooms {
		return PrivateRoom{}, ErrTooManyPrivateRooms
	}

	var code string
	for attempt := 0; attempt < 16; attempt++ {
		c, err := generatePrivateRoomCode()
		if err != nil {
			return PrivateRoom{}, err
		}
		if _, exists := h.privateRooms[c]; !exists {
			code = c
			break
		}
	}
	if code == "" {
		return PrivateRoom{}, ErrTooManyPrivateRooms
	}

	pr := PrivateRoom{
		Code:        code,
		Title:       cleanTitle,
		CreatorNick: cleanCreator,
		CreatedAt:   time.Now(),
	}
	if password != "" {
		pr.HasPassword = true
		pr.passHash = sha256.Sum256([]byte(password))
	}
	h.privateRooms[code] = pr
	return pr, nil
}

// GetPrivateRoom looks up an active private room by invite code.
func (h *Hub) GetPrivateRoom(code string) (PrivateRoom, bool) {
	key := strings.ToUpper(strings.TrimSpace(code))
	if key == "" {
		return PrivateRoom{}, false
	}
	h.privMu.RLock()
	defer h.privMu.RUnlock()
	pr, ok := h.privateRooms[key]
	return pr, ok
}

// VerifyPrivateRoom checks whether code exists and matches password (when required).
func (h *Hub) VerifyPrivateRoom(code, password string) (PrivateRoom, error) {
	pr, ok := h.GetPrivateRoom(code)
	if !ok {
		return PrivateRoom{}, ErrRoomNotFound
	}
	if pr.HasPassword {
		sum := sha256.Sum256([]byte(password))
		if subtle.ConstantTimeCompare(pr.passHash[:], sum[:]) != 1 {
			return PrivateRoom{}, ErrWrongRoomPassword
		}
	}
	return pr, nil
}

func (h *Hub) deletePrivateRoomByKey(roomKey string) {
	if !strings.HasPrefix(roomKey, "priv:") {
		return
	}
	code := strings.TrimPrefix(roomKey, "priv:")
	h.privMu.Lock()
	delete(h.privateRooms, code)
	h.privMu.Unlock()
}
