// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

// TestSteamCMDEndToEnd downloads a real Steam app with an anonymous
// login: app 1007, the Steamworks SDK Redistributable, which is small and
// needs no account. It builds the SteamCMD image on first use, and needs
// Docker, Debian's mirrors, Valve's CDN and Steam. Run it as a non-root
// user in the docker group:
//
//	HEARTHKEEP_E2E_STEAM=1 go test -tags integration -run SteamCMD -v ./internal/app/

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/config"
)

const steamTestTemplate = `apiVersion: hearthkeep/v1
id: steam-redist
name: Steamworks redistributable
summary: SteamCMD end-to-end test
category: Test
installer: steamcmd
steam:
  app: 1007
  platform: linux
runtime:
  image: debian:bookworm-slim
console:
  input: none
start:
  command: sleep 600
lifecycle:
  stop: {timeoutSeconds: 5}
`

func TestSteamCMDEndToEnd(t *testing.T) {
	var dataDir string
	p := newE2EPanelWith(t, "HEARTHKEEP_E2E_STEAM", func(cfg *config.Config) {
		dataDir = cfg.DataDir
		dir := filepath.Join(cfg.Templates.UserDir, "steam-redist")
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "template.yaml"), []byte(steamTestTemplate), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	code, body, _ := p.do("POST", "/api/v1/instances", map[string]any{"name": "E2E Steam", "templateId": "steam-redist"}, nil)
	if code != 201 {
		t.Fatalf("create: %d %v", code, body)
	}
	id := body["id"].(string)
	base := "/api/v1/instances/" + id
	t.Cleanup(func() { _, _, _ = p.do("DELETE", base, nil, nil) })

	// The first install builds the SteamCMD image and updates SteamCMD itself.
	b := waitFor(t, p, base, "install", 30*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
	if inst := b["installed"].(map[string]any); inst["steamApp"] != "1007" {
		t.Fatalf("installed: %v", inst)
	}
	_, files, _ := p.do("GET", base+"/files?path=", nil, nil)
	var names []string
	for _, e := range files["entries"].([]any) {
		names = append(names, e.(map[string]any)["name"].(string))
	}
	if !strings.Contains(strings.Join(names, " "), "steamapps") || len(names) < 2 {
		t.Fatalf("downloaded files: %v", names)
	}
	t.Logf("downloaded: %v", names)

	// An update reuses the saved SteamCMD.
	if code, body, _ = p.do("POST", base+"/actions/install", nil, nil); code != 202 {
		t.Fatalf("update: %d %v", code, body)
	}
	time.Sleep(time.Second)
	waitFor(t, p, base, "update", 15*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" && b["busy"] == nil })
	// SteamCMD keeps its own files in the login's folder, outside the
	// server's folder, so updates do not download it again.
	if _, err := os.Stat(filepath.Join(dataDir, "steam", "anonymous", "steamcmd", "steamcmd.sh")); err != nil {
		t.Fatalf("SteamCMD was not kept: %v", err)
	}
}
