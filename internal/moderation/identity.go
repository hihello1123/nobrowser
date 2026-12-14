package moderation

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"strings"
)

// HashIP extracts the host IP from remoteAddr and returns a deterministic
// HMAC-SHA256 lowercase hex digest so raw IP addresses are never persisted.
func HashIP(secret, remoteAddr string) string {
	host := strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(host))
	return hex.EncodeToString(mac.Sum(nil))
}

// ShortID returns a 4-character prefix from a hex hash for guest display names.
func ShortID(hash string) string {
	if len(hash) < 4 {
		return "0000"
	}
	return hash[:4]
}
