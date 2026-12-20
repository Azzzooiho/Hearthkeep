// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSteamAccounts(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, err := s.CreateSteamAccount(ctx, "Bob", "admin", func(id int64) ([]byte, error) {
		return append([]byte("sealed-"), SteamAAD(id)...), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(a.Sealed) != "sealed-steam-account:"+itoa64(a.ID) {
		t.Fatalf("sealed %q", a.Sealed)
	}
	if _, err := s.CreateSteamAccount(ctx, "bob", "admin", func(int64) ([]byte, error) { return []byte("x"), nil }); !errors.Is(err, ErrSteamAccountExists) {
		t.Fatalf("duplicate: %v", err)
	}
	if err := s.SetSteamPassword(ctx, a.ID, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if err := s.TouchSteamAccount(ctx, a.ID, time.Unix(1000, 0)); err != nil {
		t.Fatal(err)
	}
	got, err := s.SteamAccount(ctx, a.ID)
	if err != nil || string(got.Sealed) != "new" || got.LastUsedAt == nil || got.LastUsedAt.Unix() != 1000 {
		t.Fatalf("%+v %v", got, err)
	}
	list, _ := s.SteamAccounts(ctx)
	if len(list) != 1 || list[0].Username != "Bob" {
		t.Fatalf("%+v", list)
	}
	if err := s.DeleteSteamAccount(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SteamAccount(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
	if err := s.DeleteSteamAccount(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}

func itoa64(n int64) string { return string(SteamAAD(n)[len("steam-account:"):]) }
