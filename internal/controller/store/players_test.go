// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPlayTime(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if err := s.CreateInstance(ctx, Instance{ID: "a", Name: "a", TemplateID: "t", NodeID: "local"}); err != nil {
		t.Fatal(err)
	}
	t0 := time.Unix(1_800_000_000, 0)
	at := func(sec int) time.Time { return t0.Add(time.Duration(sec) * time.Second) }
	played := func(name string) int {
		t.Helper()
		l, err := s.SeenPlayers(ctx, "a", 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range l {
			if p.Name == name {
				return int(p.PlayTime.Seconds())
			}
		}
		return -1
	}
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	online := func(sec int, names ...string) {
		t.Helper()
		do(s.PlayersOnline(ctx, "a", names, map[string]string{"Alex": "id1"}, at(sec)))
	}
	online(0, "Alex")
	online(30, "Alex", "Steve")
	online(60, "Steve")
	online(90, "Alex")  // was away: 60..90 does not count
	online(120, "Alex") // +30
	if played("Alex") != 60 || played("Steve") != 30 {
		t.Fatalf("Alex %d, Steve %d", played("Alex"), played("Steve"))
	}
	online(420, "Alex") // the panel restarted meanwhile: still counts
	if played("Alex") != 360 {
		t.Fatalf("after a short gap: %d", played("Alex"))
	}
	online(5000, "Alex") // nobody watched for too long: does not
	if played("Alex") != 360 {
		t.Fatalf("after a long gap: %d", played("Alex"))
	}

	// Joins and leaves from a log, read twice after a panel restart.
	log := func() {
		do(s.PlayerJoined(ctx, "a", "Bo", "7", at(100)))
		do(s.PlayerLeft(ctx, "a", "Bo", at(145)))
		do(s.PlayerJoined(ctx, "a", "Bo", "", at(200)))
		do(s.PlayerLeft(ctx, "a", "Bo", at(205)))
	}
	log()
	log()
	if played("Bo") != 50 {
		t.Fatalf("log players: %d", played("Bo"))
	}
	// A new run of the server ends everyone's session.
	online(6000, "Alex")
	do(s.ServerStarted(ctx, "a", at(6100)))
	before := played("Alex")
	online(6130, "Alex")
	if played("Alex") != before {
		t.Fatalf("time before the restart counted: %d, %d", before, played("Alex"))
	}
	l, _ := s.SeenPlayers(ctx, "a", 10)
	for _, p := range l {
		if (p.Name == "Alex" && p.AccountID != "id1") || (p.Name == "Bo" && p.AccountID != "7") {
			t.Errorf("account ID lost: %+v", p)
		}
	}
}

func TestJoinPages(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if err := s.CreateInstance(ctx, Instance{ID: "a", Name: "a", TemplateID: "t", NodeID: "local"}); err != nil {
		t.Fatal(err)
	}
	p, err := s.JoinPage(ctx, "a")
	if err != nil || p.Place != "internet" || p.Token != "" {
		t.Fatalf("%+v %v", p, err)
	}
	p.Token, p.Place = "tok", "home"
	if err := s.SetJoinPage(ctx, p); err != nil {
		t.Fatal(err)
	}
	if got, err := s.JoinPageByToken(ctx, "tok", time.Now()); err != nil || got != p {
		t.Fatalf("%+v %v", got, err)
	}
	p.Token = ""
	if err := s.SetJoinPage(ctx, p); err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{"tok", ""} {
		if _, err := s.JoinPageByToken(ctx, tok, time.Now()); !errors.Is(err, ErrNotFound) {
			t.Errorf("token %q: %v", tok, err)
		}
	}
}
