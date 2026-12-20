// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/db"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	d, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return store.New(d)
}

func TestSessionLifecycle(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	now := time.Unix(1_700_000_000, 0)
	st.Now = func() time.Time { return now }
	u, _ := st.CreateUser(ctx, "alice", "h", false)
	m := NewSessions(st)

	id, csrf, err := m.Create(ctx, u.ID, "10.0.0.1", "test")
	if err != nil {
		t.Fatal(err)
	}
	cur, err := m.Lookup(ctx, id, "10.0.0.1")
	if err != nil || cur.User.ID != u.ID || cur.CSRFToken != csrf {
		t.Fatalf("lookup: %+v %v", cur, err)
	}
	if !CheckCSRF(cur, csrf) || CheckCSRF(cur, "nope") || CheckCSRF(cur, "") {
		t.Fatal("csrf check wrong")
	}
	if _, err := m.Lookup(ctx, "bogus", ""); !errors.Is(err, ErrNoSession) {
		t.Fatalf("bogus id: %v", err)
	}
	// Idle timeout.
	now = now.Add(8 * 24 * time.Hour)
	if _, err := m.Lookup(ctx, id, ""); !errors.Is(err, ErrNoSession) {
		t.Fatalf("idle session still valid: %v", err)
	}
}

func TestSessionDestroyAndDisabledUser(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	u, _ := st.CreateUser(ctx, "bob", "h", false)
	m := NewSessions(st)
	id, _, _ := m.Create(ctx, u.ID, "", "")
	_ = m.Destroy(ctx, id)
	if _, err := m.Lookup(ctx, id, ""); !errors.Is(err, ErrNoSession) {
		t.Fatal("destroyed session still valid")
	}
	id, _, _ = m.Create(ctx, u.ID, "", "")
	if _, err := st.DB.Exec(`UPDATE users SET disabled = 1 WHERE id = ?`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Lookup(ctx, id, ""); !errors.Is(err, ErrNoSession) {
		t.Fatal("disabled user's session still valid")
	}
}

func TestSetupToken(t *testing.T) {
	st := SetupToken{Path: filepath.Join(t.TempDir(), "setup-token")}
	tok, err := st.Ensure()
	if err != nil || len(tok) != 23 {
		t.Fatalf("token %q %v", tok, err)
	}
	again, _ := st.Ensure()
	if again != tok {
		t.Fatal("Ensure must be idempotent")
	}
	fi, _ := os.Stat(st.Path)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	if !st.Check(tok) || !st.Check(" "+lower(tok)+" ") || st.Check("wrong") || st.Check("") {
		t.Fatal("check wrong")
	}
	_ = st.Remove()
	if st.Check(tok) {
		t.Fatal("removed token still accepted")
	}
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
