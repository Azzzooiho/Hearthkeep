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

// TestMinecraftBundles installs every plugin bundle on a real Paper server
// and checks that all their plugins run together. The game container must
// reach the internet, because some plugins download parts of themselves.
// HEARTHKEEP_E2E_VERSION picks the Minecraft version.
func TestMinecraftBundles(t *testing.T) {
	p := newE2EPanel(t, "HEARTHKEEP_E2E_PLUGINS")
	version := os.Getenv("HEARTHKEEP_E2E_VERSION")
	if version == "" {
		version, _ = e2eVersions(t, p, "paper", 1)
	}
	base := e2eServer(t, p, "paper", version)
	want := []string{}
	for _, x := range p.mustDo(200, "GET", base+"/bundles", nil)["bundles"].([]any) {
		b := x.(map[string]any)
		var projects []string
		for _, y := range b["plugins"].([]any) {
			pl := y.(map[string]any)
			t.Logf("%v: %v %v %v", b["title"], pl["name"], pl["state"], pl["version"])
			switch pl["state"] {
			case "ready":
				projects = append(projects, pl["project"].(string))
				want = append(want, pl["name"].(string))
			case "not_ready": // it happens after a new Minecraft version
			default:
				t.Fatalf("unexpected: %v", pl)
			}
		}
		if len(projects) == 0 {
			continue
		}
		got := p.mustDo(200, "POST", base+"/bundles/"+b["id"].(string), map[string]any{"projects": projects})
		if len(got["names"].([]any)) != len(projects) {
			t.Fatalf("%v: %v", b["id"], got)
		}
	}
	if len(want) < 4 {
		t.Fatalf("only %v are ready for %s", want, version)
	}
	p.mustDo(202, "POST", base+"/actions/start", nil)
	waitFor(t, p, base, "ready", 6*time.Minute, func(b map[string]any) bool { return b["state"] == "running" })
	time.Sleep(3 * time.Second)
	out, err := exec.Command("docker", "logs", "hearthkeep-"+path.Base(base)).CombinedOutput() //nolint:gosec // a test's own container
	if err != nil {
		t.Fatal(err)
	}
	log := string(out)
	for _, name := range want {
		if !strings.Contains(log, "Enabling "+name+" v") || strings.Contains(log, "Could not load plugin '"+name) ||
			strings.Contains(log, "Error occurred while enabling "+name) || strings.Contains(log, "] Disabling "+name+" v") {
			var said []string
			lines := strings.Split(log, "\n")
			for i, l := range lines {
				if strings.Contains(l, name) && len(said) < 60 {
					said = append(said, lines[i:min(i+4, len(lines))]...)
				}
			}
			t.Errorf("%s does not run:\n%s", name, strings.Join(said, "\n"))
		}
	}
	p.mustDo(202, "POST", base+"/actions/stop", nil)
	waitFor(t, p, base, "stop", 3*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })

	// The plugins kept the starting settings and added their own.
	cfg := p.mustDo(200, "GET", base+"/files/text?path=plugins/GriefPreventionData/config.yml", nil)["content"].(string)
	if !strings.Contains(cfg, "DaysInactive: 0") || !strings.Contains(cfg, "MaxPlayersPerIpAddress: 0") || len(cfg) < 2000 {
		t.Errorf("GriefPrevention's settings:\n%s", cfg)
	}
	p.mustDo(200, "DELETE", base+"/bundles/peaceful-neighbours?deleteData=true", nil)
	_, body, _ := p.do("GET", base+"/files?path=plugins", nil, nil)
	names := strings.Join(entryNames(body), ",")
	if strings.Contains(names, "GriefPrevention") || strings.Contains(names, "CoreProtect") || !strings.Contains(names, "HuskHomes") {
		t.Errorf("after removing a bundle: %s", names)
	}
}
