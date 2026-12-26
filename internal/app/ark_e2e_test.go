// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

// TestARKSurvivalEvolvedEndToEnd installs and runs the real ARK: Survival
// Evolved server. It downloads about 22 GB and needs 8 GiB of memory, so
// it is not part of the usual checks:
//
//	HEARTHKEEP_E2E_ARK=1 go test -tags integration -timeout 60m -run ARK -v ./internal/app/

import (
	"bytes"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

// steamInfo asks a server for what Steam's server list shows.
func steamInfo(t *testing.T, port int) (name string, max int, password bool) {
	t.Helper()
	c, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", port)) //nolint:noctx // a test
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	ask := []byte("\xff\xff\xff\xffTSource Engine Query\x00")
	buf := make([]byte, 4096)
	send := ask
	for range 10 {
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		_, _ = c.Write(send)
		n, err := c.Read(buf)
		if err != nil || n < 9 {
			continue
		}
		if buf[4] == 'A' { // a number to send back
			send = append(bytes.Clone(ask), buf[5:9]...)
			continue
		}
		parts := bytes.SplitN(buf[6:n], []byte{0}, 5)
		rest := parts[4] // app id (2), players, max, bots, type, system, password
		return string(parts[0]), int(rest[3]), rest[7] == 1
	}
	t.Fatal("no answer for Steam's server list")
	return "", 0, false
}

func TestARKSurvivalEvolvedEndToEnd(t *testing.T) {
	p := newE2EPanel(t, "HEARTHKEEP_E2E_ARK")
	const game, query = 7787, 27025
	code, body, _ := p.do("POST", "/api/v1/instances", map[string]any{
		"name": "E2E ARK", "templateId": "ark-survival-evolved",
		"settings": map[string]any{"session_name": "Hearthkeep trial", "password": "let me in", "max_players": 12, "xp_multiplier": 2.5, "cluster_id": "trial"},
		"ports":    map[string]any{"game": game, "query": query, "rcon": freeTCPPort(t)},
	}, nil)
	if code != 201 {
		t.Fatalf("create: %d %v", code, body)
	}
	base := "/api/v1/instances/" + body["id"].(string)
	t.Cleanup(func() {
		logTail(t, p, base)
		_, _, _ = p.do("POST", base+"/actions/kill", nil, nil)
		time.Sleep(time.Second)
		_, _, _ = p.do("DELETE", base, nil, nil)
	})
	waitFor(t, p, base, "install", 30*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })

	ini := base + "/files/text?path=ShooterGame/Saved/Config/LinuxServer/GameUserSettings.ini"
	// Twice: the game rewrites its settings when it stops.
	for round := range 2 {
		began := time.Now()
		p.mustDo(202, "POST", base+"/actions/start", nil)
		waitFor(t, p, base, "ready", 6*time.Minute, func(b map[string]any) bool { return b["state"] == "running" })
		t.Logf("round %d: ready after %s", round, time.Since(began).Round(time.Second))

		// The game fills in the player limit a moment after it is ready.
		for end := time.Now().Add(time.Minute); ; time.Sleep(2 * time.Second) {
			name, most, password := steamInfo(t, query)
			if strings.HasPrefix(name, "Hearthkeep trial") && most == 12 {
				t.Logf("Steam sees %q after %s, password %v", name, time.Since(began).Round(time.Second), password)
				break
			}
			if time.Now().After(end) {
				t.Fatalf("Steam sees %q, %d players", name, most)
			}
		}
		text := p.mustDo(200, "GET", ini, nil)["content"].(string)
		for _, want := range []string{"XPMultiplier=2.5", "ServerPassword=let me in"} {
			if !strings.Contains(text, want) {
				t.Fatalf("the game threw %s away:\n%.1500s", want, text)
			}
		}
		for end := time.Now().Add(time.Minute); ; time.Sleep(2 * time.Second) {
			_, body, _ = p.do("GET", base+"/players", nil, nil)
			if pl, ok := body["players"].(map[string]any); ok {
				if pl["online"] != 0.0 || pl["max"] != 12.0 {
					t.Fatalf("players: %v", pl)
				}
				break
			}
			if time.Now().After(end) {
				t.Fatal("no player count over RCON")
			}
		}
		p.mustDo(204, "POST", base+"/command", map[string]any{"line": "ServerChat hello from the test"})

		began = time.Now()
		p.mustDo(202, "POST", base+"/actions/stop", nil)
		b := waitFor(t, p, base, "stop", 4*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
		t.Logf("round %d: stopped after %s: %v %v", round, time.Since(began).Round(time.Second), b["exitCode"], b["message"])
		p.mustDo(200, "GET", base+"/files?path=ShooterGame/Saved/SavedArks", nil)
	}
}
