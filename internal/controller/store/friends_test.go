// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestJoinRequests(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	for _, id := range []string{"a", "b"} {
		if err := s.CreateInstance(ctx, Instance{ID: id, Name: id, TemplateID: "t", NodeID: "local"}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Unix(1_700_000_000, 0)
	add := func(inst, name string) error {
		return s.AddJoinRequest(ctx, JoinRequest{InstanceID: inst, Edition: "java", Name: name, CodeHash: inst + name, CreatedAt: now}, 3)
	}
	for i := range 3 {
		if err := add("a", fmt.Sprint("p", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := add("a", "p9"); !errors.Is(err, ErrTooManyWaiting) {
		t.Errorf("full list: %v", err)
	}
	if err := add("b", "Bob"); err != nil {
		t.Errorf("another server has its own list: %v", err)
	}
	if err := s.AddJoinRequest(ctx, JoinRequest{InstanceID: "b", Edition: "java", Name: "bob", CodeHash: "x", CreatedAt: now}, 3); !errors.Is(err, ErrAlreadyWaiting) {
		t.Errorf("same name: %v", err)
	}
	r, err := s.JoinRequestByCode(ctx, "a", "ap1")
	if err != nil || r.Name != "p1" || r.State != RequestWaiting {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := s.JoinRequestByCode(ctx, "b", "ap1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a code of another server: %v", err)
	}
	if err := s.AnswerJoinRequest(ctx, "a", r.ID, RequestApproved, "tim", now); err != nil {
		t.Fatal(err)
	}
	if err := s.AnswerJoinRequest(ctx, "a", r.ID, RequestDeclined, "eve", now); !errors.Is(err, ErrNotFound) {
		t.Errorf("answered twice: %v", err)
	}
	if n, _ := s.CountWaiting(ctx, "a"); n != 2 {
		t.Errorf("waiting: %d", n)
	}
	l, err := s.JoinRequests(ctx, "a")
	if err != nil || len(l) != 3 || l[2].State != RequestApproved || l[2].DecidedBy != "tim" {
		t.Errorf("list: %+v %v", l, err)
	}
	if err := s.PruneJoinRequests(ctx, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.JoinRequests(ctx, "a"); len(l) != 1 {
		t.Errorf("after pruning: %+v", l)
	}
}

func TestSeasonsAndStats(t *testing.T) {
	s, ctx := newStore(t), context.Background()
	if err := s.CreateInstance(ctx, Instance{ID: "a", Name: "a", TemplateID: "t", NodeID: "local"}); err != nil {
		t.Fatal(err)
	}
	l, err := s.Seasons(ctx, "a")
	if err != nil || len(l) != 1 || l[0].Number != 1 || l[0].EndedAt != nil {
		t.Fatalf("%+v %v", l, err)
	}
	if err := s.SetSeasonWorld(ctx, "a", 1, "world"); err != nil {
		t.Fatal(err)
	}
	p := PlayerStats{AccountID: "x", Name: "Bob", Counts: map[string]int64{"deaths": 2}, Firsts: map[string]int64{"nether": 5}, StatsTime: 7, UpdatedAt: time.Now()}
	for range 2 {
		if err := s.SavePlayerStats(ctx, "a", 1, "world", p); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.PlayerStats(ctx, "a", 1, "world")
	if err != nil || len(got) != 1 || got[0].Counts["deaths"] != 2 || got[0].Firsts["nether"] != 5 || got[0].StatsTime != 7 {
		t.Errorf("%+v %v", got, err)
	}
	if got, _ := s.PlayerStats(ctx, "a", 1, "other"); len(got) != 0 {
		t.Error("another world has its own numbers")
	}
	at := time.UnixMilli(1000)
	for range 2 { // reading the console again after a restart
		if err := s.PlayerDied(ctx, "a", "Bob", "fall", at); err != nil {
			t.Fatal(err)
		}
	}
	if d, err := s.DeathCauses(ctx, "a", 1); err != nil || d["Bob"]["fall"] != 1 {
		t.Errorf("%v %v", d, err)
	}
	for _, hidden := range []bool{true, true, false} {
		if err := s.HidePlayer(ctx, "a", "x", hidden); err != nil {
			t.Fatal(err)
		}
		if h, _ := s.HiddenPlayers(ctx, "a"); h["x"] != hidden {
			t.Error("hidden", hidden)
		}
	}
}
