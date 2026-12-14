package moderation

import "testing"

func TestHashIP(t *testing.T) {
	secret := "test-secret"
	h1 := HashIP(secret, "127.0.0.1:50001")
	h2 := HashIP(secret, "127.0.0.1:50002")
	h3 := HashIP(secret, "127.0.0.1")

	if h1 != h2 || h1 != h3 {
		t.Fatalf("expected same hash regardless of port: %s vs %s vs %s", h1, h2, h3)
	}
	if len(h1) != 64 {
		t.Fatalf("expected 64-char sha256 hex, got len=%d", len(h1))
	}

	diffIP := HashIP(secret, "10.0.0.1:50001")
	if diffIP == h1 {
		t.Fatal("expected different IPs to produce different hashes")
	}

	diffSecret := HashIP("other-secret", "127.0.0.1:50001")
	if diffSecret == h1 {
		t.Fatal("expected different secrets to produce different hashes")
	}

	v6a := HashIP(secret, "[::1]:1111")
	v6b := HashIP(secret, "[::1]:2222")
	if v6a != v6b {
		t.Fatalf("expected IPv6 port-stripping equivalence: %s vs %s", v6a, v6b)
	}
}

func TestShortID(t *testing.T) {
	if got := ShortID("abcdef123456"); got != "abcd" {
		t.Fatalf("got %q, want %q", got, "abcd")
	}
	if got := ShortID("ab"); got != "0000" {
		t.Fatalf("got %q, want %q", got, "0000")
	}
}
