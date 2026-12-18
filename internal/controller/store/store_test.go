// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/azzzooiho/free-amp/internal/db"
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
