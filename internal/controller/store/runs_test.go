// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"testing"
	"time"
)

func TestTypicalStart(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if err := s.CreateInstance(ctx, Instance{ID: "a", Name: "a", TemplateID: "t", NodeID: "local"}); err != nil {
		t.Fatal(err)
	}
	typical := func(want time.Duration) {
		t.Helper()
		if got, err := s.TypicalStart(ctx, "a"); err != nil || got != want {
			t.Errorf("typical start %v, %v; want %v", got, err, want)
		}
	}
	took := func(at int, d time.Duration) {
		t.Helper()
		if err := s.StartTook(ctx, "a", time.Unix(int64(at), 0), d); err != nil {
			t.Fatal(err)
		}
	}
	typical(0) // no history, no estimate
	took(1, 200*time.Second)
	typical(200 * time.Second)
	took(1, 5*time.Second) // the same start, seen again after a panel restart
	typical(200 * time.Second)
	took(2, 40*time.Second)
	took(3, 41*time.Second)
	typical(41 * time.Second)
	for i := range keepStarts {
		took(10+i, 20*time.Second)
	}
	typical(20 * time.Second)
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM instance_starts`).Scan(&n); err != nil || n != keepStarts {
		t.Errorf("%d start times kept, %v", n, err)
	}
	if err := s.StartTook(ctx, "gone", time.Unix(1, 0), time.Second); err != nil {
		t.Errorf("a deleted server: %v", err)
	}
}
