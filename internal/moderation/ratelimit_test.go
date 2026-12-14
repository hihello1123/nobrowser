package moderation

import (
	"testing"
	"time"
)

func TestRateLimiter(t *testing.T) {
	current := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	rl := NewRateLimiter()
	rl.now = func() time.Time { return current }

	// "post" limit is 3 per 60s.
	for i := 0; i < 3; i++ {
		ok, wait := rl.Allow("user1", "post")
		if !ok || wait != 0 {
			t.Fatalf("attempt %d should be allowed, got ok=%v wait=%v", i+1, ok, wait)
		}
	}

	ok, wait := rl.Allow("user1", "post")
	if ok || wait <= 0 {
		t.Fatalf("4th attempt should be blocked with positive wait, got ok=%v wait=%v", ok, wait)
	}

	// Different action or user should still be allowed.
	if ok, _ := rl.Allow("user2", "post"); !ok {
		t.Fatal("other user should be independent")
	}
	if ok, _ := rl.Allow("user1", "comment"); !ok {
		t.Fatal("other action should be independent")
	}

	// Advance past 60s window and verify recovery.
	current = current.Add(61 * time.Second)
	if ok, _ := rl.Allow("user1", "post"); !ok {
		t.Fatal("user1 should be allowed again after window expires")
	}
}
