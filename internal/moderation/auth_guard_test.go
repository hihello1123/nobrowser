package moderation

import (
	"testing"
	"time"
)

func TestAuthGuard_LockoutBackoffAndRecovery(t *testing.T) {
	now := time.Date(2026, 12, 10, 11, 0, 0, 0, time.UTC)
	g := NewAuthGuard(time.Second)
	g.now = func() time.Time { return now }

	// Failures 1..4 should progress backoff without locking.
	for i := 1; i <= 4; i++ {
		locked, fails, backoff := g.RecordFailure("ip1", "alice")
		if locked {
			t.Fatalf("attempt %d should not lock yet", i)
		}
		if fails != i {
			t.Fatalf("attempt %d: got fails=%d", i, fails)
		}
		wantBackoff := time.Duration(i-1) * time.Second
		if backoff != wantBackoff {
			t.Fatalf("attempt %d: got backoff=%v want=%v", i, backoff, wantBackoff)
		}
	}

	// 5th failure locks both ip1 and alice for 5 minutes.
	locked, fails, _ := g.RecordFailure("ip1", "alice")
	if !locked || fails != 5 {
		t.Fatalf("5th attempt expected lock, got locked=%v fails=%d", locked, fails)
	}
	if blocked, rem := g.CheckBlocked("ip1", ""); !blocked || rem <= 0 {
		t.Fatalf("expected ip1 blocked, got blocked=%v rem=%v", blocked, rem)
	}
	if blocked, _ := g.CheckBlocked("other-ip", "alice"); !blocked {
		t.Fatal("expected username alice blocked even from another IP")
	}

	// After 5 minutes, lock expires cleanly.
	now = now.Add(5*time.Minute + time.Second)
	if blocked, _ := g.CheckBlocked("ip1", "alice"); blocked {
		t.Fatal("expected lock to expire after 5 minutes")
	}

	// Success clears failure history.
	_, _, _ = g.RecordFailure("ip2", "bob")
	_, _, _ = g.RecordFailure("ip2", "bob")
	g.RecordSuccess("ip2", "bob")
	_, failsAfter, _ := g.RecordFailure("ip2", "bob")
	if failsAfter != 1 {
		t.Fatalf("expected reset to 1 after RecordSuccess, got %d", failsAfter)
	}
}
