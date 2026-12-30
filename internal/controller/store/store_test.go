// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"fmt"
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/db"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	d, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return New(d)
}

func TestFirstAdminOnlyOnce(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.CreateFirstAdmin(ctx, "admin"+string(rune('0'+i)), "h")
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	ok := 0
	for err := range results {
		if err == nil {
			ok++
		} else if !errors.Is(err, ErrConflict) {
			t.Fatalf("unexpected error %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d admins created, want 1", ok)
	}
}

func TestUsersCaseInsensitive(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if _, err := s.CreateUser(ctx, "Alice", "h", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateUser(ctx, "alice", "h", false); !errors.Is(err, ErrConflict) {
		t.Fatalf("want conflict, got %v", err)
	}
	u, err := s.UserByUsername(ctx, "ALICE")
	if err != nil || u.Username != "Alice" {
		t.Fatalf("lookup: %+v %v", u, err)
	}
	if _, err := s.UserByUsername(ctx, "bob"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestSessionsLifecycle(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Unix(1_700_000_000, 0)
	s.Now = func() time.Time { return now }
	u, _ := s.CreateUser(ctx, "bob", "h", false)
	se := Session{IDHash: []byte("hash1"), UserID: u.ID, CSRFToken: "c", CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(time.Hour)}
	if err := s.CreateSession(ctx, se); err != nil {
		t.Fatal(err)
	}
	got, err := s.SessionByHash(ctx, []byte("hash1"))
	if err != nil || got.UserID != u.ID || got.CSRFToken != "c" {
		t.Fatalf("got %+v %v", got, err)
	}
	now = now.Add(2 * time.Hour)
	n, err := s.DeleteExpiredSessions(ctx, 24*time.Hour)
	if err != nil || n != 1 {
		t.Fatalf("expired delete n=%d err=%v", n, err)
	}
}

func TestAuditAndSettings(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	for i := range 3 {
		if err := s.Audit(ctx, AuditEntry{Action: "test", Target: "x", Details: map[string]any{"i": i}}); err != nil {
			t.Fatal(err)
		}
	}
	es, err := s.ListAudit(ctx, 2, 0)
	if err != nil || len(es) != 2 || es[0].Details["i"] != float64(2) {
		t.Fatalf("audit: %+v %v", es, err)
	}
	if _, err := s.GetSetting(ctx, "k"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	_ = s.SetSetting(ctx, "k", "v1")
	_ = s.SetSetting(ctx, "k", "v2")
	if v, _ := s.GetSetting(ctx, "k"); v != "v2" {
		t.Fatalf("setting = %q", v)
	}
}

func TestFindAndPruneAudit(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	old := time.Now().AddDate(-2, 0, 0)
	for _, e := range []AuditEntry{
		{Action: "auth.login", Username: "Alex", TS: old},
		{Action: "auth.login_failed", Username: "bob"},
		{Action: "instance.start", Username: "alex", Target: "instance:a"},
		{Action: "authx.other", Username: "alex"},
	} {
		if err := s.Audit(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	count := func(f AuditFilter) int {
		t.Helper()
		es, err := s.FindAudit(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return len(es)
	}
	if n := count(AuditFilter{Action: "auth."}); n != 2 {
		t.Fatalf("auth. group: %d", n)
	}
	if n := count(AuditFilter{Action: "auth.login"}); n != 1 {
		t.Fatalf("exact action: %d", n)
	}
	if n := count(AuditFilter{Username: "ALEX"}); n != 3 {
		t.Fatalf("username: %d", n)
	}
	if n := count(AuditFilter{Target: "instance:a"}); n != 1 {
		t.Fatalf("target: %d", n)
	}
	if n, err := s.PruneAudit(ctx, time.Now().AddDate(-1, 0, 0)); err != nil || n != 1 {
		t.Fatalf("prune: %d %v", n, err)
	}
	if n := count(AuditFilter{}); n != 3 {
		t.Fatalf("after prune: %d", n)
	}
}

func TestAuditFold(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	now := time.Now()
	s.Now = func() time.Time { return now }
	fold := func(user, ip, network string) {
		t.Helper()
		if err := s.AuditFold(ctx, AuditEntry{Action: "auth.login_failed", Username: user, IP: ip}, network); err != nil {
			t.Fatal(err)
		}
	}
	list := func() []AuditEntry {
		t.Helper()
		es, err := s.FindAudit(ctx, AuditFilter{Action: "auth.login_failed", Limit: 200})
		if err != nil {
			t.Fatal(err)
		}
		return es
	}
	fold("anna", "2001:db8::1", "2001:db8::/64")
	fold("admin", "2001:db8::2", "2001:db8::/64")
	fold("root", "2001:db8::3", "2001:db8::/64")
	es := list()
	if len(es) != 1 || es[0].Username != "anna" || es[0].Details["count"] != 3.0 || es[0].Details["last_username"] != "root" || es[0].Details["last_ip"] != "2001:db8::3" {
		t.Fatalf("one visitor: %+v", es)
	}
	for i := range 300 { // many networks at once
		fold("x", "ip", fmt.Sprint("net", i))
	}
	if es = list(); len(es) != foldAfter || es[0].Details["count"] != float64(301-foldAfter+1) {
		t.Fatalf("%d entries, newest %+v", len(es), es[0])
	}
	now = now.Add(2 * time.Hour)
	fold("anna", "2001:db8::1", "2001:db8::/64")
	if n := len(list()); n != foldAfter+1 {
		t.Fatalf("a new hour starts a new entry: %d", n)
	}
}
