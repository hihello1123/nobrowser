package moderation

import (
	"sync"
	"time"
)

type limitRule struct {
	max    int
	window time.Duration
}

var defaultRules = map[string]limitRule{
	"post":    {max: 3, window: 60 * time.Second},
	"comment": {max: 6, window: 60 * time.Second},
	"chat":    {max: 5, window: 5 * time.Second},
}

// RateLimiter enforces per-identity sliding-window rate limits across actions.
type RateLimiter struct {
	mu      sync.Mutex
	rules   map[string]limitRule
	buckets map[string][]time.Time
	now     func() time.Time
}

// NewRateLimiter creates a RateLimiter with default BBS anti-spam limits.
func NewRateLimiter() *RateLimiter {
	return &RateLimiter{
		rules:   defaultRules,
		buckets: make(map[string][]time.Time),
		now:     time.Now,
	}
}

// Allow checks whether key may perform action right now. When denied, it returns
// the remaining wait duration until the oldest event in the window expires.
func (rl *RateLimiter) Allow(key, action string) (bool, time.Duration) {
	rule, ok := rl.rules[action]
	if !ok {
		return true, 0
	}

	now := rl.now()
	cutoff := now.Add(-rule.window)
	bucketKey := action + ":" + key

	rl.mu.Lock()
	defer rl.mu.Unlock()

	events := rl.buckets[bucketKey]
	valid := events[:0]
	for _, ts := range events {
		if ts.After(cutoff) {
			valid = append(valid, ts)
		}
	}

	if len(valid) >= rule.max {
		retryAfter := rule.window - now.Sub(valid[0])
		if retryAfter < time.Second {
			retryAfter = time.Second
		}
		rl.buckets[bucketKey] = valid
		return false, retryAfter
	}

	valid = append(valid, now)
	rl.buckets[bucketKey] = valid
	return true, 0
}
