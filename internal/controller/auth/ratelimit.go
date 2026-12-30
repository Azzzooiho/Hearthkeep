// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/httpx"
)

// LoginLimiter throttles login attempts per client IP and per username.
//
//   - Per IP: a token bucket (Burst attempts, refilled at one per IPRefill).
//     This slows password spraying across many usernames.
//   - Per username: after FreeFailures consecutive failures the account is
//     locked for BaseLockout, doubling with each further failure up to
//     MaxLockout. A successful login resets the count. Locking by username
//     (not username+IP) stops distributed guessing; the cost is that someone
//     can keep an account locked, which is acceptable for a small panel:
//     lockouts live in memory, so restarting the service clears them, and
//     'hearthkeep reset-password' recovers a lost password.
type LoginLimiter struct {
	Burst        float64
	IPRefill     time.Duration
	FreeFailures int
	BaseLockout  time.Duration
	MaxLockout   time.Duration
	now          func() time.Time

	mu    sync.Mutex
	ips   map[string]*bucket
	users map[string]*userState
}

type bucket struct {
	tokens float64
	last   time.Time
}

type userState struct {
	failures    int
	lockedUntil time.Time
	last        time.Time
}

// NewLoginLimiter returns a limiter with sensible defaults.
func NewLoginLimiter() *LoginLimiter {
	return &LoginLimiter{
		Burst:        10,
		IPRefill:     30 * time.Second,
		FreeFailures: 5,
		BaseLockout:  time.Minute,
		MaxLockout:   time.Hour,
		now:          time.Now,
		ips:          map[string]*bucket{},
		users:        map[string]*userState{},
	}
}

// Allow reports whether a login attempt may proceed, and if not, how long
// the caller should wait. It consumes one IP token when allowed.
func (l *LoginLimiter) Allow(ip, username string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if u := l.users[key(username)]; u != nil && now.Before(u.lockedUntil) {
		return false, u.lockedUntil.Sub(now)
	}
	// An IPv6 home connection has countless addresses but one network.
	ip = httpx.Visitor(ip)
	b := l.ips[ip]
	if b == nil {
		b = &bucket{tokens: l.Burst, last: now}
		l.ips[ip] = b
	}
	b.tokens += now.Sub(b.last).Seconds() / l.IPRefill.Seconds()
	if b.tokens > l.Burst {
		b.tokens = l.Burst
	}
	b.last = now
	if b.tokens < 1 {
		wait := time.Duration((1 - b.tokens) * float64(l.IPRefill))
		return false, wait
	}
	b.tokens--
	return true, 0
}

// Failure records a failed attempt for username.
func (l *LoginLimiter) Failure(username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	k := key(username)
	u := l.users[k]
	if u == nil {
		u = &userState{}
		l.users[k] = u
	}
	u.failures++
	u.last = now
	if over := u.failures - l.FreeFailures; over >= 0 {
		d := l.BaseLockout << min(over, 16)
		if d > l.MaxLockout || d <= 0 {
			d = l.MaxLockout
		}
		u.lockedUntil = now.Add(d)
	}
}

// Success clears the failure count for username.
func (l *LoginLimiter) Success(username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.users, key(username))
}

// Sweep drops state that no longer matters. Call it periodically.
func (l *LoginLimiter) Sweep() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for k, b := range l.ips {
		if now.Sub(b.last) > time.Duration(l.Burst)*l.IPRefill {
			delete(l.ips, k)
		}
	}
	for k, u := range l.users {
		if now.After(u.lockedUntil) && now.Sub(u.last) > 24*time.Hour {
			delete(l.users, k)
		}
	}
}

func key(username string) string { return strings.ToLower(strings.TrimSpace(username)) }
