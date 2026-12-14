package moderation

import "testing"

func TestAuditCipher_RoundtripAndKeyMismatch(t *testing.T) {
	if _, err := NewAuditCipher(""); err == nil {
		t.Fatal("expected error for empty passphrase")
	}

	c1, err := NewAuditCipher("super-secret-audit-key")
	if err != nil {
		t.Fatalf("NewAuditCipher: %v", err)
	}
	c2, err := NewAuditCipher("wrong-audit-key")
	if err != nil {
		t.Fatalf("NewAuditCipher c2: %v", err)
	}

	enc1, err := c1.Encrypt("203.0.113.42")
	if err != nil {
		t.Fatalf("Encrypt 1: %v", err)
	}
	enc2, err := c1.Encrypt("203.0.113.42")
	if err != nil {
		t.Fatalf("Encrypt 2: %v", err)
	}
	if enc1 == enc2 {
		t.Fatal("expected random nonces to produce distinct ciphertexts")
	}

	dec, err := c1.Decrypt(enc1)
	if err != nil || dec != "203.0.113.42" {
		t.Fatalf("Decrypt failed: got %q err=%v", dec, err)
	}

	if _, err := c2.Decrypt(enc1); err == nil {
		t.Fatal("expected decryption with wrong key to fail")
	}
}

func TestSplitHostPort(t *testing.T) {
	ip, port := SplitHostPort("127.0.0.1:54321")
	if ip != "127.0.0.1" || port != "54321" {
		t.Fatalf("got (%q, %q)", ip, port)
	}
	ip6, port6 := SplitHostPort("[::1]:2222")
	if ip6 != "::1" || port6 != "2222" {
		t.Fatalf("got (%q, %q)", ip6, port6)
	}
	ipRaw, portRaw := SplitHostPort("10.0.0.5")
	if ipRaw != "10.0.0.5" || portRaw != "" {
		t.Fatalf("got (%q, %q)", ipRaw, portRaw)
	}
}
