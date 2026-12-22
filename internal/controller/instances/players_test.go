// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
)

func TestPlayerLog(t *testing.T) {
	tpl := &templates.Template{Players: &templates.Players{Log: &templates.PlayersLog{
		Join:  `Player connected: (?P<name>[^,]+), xuid: (?P<id>\d*)`,
		Leave: `Player disconnected: (?P<name>[^,]+), xuid: (?P<id>\d*)`,
	}}}
	pl := newPlayerLog(tpl, nil)
	if ev := pl.line("[INFO] Server started."); ev != nil {
		t.Fatalf("unrelated line gave %+v", ev)
	}
	ev := pl.line("[2026-12-19 INFO] Player connected: Steve Two, xuid: 2535")
	if ev == nil || !ev.joined || ev.name != "Steve Two" || ev.id != "2535" {
		t.Fatalf("join: %+v", ev)
	}
	pl.line("Player connected: Alex, xuid: 1")
	pl.line("Player connected: Alex, xuid: 1") // a repeat is not a second player
	if p := pl.players(); p.Online != 2 || strings.Join(p.Names, ",") != "Steve Two,Alex" {
		t.Fatalf("online: %+v", p)
	}
	ev = pl.line("Player disconnected: Steve Two, xuid: 2535, pfid: x")
	if ev == nil || ev.joined {
		t.Fatalf("leave: %+v", ev)
	}
	if p := pl.players(); p.Online != 1 || p.Names[0] != "Alex" {
		t.Fatalf("after leave: %+v", p)
	}
}

func TestParseHTTPPlayers(t *testing.T) {
	p, err := parseHTTPPlayers([]byte(`{"clients":3,"maxclients":24,"track":"imola"}`), "clients", "maxclients")
	if err != nil || p.Online != 3 || p.Max != 24 {
		t.Fatalf("got %+v, %v", p, err)
	}
	if _, err := parseHTTPPlayers([]byte(`{"track":"imola"}`), "clients", ""); err == nil {
		t.Error("a missing count must be an error")
	}
	if _, err := parseHTTPPlayers([]byte(`<html>`), "clients", ""); err == nil {
		t.Error("non-JSON must be an error")
	}
}

func TestPlayerLogCount(t *testing.T) {
	tpl := &templates.Template{Players: &templates.Players{Log: &templates.PlayersLog{
		Count: `(?P<online>\d+) client\(s\) online`,
	}}}
	pl := newPlayerLog(tpl, nil)
	if p := pl.players(); p.Online != 0 {
		t.Fatalf("start: %+v", p)
	}
	if ev := pl.line("Session changed: NONE -> PRACTICE"); ev != nil {
		t.Fatalf("unrelated line gave %+v", ev)
	}
	if ev := pl.line("3 client(s) online"); ev == nil || ev.joined {
		t.Fatalf("count: %+v", ev)
	}
	if p := pl.players(); p.Online != 3 || len(p.Names) != 0 {
		t.Fatalf("online: %+v", p)
	}
}

// Valheim logs who joins and, every few minutes, how many are on, but not
// who leaves.
func TestPlayerLogJoinAndCount(t *testing.T) {
	tpl := &templates.Template{Players: &templates.Players{Log: &templates.PlayersLog{
		Join: `Got character ZDOID from (?P<name>.+) : `, Count: `Connections (?P<online>\d+) ZDOS`,
	}}}
	pl := newPlayerLog(tpl, nil)
	pl.line("Connections 0 ZDOS:5")
	for _, l := range []string{"Got character ZDOID from Ann : 1:1", "Got character ZDOID from Bo B : 2:1", "Got character ZDOID from Ann : 0:0"} {
		if ev := pl.line(l); ev == nil || !ev.joined {
			t.Fatalf("%q: %+v", l, ev)
		}
	}
	if p := pl.players(); p.Online != 2 || !slices.Equal(p.Names, []string{"Ann", "Bo B"}) {
		t.Fatalf("after joins: %+v", p)
	}
	ev := pl.line("Connections 1 ZDOS:5")
	if p := pl.players(); p.Online != 1 || len(p.Names) != 0 || len(ev.left) != 2 {
		t.Fatalf("one left: %+v %+v", p, ev)
	}
	pl.line("Connections 0 ZDOS:5")
	if p := pl.players(); p.Online != 0 {
		t.Fatalf("empty: %+v", p)
	}
}

func TestEachPlayer(t *testing.T) {
	re := regexp.MustCompile(`^\d+\.\s*(?P<name>[^,]+),`)
	if p := eachPlayer(re, "No Players Connected"); p.Online != 0 {
		t.Fatalf("empty: %+v", p)
	}
	p := eachPlayer(re, "0. Rex Tamer, 0002a1b2c3\n1. Dodo, 0002ffff \n")
	if p.Online != 2 || strings.Join(p.Names, "|") != "Rex Tamer|Dodo" {
		t.Fatalf("%+v", p)
	}
}
