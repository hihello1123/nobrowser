package moderation

import (
	"testing"
	"time"
)

func TestCheckPII(t *testing.T) {
	cases := []struct {
		text string
		want bool
		kind string
	}{
		{"내 번호 010-1234-5678 입니다", true, "휴대폰 번호"},
		{"연락처 01012345678로 주세요", true, "휴대폰 번호"},
		{"+82 10 9876 5432", true, "휴대폰 번호"},
		{"950101-1234567", true, "주민등록번호"},
		{"950101 2345678 확인", true, "주민등록번호"},
		{"2026-12-11 회의록 12345번 글", false, ""},
		{"서버 포트 2222 접속 방법", false, ""},
	}
	for _, tc := range cases {
		got, kind := CheckPII(tc.text)
		if got != tc.want || kind != tc.kind {
			t.Fatalf("CheckPII(%q) = (%v, %q), want (%v, %q)", tc.text, got, kind, tc.want, tc.kind)
		}
	}
}

func TestMatchBlockedTerm(t *testing.T) {
	terms := []string{"도박사이트", "badsite.com"}
	if ok, term := MatchBlockedTerm("지금 도 박 사 이 트 접속!", terms); !ok || term != "도박사이트" {
		t.Fatalf("expected spaced evasion match, got ok=%v term=%q", ok, term)
	}
	if ok, _ := MatchBlockedTerm("정상적인 Go 언어 개발 이야기", terms); ok {
		t.Fatalf("unexpected match on clean text")
	}
}

func TestDuplicateGuard(t *testing.T) {
	now := time.Unix(1000, 0)
	g := &DuplicateGuard{
		entries: make(map[string]dupEntry),
		nowFn:   func() time.Time { return now },
	}

	if ok, _ := g.Allow("h1", "chat", "안녕하세요!", 20*time.Second); !ok {
		t.Fatalf("first message must pass")
	}
	if ok, wait := g.Allow("h1", "chat", "안녕 하세요", 20*time.Second); ok || wait <= 0 {
		t.Fatalf("duplicate normalized message must be blocked")
	}
	if ok, _ := g.Allow("h1", "chat", "다른 내용입니다", 20*time.Second); !ok {
		t.Fatalf("different message must pass")
	}

	now = now.Add(21 * time.Second)
	if ok, _ := g.Allow("h1", "chat", "다른 내용입니다", 20*time.Second); !ok {
		t.Fatalf("same message after cooldown window must pass")
	}
}
