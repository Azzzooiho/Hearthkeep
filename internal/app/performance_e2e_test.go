// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestMinecraftPerformance uses spark, Chunky and BlueMap on real servers:
// it finds a crowd of cows, makes a part of the world in advance and draws
// the map. It has the same needs as TestMinecraftEndToEnd, and Modrinth.
func TestMinecraftPerformance(t *testing.T) {
	p := newE2EPanel(t, "HEARTHKEEP_E2E_PERFORMANCE")
	for _, flavor := range []string{"paper", "fabric"} {
		version, older := e2eVersions(t, p, flavor, 1)
		if flavor != "paper" {
			version = older // spark takes a few days for a new Minecraft
		}
		t.Run(flavor+" "+version, func(t *testing.T) {
			p.t = t
			testPerformance(t, p, flavor, version)
		})
	}
}

func testPerformance(t *testing.T, p *testPanel, flavor, version string) {
	base := e2eServer(t, p, flavor, version)
	t.Cleanup(func() {
		if t.Failed() {
			_, log := p.raw("GET", base+"/files/download?path=logs%2Flatest.log", "", nil)
			t.Log(log)
		}
	})
	start := func() {
		t.Helper()
		p.mustDo(202, "POST", base+"/actions/start", nil)
		waitFor(t, p, base, "ready", 5*time.Minute, func(b map[string]any) bool { return b["state"] == "running" })
	}
	stop := func() {
		t.Helper()
		p.mustDo(202, "POST", base+"/actions/stop", nil)
		waitFor(t, p, base, "stop", 3*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
	}
	until := func(what, path string, limit time.Duration, ok func(map[string]any) bool) map[string]any {
		t.Helper()
		var last map[string]any
		for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(time.Second) {
			if last = p.mustDo(200, "GET", base+path, nil); ok(last) {
				return last
			}
		}
		t.Fatalf("%s: still %v", what, last)
		return nil
	}
	if flavor == "paper" {
		sendE2E(t, p, base+"/files/upload?path="+url.QueryEscape("cache/mojang_"+version+".jar"), mojangJar(t, version))
	}

	// The three helpers. Paper has spark built in.
	p.mustDo(200, "POST", base+"/tools/chunky", nil)
	if flavor != "paper" {
		p.mustDo(200, "POST", base+"/tools/spark", nil)
	}
	set := map[string]any{"enabled": true, "idleOnly": true, "showPlayers": true, "hidden": []string{}, "public": false}
	p.mustDo(422, "PUT", base+"/map/settings", set)
	set["accept"] = true
	p.mustDo(200, "PUT", base+"/map/settings", set)
	// BlueMap fetches the textures itself when it can reach Mojang.
	sendE2E(t, p, base+"/files/upload?path="+url.QueryEscape("bluemap/minecraft-client-"+version+".jar"), mojangFile(t, version, "client"))
	start()

	// ---- making the world in advance ----
	p.mustDo(200, "POST", base+"/pregen", map[string]any{"dimension": "overworld", "x": 0, "z": 0, "radius": 1000, "shape": "square"})
	v := until("measuring", "/pregen", 2*time.Minute, func(v map[string]any) bool { return v["job"].(map[string]any)["state"] == "measured" })
	job := v["job"].(map[string]any)
	t.Logf("measured: %v", job)
	if job["measured"] != true || job["needBytes"].(float64) < 20e6 || job["seconds"].(float64) < 10 {
		t.Errorf("%v", job)
	}
	p.mustDo(200, "POST", base+"/pregen/start", nil)
	done := job["chunks"].(float64)
	until("going on", "/pregen", time.Minute, func(v map[string]any) bool { return v["job"].(map[string]any)["chunks"].(float64) > done+50 })
	// It survives a restart.
	stop()
	if v := p.mustDo(200, "GET", base+"/pregen", nil); v["job"].(map[string]any)["waiting"] != true {
		t.Errorf("%v", v)
	}
	done = p.mustDo(200, "GET", base+"/pregen", nil)["job"].(map[string]any)["chunks"].(float64)
	start()
	until("going on after a restart", "/pregen", time.Minute, func(v map[string]any) bool { return v["job"].(map[string]any)["chunks"].(float64) > done+50 })
	p.mustDo(200, "POST", base+"/pregen/cancel", nil)
	time.Sleep(3 * time.Second)
	// To the end, over what the cancelled job left.
	p.mustDo(200, "POST", base+"/pregen", map[string]any{"dimension": "the_nether", "x": 0, "z": 0, "radius": 100, "shape": "circle"})
	until("the end", "/pregen", 2*time.Minute, func(v map[string]any) bool {
		s := v["job"].(map[string]any)["state"]
		if s == "measured" {
			p.mustDo(200, "POST", base+"/pregen/start", nil)
		}
		return s == "done"
	})

	// ---- lag ----
	command := func(c string) {
		t.Helper()
		p.mustDo(204, "POST", base+"/command", map[string]any{"line": c})
	}
	command("forceload add 0 0 31 31")
	time.Sleep(3 * time.Second)
	for range 300 {
		command("summon minecraft:cow 8 200 8 {NoGravity:1b,Invulnerable:1b}")
	}
	p.mustDo(200, "POST", base+"/lag", nil)
	v = until("lag", "/lag", 3*time.Minute, func(v map[string]any) bool { return v["until"] == nil })
	if v["error"] != nil || v["report"] == nil {
		t.Fatalf("%v", v)
	}
	r := v["report"].(map[string]any)
	t.Logf("lag: %v", r)
	cows := false
	for _, c := range r["causes"].([]any) {
		c := c.(map[string]any)
		cows = cows || c["kind"] == "crowd" && strings.HasSuffix(c["what"].(string), "cow") && c["count"].(float64) > 250
	}
	if !cows {
		t.Errorf("300 cows were not noticed")
	}
	command("kill @e[type=minecraft:cow]")
	// BlueMap draws what is saved. The game saves the middle of the world by
	// itself only minutes after the start, so do not wait for that.
	command("save-all flush")

	// ---- the map ----
	at := until("the map", "/map", 3*time.Minute, func(v map[string]any) bool { return v["path"] != nil })["path"].(string)
	fetch := func(name string) (int, string) {
		t.Helper()
		res, err := http.Get(p.srv.URL + at + name) //nolint:noctx // a test
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, body := fetch(""); code != 200 || !strings.Contains(body, "<head><script src=\"hk.js\"></script>") {
		t.Errorf("%d %s", code, body)
	}
	_, body := fetch("settings.json")
	if !strings.Contains(body, `"world"`) {
		t.Fatalf("no map of the world: %s", body)
	}
	for end := time.Now().Add(5 * time.Minute); ; time.Sleep(2 * time.Second) {
		if code, _ := fetch("maps/world/tiles/0/x0/z0.prbm"); code == 200 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the middle of the map was never drawn")
		}
	}
	if code, body := fetch("maps/world/live/players.json"); code != 200 || body != `{"players":[]}` {
		t.Errorf("%d %s", code, body)
	}
	s := p.mustDo(200, "GET", base+"/map/settings", nil)
	t.Logf("map: %v", s)
	stop()
	// It stays when the server sleeps, and goes when it is turned off.
	if code, _ := fetch("maps/world/tiles/0/x0/z0.prbm"); code != 200 {
		t.Errorf("a stopped server: %d", code)
	}
	set["enabled"] = false
	if s := p.mustDo(200, "PUT", base+"/map/settings", set); s["tool"].(map[string]any)["installed"] != false {
		t.Errorf("%v", s)
	}
	if s := p.mustDo(200, "DELETE", base+"/map", nil); s["diskBytes"].(float64) != 0 {
		t.Errorf("%v", s)
	}
}
