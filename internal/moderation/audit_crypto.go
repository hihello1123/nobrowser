package moderation

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"strings"
)

// AuditCipher encrypts and decrypts sensitive audit fields (such as raw IPs)
// using AES-256-GCM with a key derived from a passphrase.
type AuditCipher struct {
	gcm cipher.AEAD
}

// NewAuditCipher constructs an AuditCipher from a non-empty passphrase.
func NewAuditCipher(passphrase string) (*AuditCipher, error) {
	if strings.TrimSpace(passphrase) == "" {
		return nil, errors.New("audit encryption passphrase must not be empty")
	}
	key := sha256.Sum256([]byte(passphrase))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &AuditCipher{gcm: gcm}, nil
}

// Encrypt seals plaintext with a fresh random nonce and returns base64 output.
func (c *AuditCipher) Encrypt(plaintext string) (string, error) {
	nonce := make([]byte, c.gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := c.gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt decodes a base64 AES-256-GCM payload back to plaintext.
func (c *AuditCipher) Decrypt(encoded string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	ns := c.gcm.NonceSize()
	if len(raw) < ns {
		return "", errors.New("ciphertext too short")
	}
	plain, err := c.gcm.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// SplitHostPort splits remoteAddr into IP and port strings.
func SplitHostPort(remoteAddr string) (string, string) {
	trimmed := strings.TrimSpace(remoteAddr)
	if host, port, err := net.SplitHostPort(trimmed); err == nil {
		return host, port
	}
	return trimmed, ""
}
