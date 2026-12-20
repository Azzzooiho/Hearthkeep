// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time      { return c.t }
func (c *fakeClock) add(d time.Duration) { c.t = c.t.Add(d) }
func newTestLimiter(c *fakeClock) *LoginLimiter {
	l := NewLoginLimiter()
	l.now = c.now
	return l
}

func TestIPBucket(t *testing.T) {
	c := &fakeClock{t: time.Unix(1000, 0)}
	l := newTestLimiter(c)
	for i := range 10 {
		if ok, _ := l.Allow("1.2.3.4", "user"+string(rune('a'+i))); !ok {
			t.Fatalf("attempt %d blocked", i)
		}
	}
	if ok, wait := l.Allow("1.2.3.4", "other"); ok || wait <= 0 {
		t.Fatalf("11th attempt should be blocked, ok=%v wait=%v", ok, wait)
	}
	if ok, _ := l.Allow("5.6.7.8", "other"); !ok {
		t.Fatal("other IP should not be blocked")
	}
	c.add(30 * time.Second)
	if ok, _ := l.Allow("1.2.3.4", "other"); !ok {
		t.Fatal("token should have refilled")
	}
}

func TestUserLockoutGrowsAndResets(t *testing.T) {
	c := &fakeClock{t: time.Unix(1000, 0)}
	l := newTestLimiter(c)
	for range 4 {
		l.Failure("Admin")
	}
	if ok, _ := l.Allow("ip1", "admin"); !ok {
		t.Fatal("locked too early")
	}
	l.Failure("admin") // 5th failure -> 1 minute
	ok, wait := l.Allow("ip2", "ADMIN")
	if ok || wait != time.Minute {
		t.Fatalf("want 1m lockout, got ok=%v wait=%v", ok, wait)
	}
	c.add(time.Minute)
	l.Failure("admin") // 6th -> 2 minutes
	if _, wait := l.Allow("ip3", "admin"); wait != 2*time.Minute {
		t.Fatalf("want 2m, got %v", wait)
	}
	for range 30 {
		l.Failure("admin")
	}
	if _, wait := l.Allow("ip4", "admin"); wait != time.Hour {
		t.Fatalf("want capped 1h, got %v", wait)
	}
	l.Success("admin")
	if ok, _ := l.Allow("ip5", "admin"); !ok {
		t.Fatal("success should reset lockout")
	}
}
