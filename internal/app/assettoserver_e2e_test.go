// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

// TestAssettoServerEndToEnd runs a real AssettoServer with no car or track
// content (it starts without them). It needs Docker and Docker Hub, and
// must run as a non-root user in the docker group:
//
//	HEARTHKEEP_E2E_ASSETTOSERVER=1 go test -tags integration -run AssettoServer -v ./internal/app/
//
// HEARTHKEEP_E2E_ASSETTOSERVER_VERSION picks the version (default 0.0.54),
// so the test does not need GitHub's API.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAssettoServerEndToEnd(t *testing.T) {
	p := newE2EPanel(t, "HEARTHKEEP_E2E_ASSETTOSERVER")
	version := os.Getenv("HEARTHKEEP_E2E_ASSETTOSERVER_VERSION")
	if version == "" {
		version = "0.0.54"
	}
	web := freeTCPPort(t)
	code, body, _ := p.do("POST", "/api/v1/instances", map[string]any{
		"name": "E2E AC", "templateId": "assetto-corsa-assettoserver",
		"settings": map[string]any{"version": version, "server_name": "Hearthkeep test"},
		"ports":    map[string]any{"game": freeTCPPort(t), "game_udp": freeTCPPort(t), "http": web, "rcon": freeTCPPort(t)},
	}, nil)
	if code != 201 {
		t.Fatalf("create: %d %v", code, body)
	}
	id := body["id"].(string)
	base := "/api/v1/instances/" + id
	t.Cleanup(func() {
		_, _, _ = p.do("POST", base+"/actions/kill", nil, nil)
		time.Sleep(time.Second)
		_, _, _ = p.do("DELETE", base, nil, nil)
	})
	b := waitFor(t, p, base, "install", 10*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
	t.Logf("installed %v", b["installed"])

	// The server downloads this file from GitHub when it is missing; give
	// it one so the test works offline.
	if code, body, _ = p.do("PUT", base+"/files/text", map[string]any{"path": "cfg/data_track_params.ini",
		"content": "[imola]\nNAME=Imola\nLATITUDE=44.3439\nLONGITUDE=11.7167\nTIMEZONE=Europe/Rome\n"}, nil); code != 200 {
		t.Fatalf("track params: %d %v", code, body)
	}

	// Every car on the grid needs its data.acd (an anti-cheat check); the
	// real file comes with the car's folder.
	if code, body, _ = p.do("PUT", base+"/files/text", map[string]any{"path": "content/cars/abarth500/data.acd", "content": "placeholder"}, nil); code != 200 {
		t.Fatalf("data.acd: %d %v", code, body)
	}

	// Three cars on the grid: the player limit follows.
	if code, body, _ = p.do("PUT", base+"/entry-list", map[string]any{"entries": []map[string]any{
		{"model": "abarth500", "skin": "0_white_scorpion"}, {"model": "abarth500"}, {"model": "abarth500", "driverName": "Test"},
	}}, nil); code != 200 {
		t.Fatalf("entry list: %d %v", code, body)
	}

	if code, body, _ = p.do("POST", base+"/actions/start", nil, nil); code != 202 {
		t.Fatalf("start: %d %v", code, body)
	}
	waitFor(t, p, base, "ready", 5*time.Minute, func(b map[string]any) bool { return b["state"] == "running" })

	// The player count comes from /INFO.
	deadline := time.Now().Add(time.Minute)
	for {
		_, body, _ = p.do("GET", base+"/players", nil, nil)
		if pl, ok := body["players"].(map[string]any); ok {
			if pl["online"].(float64) != 0 || pl["max"].(float64) != 3 {
				t.Fatalf("players: %v", pl)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no player count from /INFO")
		}
		time.Sleep(2 * time.Second)
	}

	// A race weekend replaces the running session, only when asked to.
	for f, text := range map[string]string{
		"content/tracks/imola/data/surfaces.ini": "[SURFACE_0]\nKEY=ROAD\n", "content/tracks/imola/ui/ui_track.json": `{"name":"Imola","pitboxes":"24"}`,
	} {
		if code, body, _ = p.do("PUT", base+"/files/text", map[string]any{"path": f, "content": text}, nil); code != 200 {
			t.Fatalf("%s: %d %v", f, code, body)
		}
	}
	plan := p.mustDo(200, "GET", base+"/race-weekend", nil)["now"].(map[string]any)
	plan["track"], plan["layout"] = "imola", ""
	for k, v := range map[string]string{"practice_minutes": "12", "qualify_minutes": "7", "race_laps": "9", "race_minutes": "0", "time": "15:30"} {
		plan["values"].(map[string]any)[k] = v
	}
	plan["grid"] = plan["grid"].([]any)[:2]
	p.mustDo(409, "PUT", base+"/race-weekend", map[string]any{"weekend": plan})
	p.mustDo(204, "PUT", base+"/race-weekend", map[string]any{"weekend": plan, "restart": true})
	var info map[string]any
	for end := time.Now().Add(2 * time.Minute); ; time.Sleep(time.Second) {
		if res, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/INFO", web)); err == nil { //nolint:noctx // a test
			b, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if json.Unmarshal(b, &info) == nil && info["maxclients"] == 2.0 {
				break
			}
		}
		if time.Now().After(end) {
			t.Fatalf("the weekend was not used: %v", info)
		}
	}
	t.Logf("%v", info)
	// Minutes are given as seconds, laps as laps.
	if fmt.Sprintf("%v %v %v", info["sessiontypes"], info["durations"], info["track"]) != "[1 2 3] [720 420 9] imola" {
		t.Errorf("sessions: %v %v %v", info["sessiontypes"], info["durations"], info["track"])
	}
	waitFor(t, p, base, "ready again", 2*time.Minute, func(b map[string]any) bool { return b["state"] == "running" && b["busy"] == nil })

	// RCON reaches the server.
	if code, body, _ = p.do("POST", base+"/command", map[string]any{"line": "say hello from the test"}, nil); code != 204 {
		t.Fatalf("command: %d %v", code, body)
	}

	// The server's own settings file got the RCON port and kept its defaults.
	code, body, _ = p.do("GET", base+"/files/text?path=cfg/extra_cfg.yml", nil, nil)
	if code != 200 || !strings.Contains(body["content"].(string), "RconPort:") {
		t.Fatalf("extra_cfg.yml: %d %v", code, body)
	}
	t.Logf("extra_cfg.yml has %d lines", strings.Count(body["content"].(string), "\n"))

	if code, body, _ = p.do("POST", base+"/actions/stop", nil, nil); code != 202 {
		t.Fatalf("stop: %d %v", code, body)
	}
	b = waitFor(t, p, base, "stop", 2*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
	if ec, ok := b["exitCode"].(float64); !ok || ec != 0 {
		t.Fatalf("the server did not stop cleanly: %v", b)
	}
}
