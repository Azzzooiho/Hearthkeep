// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

// These tests download and run the real servers of Terraria, BeamMP,
// Valheim and Palworld. They need Docker and must run as a non-root user in
// the docker group:
//
//	HEARTHKEEP_E2E_TERRARIA=1 go test -tags integration -run Terraria -v ./internal/app/
//
// Terraria needs terraria.org, BeamMP GitHub's API, Valheim and Palworld
// Steam (without login), about 2 GB and 8 GB of disk.

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/config"
	builtin "github.com/azzzooiho/hearthkeep/templates"
)

type gameRun struct {
	t        *testing.T
	p        *testPanel
	id, base string
}

// runGame creates a server and waits until it is installed.
func runGame(t *testing.T, gate, template string, settings, ports map[string]any) *gameRun {
	t.Helper()
	return runGameOn(t, newE2EPanel(t, gate), template, settings, ports)
}

func runGameOn(t *testing.T, p *testPanel, template string, settings, ports map[string]any) *gameRun {
	t.Helper()
	code, body, _ := p.do("POST", "/api/v1/instances", map[string]any{
		"name": "E2E " + template, "templateId": template, "settings": settings, "ports": ports,
	}, nil)
	if code != 201 {
		t.Fatalf("create: %d %v", code, body)
	}
	g := &gameRun{t: t, p: p, id: body["id"].(string)}
	g.base = "/api/v1/instances/" + g.id
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("console:\n%s", strings.Join(g.console(), "\n"))
		}
		_, _, _ = p.do("POST", g.base+"/actions/kill", nil, nil)
		time.Sleep(time.Second)
		_, _, _ = p.do("DELETE", g.base, nil, nil)
	})
	b := waitFor(t, p, g.base, "install", 25*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
	t.Logf("installed %v", b["installed"])
	return g
}

// console returns the recent console lines.
func (g *gameRun) console() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	c, _, err := g.p.dialConsole(ctx, g.id)
	if err != nil {
		return nil
	}
	defer func() { _ = c.CloseNow() }()
	c.SetReadLimit(-1)
	var out []string
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			return out
		}
		var msg struct {
			Lines []struct {
				Text string `json:"x"`
			}
		}
		if json.Unmarshal(data, &msg) == nil {
			for _, l := range msg.Lines {
				out = append(out, l.Text)
			}
		}
	}
}

func (g *gameRun) must(code int, method, path string, body any) map[string]any {
	g.t.Helper()
	got, res, _ := g.p.do(method, g.base+path, body, nil)
	if got != code {
		g.t.Fatalf("%s %s: %d %v", method, path, got, res)
	}
	return res
}

func (g *gameRun) start(timeout time.Duration) {
	g.t.Helper()
	g.must(202, "POST", "/actions/start", nil)
	at := time.Now()
	waitFor(g.t, g.p, g.base, "ready", timeout, func(b map[string]any) bool { return b["state"] == "running" })
	g.t.Logf("ready after %s", time.Since(at).Round(time.Second))
}

// stop stops the server and expects a clean exit.
func (g *gameRun) stop() {
	g.t.Helper()
	g.must(202, "POST", "/actions/stop", nil)
	b := waitFor(g.t, g.p, g.base, "stop", 3*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
	if ec, ok := b["exitCode"].(float64); !ok || ec != 0 {
		g.t.Fatalf("not a clean stop: %v", b)
	}
}

// waitLine waits until the console has a line with the text.
func (g *gameRun) waitLine(text string) string {
	g.t.Helper()
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(time.Second) {
		for _, l := range g.console() {
			if strings.Contains(l, text) {
				return l
			}
		}
	}
	g.t.Fatalf("no console line with %q", text)
	return ""
}

// file returns a file from the server's data folder on the host.
func (g *gameRun) file(path string) string {
	return filepath.Join(g.p.app.Cfg.InstancesDir(), g.id, path)
}

func TestTerrariaEndToEnd(t *testing.T) {
	port := freeTCPPort(t)
	g := runGame(t, "HEARTHKEEP_E2E_TERRARIA", "terraria",
		map[string]any{"world": "Our world", "world_size": "1", "password": "a:b #1", "max_players": 5, "motd": "Hi: all!"}, map[string]any{"game": port})
	g.start(5 * time.Minute)
	g.must(204, "POST", "/command", map[string]any{"line": "say hello"})
	g.waitLine("<Server> hello")
	// The server understood the password as it was typed.
	g.must(204, "POST", "/command", map[string]any{"line": "password"})
	g.waitLine("a:b #1")
	g.must(204, "POST", "/command", map[string]any{"line": "motd"})
	g.waitLine("Hi: all!")
	g.stop()
	if st, err := os.Stat(g.file("worlds/Our world.wld")); err != nil || st.Size() < 100_000 {
		t.Fatalf("world: %v %v", st, err)
	}
	// The second start loads the same world.
	g.start(3 * time.Minute)
	g.stop()
}

// TestBeamMPEndToEnd has no key, so it ends where the server asks for one.
// HEARTHKEEP_E2E_BEAMMP_PINNED=1 downloads v3.9.4 without asking GitHub's
// API for the list of releases.
func TestBeamMPEndToEnd(t *testing.T) {
	id := "beammp"
	p := newE2EPanelWith(t, "HEARTHKEEP_E2E_BEAMMP", func(cfg *config.Config) {
		if os.Getenv("HEARTHKEEP_E2E_BEAMMP_PINNED") == "" {
			return
		}
		id = "beammp-pinned"
		data, err := builtin.FS().Open("beammp/template.yaml")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = data.Close() }()
		text, err := io.ReadAll(data)
		if err != nil {
			t.Fatal(err)
		}
		before, rest, _ := strings.Cut(string(text), "  github:\n")
		_, after, ok := strings.Cut(rest, "  path: BeamMP-Server\n")
		if !ok {
			t.Fatal("the template's download section changed")
		}
		pinned := strings.Replace(before, "id: beammp\n", "id: "+id+"\n", 1) + `  versions:
    - id: v3.9.4
      url: https://github.com/BeamMP/BeamMP-Server/releases/download/v3.9.4/BeamMP-Server.debian.12.x86_64
      sha256: 39c024868bf9b9f04da4bae405bacf618e1993c2bf7866657f19b6884573c298
  path: BeamMP-Server
` + after
		dir := filepath.Join(cfg.DataDir, "templates", id)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "template.yaml"), []byte(pinned), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	g := runGameOn(t, p, id, map[string]any{"server_name": "E2E"}, map[string]any{"game": freeTCPPort(t)})
	g.must(202, "POST", "/actions/start", nil)
	for end := time.Now().Add(time.Minute); ; time.Sleep(time.Second) {
		if js, _ := json.Marshal(g.must(200, "GET", "", nil)["problem"]); strings.Contains(string(js), "key is missing") {
			break
		}
		if time.Now().After(end) {
			t.Fatal("no explanation for the missing key")
		}
	}
	g.must(202, "POST", "/actions/stop", nil)
	waitFor(t, g.p, g.base, "stop", time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
	if id == "beammp" {
		return // do not send a made-up key to BeamMP's servers from CI
	}
	const key = "0123abcd-0123-0123-0123-0123456789ab"
	g.must(200, "PUT", "/settings", map[string]any{"values": map[string]any{"auth_key": key}})
	g.start(time.Minute)
	g.must(204, "POST", "/command", map[string]any{"line": "list"})
	g.waitLine("No players online")
	g.stop()
	t.Logf("console:\n%s", strings.Join(g.console(), "\n"))
	if js, _ := json.Marshal(g.must(200, "GET", "/settings", nil)); strings.Contains(string(js), key) {
		t.Fatal("the key comes back from the API")
	}
	_ = filepath.WalkDir(g.file("."), func(path string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if data, _ := os.ReadFile(path); strings.Contains(string(data), key) { //nolint:gosec // test folder
				t.Errorf("the key is written in %s", path)
			}
		}
		return nil
	})
}

func TestValheimEndToEnd(t *testing.T) {
	g := runGame(t, "HEARTHKEEP_E2E_VALHEIM", "valheim", map[string]any{"world": "Test", "password": "secret-word", "server_name": "E2E server"},
		map[string]any{"game": freeTCPPort(t)})
	entries, _ := os.ReadDir(g.file("."))
	for _, e := range entries {
		t.Logf("file %s", e.Name())
	}
	g.start(10 * time.Minute)
	time.Sleep(20 * time.Second)
	g.stop()
	t.Logf("console:\n%s", strings.Join(g.console(), "\n"))
	found, _ := filepath.Glob(g.file("saves/worlds_local/*"))
	if len(found) == 0 {
		t.Fatal("no saved world")
	}
	t.Logf("saves: %v", found)
}

func TestPalworldEndToEnd(t *testing.T) {
	g := runGame(t, "HEARTHKEEP_E2E_PALWORLD", "palworld", map[string]any{"server_name": "E2E, (test)", "password": "pw", "exp_rate": 2, "memory": 8192},
		map[string]any{"game": freeTCPPort(t)})
	g.start(10 * time.Minute)
	for end := time.Now().Add(time.Minute); ; time.Sleep(2 * time.Second) {
		if pl, ok := g.must(200, "GET", "/players", nil)["players"].(map[string]any); ok {
			if pl["online"].(float64) != 0 || pl["max"].(float64) != 16 {
				t.Fatalf("players: %v", pl)
			}
			break
		}
		if time.Now().After(end) {
			t.Fatal("no answer over RCON")
		}
	}
	g.must(204, "POST", "/command", map[string]any{"line": "Info"})
	g.waitLine("E2E, (test)")
	g.stop()
	if found, _ := filepath.Glob(g.file("Pal/Saved/SaveGames/0/*/Level.sav")); len(found) == 0 {
		t.Fatal("no saved world")
	}
}
