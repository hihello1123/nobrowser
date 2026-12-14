package sshserver

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/crypto/ssh"
)

// LoadOrCreateHostKey loads an SSH host private key from path, or generates
// and persists a new ED25519 key if the file does not yet exist.
func LoadOrCreateHostKey(path string) (ssh.Signer, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		signer, parseErr := ssh.ParsePrivateKey(data)
		if parseErr != nil {
			return nil, fmt.Errorf("parse host key %s: %w", path, parseErr)
		}
		return signer, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read host key %s: %w", path, err)
	}

	if mkErr := os.MkdirAll(filepath.Dir(path), 0o700); mkErr != nil {
		return nil, fmt.Errorf("create host key dir: %w", mkErr)
	}

	_, priv, genErr := ed25519.GenerateKey(rand.Reader)
	if genErr != nil {
		return nil, fmt.Errorf("generate ed25519 host key: %w", genErr)
	}

	block, marshalErr := ssh.MarshalPrivateKey(priv, "")
	if marshalErr != nil {
		return nil, fmt.Errorf("marshal private key: %w", marshalErr)
	}

	pemBytes := pem.EncodeToMemory(block)
	if writeErr := os.WriteFile(path, pemBytes, 0o600); writeErr != nil {
		return nil, fmt.Errorf("write host key %s: %w", path, writeErr)
	}

	signer, signerErr := ssh.NewSignerFromKey(priv)
	if signerErr != nil {
		return nil, fmt.Errorf("create signer: %w", signerErr)
	}
	return signer, nil
}
