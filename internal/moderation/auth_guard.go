package moderation

import (
	"strings"
	"sync"
	"time"
)

const (
	DefaultMaxAuthFailures = 5
	DefaultAuthLockout     = 5 * time.Minute
)

type authState struct {
	fails       int
	lockedUntil time.Time
}

// AuthGuard tracks failed login/link attempts per IP hash and username to
// enforce progressive backoff and temporary lockouts against brute-force attacks.
type AuthGuard struct {
	mu              sync.Mutex
	maxFailures     int
	lockoutDuration time.Duration
	backoffStep     time.Duration
	now             func() time.Time
	entries         map[string]*authState
}

// NewAuthGuard constructs an AuthGuard with the given per-failure backoff step.
func NewAuthGuard(backoffStep time.Duration) *AuthGuard {
	return &AuthGuard{
		maxFailures:     DefaultMaxAuthFailures,
		lockoutDuration: DefaultAuthLockout,
		backoffStep:     backoffStep,
		now:             time.Now,
		entries:         make(map[string]*authState),
	}
}

func authKeys(ipHash, username string) []string {
	var keys []string
	if h := strings.TrimSpace(ipHash); h != "" {
		keys = append(keys, "ip:"+h)
	}
	if u := strings.ToLower(strings.TrimSpace(username)); u != "" {
		keys = append(keys, "user:"+u)
	}
	return keys
}

// CheckBlocked reports whether either ipHash or username is currently locked out.
func (g *AuthGuard) CheckBlocked(ipHash, username string) (bool, time.Duration) {
	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()

	var maxRem time.Duration
	for _, k := range authKeys(ipHash, username) {
		st, ok := g.entries[k]
		if !ok {
			continue
		}
		if !st.lockedUntil.IsZero() {
			if now.Before(st.lockedUntil) {
				if rem := st.lockedUntil.Sub(now); rem > maxRem {
					maxRem = rem
				}
			} else {
				delete(g.entries, k)
			}
		}
	}
	return maxRem > 0, maxRem
}

// RecordFailure increments failure counts and triggers a 5-minute lockout on the 5th failure.
func (g *AuthGuard) RecordFailure(ipHash, username string) (locked bool, fails int, backoff time.Duration) {
	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()

	for _, k := range authKeys(ipHash, username) {
		st, ok := g.entries[k]
		if !ok {
			st = &authState{}
			g.entries[k] = st
		} else if !st.lockedUntil.IsZero() && !now.Before(st.lockedUntil) {
			st.fails = 0
			st.lockedUntil = time.Time{}
		}
		st.fails++
		if st.fails > fails {
			fails = st.fails
		}
		if st.fails >= g.maxFailures {
			st.lockedUntil = now.Add(g.lockoutDuration)
			locked = true
		}
	}

	if !locked && fails > 1 && g.backoffStep > 0 {
		backoff = time.Duration(fails-1) * g.backoffStep
	}
	return locked, fails, backoff
}

// RecordSuccess clears failure state for ipHash and username after a valid login.
func (g *AuthGuard) RecordSuccess(ipHash, username string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, k := range authKeys(ipHash, username) {
		delete(g.entries, k)
	}
}
