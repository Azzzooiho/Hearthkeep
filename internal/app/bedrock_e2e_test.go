// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

// TestBedrockEndToEnd installs and runs a real Minecraft Bedrock server on
// the host's network. It needs Docker, internet access to Mojang's download
// site and Docker Hub, and must run as a non-root user in the docker group:
//
//	HEARTHKEEP_E2E_BEDROCK=1 go test -tags integration -run Bedrock -v ./internal/app/
//
// In online mode (the default) the server must reach Microsoft's Minecraft
// services or it stops after a minute. Where it cannot, such as behind a
// restrictive proxy, set HEARTHKEEP_E2E_BEDROCK_OFFLINE=1.

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestBedrockEndToEnd(t *testing.T) {
	p := newE2EPanel(t, "HEARTHKEEP_E2E_BEDROCK")
	game := freeTCPPort(t)
	online := os.Getenv("HEARTHKEEP_E2E_BEDROCK_OFFLINE") == ""
	code, body, _ := p.do("POST", "/api/v1/instances", map[string]any{
		"name": "E2E Bedrock", "templateId": "minecraft-bedrock", "acceptEula": true,
		"settings": map[string]any{"memory": 1024, "level_seed": "hearthkeep", "view_distance": 10, "max_players": 7, "online_mode": online},
		"ports":    map[string]any{"game": game, "game_udp": game},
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
	code, body, _ = p.do("GET", base+"/files?path=keys", nil, nil)
	if code != 200 || !strings.Contains(strings.Join(entryNames(body), ","), "server_identity_key.pem") {
		t.Fatalf("no identity key: %d %v", code, body)
	}

	if code, body, _ = p.do("POST", base+"/actions/start", nil, nil); code != 202 {
		t.Fatalf("start: %d %v", code, body)
	}
	waitFor(t, p, base, "ready", 5*time.Minute, func(b map[string]any) bool { return b["state"] == "running" })

	// Nobody is online; the maximum comes from the setting.
	_, body, _ = p.do("GET", base+"/players", nil, nil)
	if pl, ok := body["players"].(map[string]any); !ok || pl["online"].(float64) != 0 || pl["max"].(float64) != 7 {
		t.Fatalf("players: %v", body)
	}

	if code, body, _ = p.do("POST", base+"/command", map[string]any{"line": "say hello from the test"}, nil); code != 204 {
		t.Fatalf("command: %d %v", code, body)
	}

	// A backup of the running server: save hold, save query, copy, save resume.
	if code, body, _ = p.do("POST", base+"/backups", map[string]any{"note": "e2e"}, nil); code != 202 {
		t.Fatalf("backup: %d %v", code, body)
	}
	backupID := body["id"].(string)
	bk := waitBackup(t, p, base)
	if bk["files"].(float64) < 5 {
		t.Fatalf("backup looks empty: %v", bk)
	}
	t.Logf("backup: %v files, %v bytes compressed to %v", bk["files"], bk["bytes"], bk["size"])
	if code, body, _ = p.do("POST", base+"/command", map[string]any{"line": "say still here"}, nil); code != 204 {
		t.Fatalf("command after backup: %d %v", code, body)
	}

	if code, body, _ = p.do("POST", base+"/actions/stop", nil, nil); code != 202 {
		t.Fatalf("stop: %d %v", code, body)
	}
	b = waitFor(t, p, base, "stop", 2*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
	if ec, ok := b["exitCode"].(float64); !ok || ec != 0 {
		t.Fatalf("the server did not stop cleanly: %v", b)
	}
	world := "worlds/Bedrock%20level"
	code, body, _ = p.do("GET", base+"/files?path="+world, nil, nil)
	if code != 200 || !strings.Contains(strings.Join(entryNames(body), ","), "level.dat") {
		t.Fatalf("world not saved: %d %v", code, body)
	}

	// Restoring the backup brings the world back.
	if code, body, _ = p.do("POST", base+"/files/delete", map[string]any{"paths": []string{"worlds"}}, nil); code != 204 {
		t.Fatalf("delete world: %d %v", code, body)
	}
	if code, body, _ = p.do("POST", base+"/backups/"+backupID+"/restore", map[string]any{"safetyBackup": false}, nil); code != 202 {
		t.Fatalf("restore: %d %v", code, body)
	}
	waitFor(t, p, base, "restore", 5*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" && b["busy"] == nil })
	code, body, _ = p.do("GET", base+"/files?path="+world, nil, nil)
	if code != 200 || !strings.Contains(strings.Join(entryNames(body), ","), "level.dat") {
		t.Fatalf("world not restored: %d %v", code, body)
	}

	// The restored world starts.
	if code, body, _ = p.do("POST", base+"/actions/start", nil, nil); code != 202 {
		t.Fatalf("start after restore: %d %v", code, body)
	}
	waitFor(t, p, base, "ready after restore", 5*time.Minute, func(b map[string]any) bool { return b["state"] == "running" })
	if code, body, _ = p.do("POST", base+"/actions/stop", nil, nil); code != 202 {
		t.Fatalf("stop: %d %v", code, body)
	}
	waitFor(t, p, base, "stop", 2*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })

	// Download the world, bring it back as a second one, and play in it.
	code, file := p.raw("GET", base+"/worlds/download?folder="+strings.TrimPrefix(world, "worlds/"), "", nil)
	if code != 200 {
		t.Fatalf("download: %d %.300s", code, file)
	}
	sendE2E(t, p, base+"/worlds/upload?name=Mine.mcworld", []byte(file))
	ws := p.mustDo(200, "POST", base+"/worlds/check", map[string]any{"name": "Mine.mcworld"})["worlds"].([]any)
	t.Logf("found %v", ws)
	if len(ws) != 1 || ws[0].(map[string]any)["version"] == nil {
		t.Fatalf("check: %v", ws)
	}
	got := p.mustDo(200, "POST", base+"/worlds/import", map[string]any{"folder": ws[0].(map[string]any)["folder"]})
	t.Logf("imported %v", got)
	p.mustDo(202, "POST", base+"/actions/start", nil)
	waitFor(t, p, base, "ready with the imported world", 5*time.Minute, func(b map[string]any) bool { return b["state"] == "running" })
	p.mustDo(202, "POST", base+"/actions/stop", nil)
	waitFor(t, p, base, "stop", 2*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
	list := p.mustDo(200, "GET", base+"/worlds", nil)["worlds"].([]any)
	t.Logf("after %v", list)
	if len(list) != 2 {
		t.Errorf("worlds: %v", list)
	}
}
