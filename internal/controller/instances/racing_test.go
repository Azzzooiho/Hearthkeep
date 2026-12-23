// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/racing"
)

func TestEntryListRoundTrip(t *testing.T) {
	src := []byte("; my grid\r\n[CAR_1]\r\nMODEL=ks_bmw_m3_e30\r\nSKIN=red\r\nAI=fixed\r\n\r\n[CAR_0]\r\nMODEL=abarth500\r\nSKIN=0_white_scorpion\r\nGUID=7656119\r\nBALLAST=20\r\n")
	es := racing.ParseEntries(src)
	if len(es) != 2 || es[0].Model != "abarth500" || es[0].Ballast != 20 || es[1].Extra["AI"] != "fixed" {
		t.Fatalf("parsed: %+v", es)
	}
	out := string(racing.RenderEntries(src, es))
	if !strings.Contains(out, "; my grid") || !strings.Contains(out, "\r\n") || strings.Index(out, "abarth500") > strings.Index(out, "ks_bmw_m3_e30") {
		t.Fatalf("rendered:\n%s", out)
	}
	if again := racing.ParseEntries([]byte(out)); len(again) != 2 || again[1].Extra["AI"] != "fixed" || again[0].GUID != "7656119" {
		t.Fatalf("round trip: %+v", again)
	}
}

func TestEntryListAndContent(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	in, err := h.m.Create(ctx, CreateInput{Name: "AC", TemplateID: "assetto-corsa-assettoserver", By: "admin",
		Ports: map[string]int{"game": freePort(t), "game_udp": freePort(t), "http": freePort(t), "rcon": freePort(t)}})
	if err != nil {
		t.Fatal(err)
	}
	// Installing needs GitHub and Docker; the seeded files are what matter here.
	h.writeFile(t, in.ID, "cfg/server_cfg.ini", "[SERVER]\nNAME=x\nTRACK=imola\n")
	h.writeFile(t, in.ID, "cfg/entry_list.ini", "[CAR_0]\nMODEL=abarth500\nSKIN=0_white_scorpion\n")

	es, err := h.m.EntryList(ctx, in.ID)
	if err != nil || len(es) != 1 {
		t.Fatalf("entry list: %+v, %v", es, err)
	}
	es = append(es, Entry{Model: "ks_mazda_mx5_cup", Skin: "00_official", DriverName: "Alex"}, Entry{Model: "abarth500"})
	if err := h.m.SetEntryList(ctx, in.ID, es); err != nil {
		t.Fatal(err)
	}
	cfg := h.agent.file(in.ID, "cfg/server_cfg.ini")
	if !strings.Contains(cfg, "MAX_CLIENTS=3") || !strings.Contains(cfg, "NAME=x") {
		t.Fatalf("server_cfg.ini:\n%s", cfg)
	}
	if got := h.agent.file(in.ID, "cfg/entry_list.ini"); !strings.Contains(got, "[CAR_2]") || !strings.Contains(got, "DRIVERNAME=Alex") {
		t.Fatalf("entry_list.ini:\n%s", got)
	}
	for _, bad := range [][]Entry{nil, {{Model: "../x"}}, {{Model: "a", GUID: "abc"}}, {{Model: "a", DriverName: "x\n[SERVER]"}}, {{Model: "a", Extra: map[string]string{"MODEL": "b"}}}} {
		if err := h.m.SetEntryList(ctx, in.ID, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}

	// A zip with a car at the top and a track inside a content/ folder.
	up := zipOf(t, map[string][]byte{
		"my_car/data.acd":                               []byte("acd"),
		"my_car/skins/red/livery.png":                   []byte("png"),
		"my_car/ui/ui_car.json":                         []byte("{\"name\": \"My\tCar\"}"),
		"pack/content/tracks/ring/data/surfaces.ini":    []byte("x"),
		"pack/content/tracks/ring/gp/data/surfaces.ini": []byte("x"),
		"pack/content/tracks/ring/ui/ui_track.json":     []byte(`{"name":"The Ring"}`),
		"readme.txt": []byte("hi"),
	})
	h.writeFile(t, in.ID, ".hearthkeep/uploads/c.zip", string(up))
	cars, tracks, err := h.m.InstallContent(ctx, in.ID, ".hearthkeep/uploads/c.zip")
	if err != nil {
		t.Fatal(err)
	}
	if len(cars) != 1 || cars[0] != "my_car" || len(tracks) != 1 || tracks[0] != "ring" {
		t.Fatalf("installed: %v %v", cars, tracks)
	}
	c, err := h.m.Content(ctx, in.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Cars) != 1 || c.Cars[0].Name != "My Car" || len(c.Cars[0].Skins) != 1 || c.Cars[0].Skins[0] != "red" {
		t.Fatalf("cars: %+v", c.Cars)
	}
	if len(c.Tracks) != 1 || c.Tracks[0].Name != "The Ring" || strings.Join(c.Tracks[0].Layouts, ",") != ",gp" {
		t.Fatalf("tracks: %+v", c.Tracks)
	}
	h.writeFile(t, in.ID, ".hearthkeep/uploads/empty.zip", string(zipOf(t, map[string][]byte{"readme.txt": []byte("hi")})))
	if _, _, err := h.m.InstallContent(ctx, in.ID, ".hearthkeep/uploads/empty.zip"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty upload: %v", err)
	}
}
