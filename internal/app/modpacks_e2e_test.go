// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

import (
	"os"
	"os/exec"
	"path"
	"strings"
	"testing"
	"time"
)

// TestMinecraftModpack installs a real, small modpack from Modrinth, runs it,
// and moves it to the next version with an edited settings file. With
// HEARTHKEEP_E2E_NO_START it does not run the server, for networks where
// containers have no internet.
func TestMinecraftModpack(t *testing.T) {
	p := newE2EPanel(t, "HEARTHKEEP_E2E_MODPACK")
	start := os.Getenv("HEARTHKEEP_E2E_NO_START") == ""
	// Vanilla Perfected for Minecraft 26.2 on Fabric. Published versions of a
	// pack never change.
	const project, first, next = "1ocGzRHv", "OIcK4sww", "Bu8RKHri"
	choice := func(v string) map[string]any {
		return map[string]any{"source": "modrinth", "projectId": project, "versionId": v}
	}
	found := p.mustDo(200, "GET", "/api/v1/modpacks?query=vanilla%20perfected", nil)["packs"].([]any)
	if len(found) == 0 || found[0].(map[string]any)["memoryMib"] == nil {
		t.Fatalf("search: %v", found)
	}
	pre := p.mustDo(200, "POST", "/api/v1/modpacks/preview", choice(first))
	t.Logf("%v %v: Minecraft %v, %v %v, %v mods, %v bytes, left out %v", pre["name"], pre["version"], pre["minecraft"], pre["flavorName"], pre["loader"], pre["mods"], pre["sizeBytes"], pre["left"])
	if pre["minecraft"] != "26.2" || pre["flavor"] != "fabric" || pre["mods"].(float64) < 5 {
		t.Fatalf("preview: %v", pre)
	}
	body := p.mustDo(201, "POST", "/api/v1/instances", map[string]any{
		"name": "Pack", "templateId": "minecraft-java", "acceptEula": true, "modpack": choice(first), "acceptLowMemory": true,
		"settings": map[string]any{"memory": 2048, "view_distance": 4}, "ports": map[string]any{"game": freeTCPPort(t)},
	})
	base := "/api/v1/instances/" + body["id"].(string)
	t.Cleanup(func() {
		_, _, _ = p.do("POST", base+"/actions/kill", nil, nil)
		time.Sleep(time.Second)
		_, _, _ = p.do("DELETE", base, nil, nil)
	})
	waitFor(t, p, base, "install", 10*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })

	run := func() {
		if !start {
			return
		}
		p.mustDo(202, "POST", base+"/actions/start", nil)
		waitFor(t, p, base, "ready", 8*time.Minute, func(b map[string]any) bool { return b["state"] == "running" })
		out, err := exec.Command("docker", "logs", "hearthkeep-"+path.Base(base)).CombinedOutput() //nolint:gosec // a test's own container
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(out), "with Fabric Loader") {
			t.Errorf("Fabric does not run:\n%s", out)
		}
		p.mustDo(202, "POST", base+"/actions/stop", nil)
		waitFor(t, p, base, "stop", 3*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
	}
	run()

	have := p.mustDo(200, "GET", base+"/modpack", nil)
	if have["versionId"] != first || have["pending"] != false || have["update"] == nil {
		t.Fatalf("installed: %v", have)
	}
	c := p.mustDo(200, "POST", base+"/modpack/check", choice(next))
	t.Logf("update: added %v, updated %v, removed %v, %v files, kept %v, conflicts %v, own %v", c["added"], c["updated"], c["removed"], c["files"], c["kept"], c["conflicts"], c["own"])
	if len(c["added"].([]any))+len(c["updated"].([]any))+len(c["removed"].([]any)) == 0 || len(c["own"].([]any)) != 0 {
		t.Fatalf("check: %v", c)
	}
	p.mustDo(202, "POST", base+"/modpack", map[string]any{"pack": choice(next), "confirm": c["confirm"]})
	waitFor(t, p, base, "update", 10*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
	if have = p.mustDo(200, "GET", base+"/modpack", nil); have["versionId"] != next {
		t.Fatalf("updated: %v", have)
	}
	run()
}
