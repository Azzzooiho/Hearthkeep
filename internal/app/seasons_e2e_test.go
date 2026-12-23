// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"io"
	"math"
	"net/url"
	"strings"
	"testing"
	"time"
)

// playerFile is a small Java player file: 30 levels, far from the spawn.
func playerFile() []byte {
	b := []byte{10, 0, 0}
	b = append(b, "\x03\x00\x07XpLevel\x00\x00\x00\x1e\x09\x00\x03Pos\x06\x00\x00\x00\x03"...)
	for _, v := range []float64{99999, 80, 99999} {
		b = binary.BigEndian.AppendUint64(b, math.Float64bits(v))
	}
	b = append(b, 0)
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	_, _ = zw.Write(b)
	_ = zw.Close()
	return out.Bytes()
}

// TestMinecraftSeason ends a season on real Paper servers, with the old and
// the new way to lay out a world. It has the same needs as
// TestMinecraftEndToEnd.
func TestMinecraftSeason(t *testing.T) {
	p := newE2EPanel(t, "HEARTHKEEP_E2E_MINECRAFT")
	newest, _ := e2eVersions(t, p, "paper", 1)
	for _, version := range []string{"1.21.11", newest} {
		t.Run(version, func(t *testing.T) {
			p.t = t
			base := e2eServer(t, p, "paper", version)
			sendE2E(t, p, base+"/files/upload?path="+url.QueryEscape("cache/mojang_"+version+".jar"), mojangJar(t, version))
			until := func(what, state string) {
				t.Helper()
				waitFor(t, p, base, what, 5*time.Minute, func(b map[string]any) bool { return b["state"] == state })
			}
			log := func() string {
				t.Helper()
				return p.mustDo(200, "GET", base+"/files/text?path=logs/latest.log", nil)["content"].(string)
			}
			command := func(c string) {
				t.Helper()
				p.mustDo(204, "POST", base+"/command", map[string]any{"line": c})
			}
			p.mustDo(202, "POST", base+"/actions/start", nil)
			until("the first start", "running")
			keep := "keep_inventory"
			command("gamerule " + keep + " true")
			command("scoreboard objectives add oldworld dummy")
			command("save-all flush")
			time.Sleep(3 * time.Second)

			// Someone who played: the file is where this version keeps them.
			players := "world/playerdata"
			if !strings.HasPrefix(version, "1.") {
				players = "world/players/data"
			}
			who := "/" + notchID + ".dat"
			sendE2E(t, p, base+"/files/upload?path="+url.QueryEscape(players+who), playerFile())

			carry := map[string]any{"plugins": true, "settings": true, "gamerules": true, "whitelist": true, "inventories": true, "stats": false, "pluginData": false}
			pre := p.mustDo(200, "POST", base+"/seasons/preview", carry)
			t.Logf("preview: %v", pre)
			name := p.mustDo(200, "GET", base, nil)["name"]
			p.mustDo(202, "POST", base+"/seasons", map[string]any{"name": "The first", "seed": "404", "carry": carry, "confirm": name})
			for end := time.Now().Add(5 * time.Minute); ; time.Sleep(time.Second) {
				v := p.mustDo(200, "GET", base+"/seasons", nil)
				if v["step"] == nil {
					if len(v["seasons"].([]any)) != 2 {
						t.Fatalf("no new season: %v\n%v", v, p.mustDo(200, "GET", base, nil)["message"])
					}
					t.Logf("seasons: %v", v["seasons"])
					break
				}
				if time.Now().After(end) {
					t.Fatalf("still at %v", v["step"])
				}
			}
			until("the new world", "running") // it ran before, so it runs again

			// The panel hands the inventory back once the world is there.
			var file []byte
			for end := time.Now().Add(time.Minute); ; time.Sleep(time.Second) {
				if code, b := p.raw("GET", base+"/files/download?path="+url.QueryEscape(players+who), "", nil); code == 200 {
					file = []byte(b)
					break
				}
				if time.Now().After(end) {
					t.Fatal("the inventory did not come along")
				}
			}
			zr, err := gzip.NewReader(bytes.NewReader(file))
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(zr)
			if !bytes.Contains(raw, []byte("XpLevel\x00\x00\x00\x1e")) || bytes.Contains(raw, binary.BigEndian.AppendUint64(nil, math.Float64bits(99999))) {
				t.Errorf("the player: %q", raw)
			}

			command("seed")
			command("scoreboard objectives list")
			command("gamerule " + keep)
			time.Sleep(3 * time.Second)
			l := log()
			if !strings.Contains(l, "Seed: [404]") || strings.Contains(l, "oldworld") || !strings.Contains(strings.ReplaceAll(l, "set to: ", "set to "), keep+" is currently set to true") {
				t.Errorf("the new world:\n%s", l)
			}

			code, b := p.raw("GET", base+"/seasons/1/archive", "", nil)
			ar, err := zip.NewReader(strings.NewReader(b), int64(len(b)))
			if code != 200 || err != nil {
				t.Fatalf("the archive: %d, %v", code, err)
			}
			have := map[string]bool{}
			for _, f := range ar.File {
				have[f.Name] = true
			}
			if !have["world/level.dat"] || !have[players+who] {
				t.Errorf("the archive has %d files, but not the world", len(have))
			}
			t.Logf("the archive: %d files, %d bytes", len(have), len(b))
			p.mustDo(202, "POST", base+"/actions/stop", nil)
			until("the stop", "stopped")
		})
	}
}
