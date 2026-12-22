// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestMinecraftVersionChange moves real servers to a newer version. Vanilla
// is started before and after, so the world goes along; Paper takes the most
// used plugins with it (it is not started: that needs internet access from
// the game container). It has the same needs as TestMinecraftEndToEnd.
func TestMinecraftVersionChange(t *testing.T) {
	p := newE2EPanel(t, "HEARTHKEEP_E2E_MINECRAFT")
	t.Run("vanilla", func(t *testing.T) {
		p.t = t
		latest, older := e2eVersions(t, p, "vanilla", 1)
		base := e2eServer(t, p, "vanilla", older)
		startStop := func(version string) {
			if code, body, _ := p.do("POST", base+"/actions/start", nil, nil); code != 202 {
				t.Fatalf("start %s: %d %v", version, code, body)
			}
			waitFor(t, p, base, version+" ready", 10*time.Minute, func(b map[string]any) bool { return b["state"] == "running" })
			if code, body, _ := p.do("POST", base+"/actions/stop", nil, nil); code != 202 {
				t.Fatalf("stop %s: %d %v", version, code, body)
			}
			waitFor(t, p, base, "stop", 3*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
		}
		startStop(older)

		// The plain update route refuses to change the version.
		p.mustDo(200, "PUT", base+"/settings", map[string]any{"values": map[string]any{"version": "latest"}})
		if code, body, _ := p.do("POST", base+"/actions/install", nil, nil); code != 409 {
			t.Fatalf("install changed the version without a check: %d %v", code, body)
		}
		e2eChange(t, p, base, "", 0)
		b := waitFor(t, p, base, "version change", 10*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
		if got := b["installed"].(map[string]any)["version"]; got != latest {
			t.Fatalf("installed %v, want %s: %v", got, latest, b)
		}
		startStop(latest)
		_, body, _ := p.do("GET", base+"/files?path=world", nil, nil)
		if !strings.Contains(strings.Join(entryNames(body), ","), "level.dat") {
			t.Fatalf("the world is gone: %v", body)
		}

		// Going back needs the extra confirmation.
		c := p.mustDo(200, "GET", base+"/version-check?version="+older, nil)
		if c["downgrade"] != true {
			t.Fatalf("downgrade not noticed: %v", c)
		}
		if code, body, _ := p.do("POST", base+"/version", map[string]any{"version": older, "confirm": c["confirm"]}, nil); code != 409 {
			t.Fatalf("downgrade without accepting it: %d %v", code, body)
		}
	})
	t.Run("paper", func(t *testing.T) {
		p.t = t
		latest, older := e2eVersions(t, p, "paper", 5)
		base := e2eServer(t, p, "paper", older)
		body := p.mustDo(200, "GET", base+"/mods/search?source=modrinth&limit=6", nil)
		n := 0
		for _, x := range body["projects"].([]any) {
			pr := x.(map[string]any)
			code, out, _ := p.do("POST", base+"/mods", map[string]any{"source": "modrinth", "projectId": pr["id"]}, nil)
			t.Logf("plugin %v: %d", pr["name"], code)
			if code == 200 {
				n += len(out["installed"].([]any))
			}
		}
		if n == 0 {
			t.Fatal("no plugin could be installed")
		}
		e2eChange(t, p, base, "latest", n)
		b := waitFor(t, p, base, "version change", 10*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
		if got := b["installed"].(map[string]any)["version"]; got != latest {
			t.Fatalf("installed %v, want %s: %v", got, latest, b)
		}
		for _, x := range p.mustDo(200, "GET", base+"/mods", nil)["mods"].([]any) {
			m := x.(map[string]any)
			t.Logf("after: %v %v enabled=%v", m["name"], m["version"], m["enabled"])
			if m["missing"] == true {
				t.Errorf("%v lost its file", m["name"])
			}
		}
		_, files, _ := p.do("GET", base+"/files?path=.hearthkeep/update", nil, nil)
		if es := entryNames(files); len(es) != 0 {
			t.Errorf("left behind: %v", es)
		}
	})
}

// e2eVersions returns what "latest" is and a stable version back places
// older.
func e2eVersions(t *testing.T, p *testPanel, flavor string, back int) (latest, older string) {
	t.Helper()
	l := p.mustDo(200, "GET", "/api/v1/templates/minecraft-java/versions?flavor="+flavor, nil)
	latest = l["latest"].(string)
	seen := -1
	for _, x := range l["versions"].([]any) {
		v := x.(map[string]any)
		if v["popular"] == true {
			t.Logf("most add-ons support %v", v["id"])
		}
		if v["experimental"] == true || v["unsupported"] != nil {
			continue
		}
		if v["id"] == latest {
			seen = 0
		} else if seen >= 0 {
			seen++
		}
		if seen == back {
			older = v["id"].(string)
		}
	}
	if older == "" {
		t.Fatalf("no older %s version: %v", flavor, l)
	}
	t.Logf("%s: from %s to %s", flavor, older, latest)
	return latest, older
}

func e2eServer(t *testing.T, p *testPanel, flavor, version string) string {
	t.Helper()
	body := p.mustDo(201, "POST", "/api/v1/instances", map[string]any{
		"name": "Change " + flavor, "templateId": "minecraft-java", "acceptEula": true,
		"settings": map[string]any{"flavor": flavor, "version": version, "memory": 1536, "level_seed": "hearthkeep", "view_distance": 4},
		"ports":    map[string]any{"game": freeTCPPort(t)},
	})
	base := "/api/v1/instances/" + body["id"].(string)
	t.Cleanup(func() {
		_, _, _ = p.do("POST", base+"/actions/kill", nil, nil)
		time.Sleep(time.Second)
		_, _, _ = p.do("DELETE", base, nil, nil)
	})
	waitFor(t, p, base, "install", 10*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
	return base
}

// e2eChange checks a version change and confirms it.
func e2eChange(t *testing.T, p *testPanel, base, version string, mods int) {
	t.Helper()
	c := p.mustDo(200, "GET", base+"/version-check?version="+url.QueryEscape(version), nil)
	for _, x := range c["mods"].([]any) {
		m := x.(map[string]any)
		t.Logf("check: %v is %v (%v -> %v) %v", m["name"], m["status"], m["current"], m["latest"], m["reason"])
	}
	if c["changes"] != true || c["downgrade"] != false || len(c["mods"].([]any)) < mods {
		t.Fatalf("check: %v", c)
	}
	p.mustDo(202, "POST", base+"/version", map[string]any{"version": c["asked"], "confirm": c["confirm"]})
}
