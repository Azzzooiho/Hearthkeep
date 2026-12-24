// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

// TestBackupDiskEndToEnd copies a backup of a real Minecraft server to
// another disk, deletes the server, brings it back from the copy and starts
// it. /dev/shm stands in for the disk. Needs Docker and Mojang's servers:
//
//	HEARTHKEEP_E2E_BACKUPDISK=1 go test -tags integration -run BackupDiskEndToEnd -v ./internal/app/

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBackupDiskEndToEnd(t *testing.T) {
	const copies = "/dev/shm/copies"
	if os.Getenv("HEARTHKEEP_E2E_BACKUPDISK") != "" {
		// Fails when it exists: this test must not delete what is not its own.
		if err := os.Mkdir(copies, 0o750); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(copies) })
	}
	p := newE2EPanelWith(t, "HEARTHKEEP_E2E_BACKUPDISK", nil, func(o *Options) { o.CopiesDir = copies })
	port := freeTCPPort(t)
	b := p.mustDo(201, "POST", "/api/v1/instances", map[string]any{
		"name": "Cobble Cottage", "templateId": "minecraft-java", "acceptEula": true,
		"settings": map[string]any{"flavor": "vanilla", "version": "1.21.4", "memory": 1024, "motd": "Still here"},
		"ports":    map[string]any{"game": port},
	})
	id := b["id"].(string)
	base := "/api/v1/instances/" + id
	t.Cleanup(func() {
		_, _, _ = p.do("POST", base+"/actions/kill", nil, nil)
		time.Sleep(time.Second)
		_, _, _ = p.do("DELETE", base, nil, nil)
	})
	is := func(state string) func(map[string]any) bool {
		return func(b map[string]any) bool { return b["state"] == state && b["busy"] == nil }
	}
	waitFor(t, p, base, "install", 5*time.Minute, is("stopped"))
	p.mustDo(202, "POST", base+"/actions/start", nil)
	waitFor(t, p, base, "start", 5*time.Minute, is("running"))
	p.mustDo(202, "POST", base+"/backups", map[string]any{"note": "while it runs"})
	disk := func(what string, ok func(map[string]any) bool) map[string]any {
		t.Helper()
		var d map[string]any
		for range 120 {
			if d = p.mustDo(200, "POST", "/api/v1/backup-disk/check", nil); ok(d) {
				return d
			}
			time.Sleep(500 * time.Millisecond)
		}
		t.Fatalf("%s: %v", what, d)
		return nil
	}
	disk("copy", func(d map[string]any) bool { return len(d["servers"].([]any)) == 1 && d["waiting"].(float64) == 0 })
	p.mustDo(202, "POST", base+"/actions/stop", nil)
	waitFor(t, p, base, "stop", 2*time.Minute, is("stopped"))
	p.mustDo(204, "DELETE", base, nil)

	d := disk("deleted server", func(d map[string]any) bool { return true })["servers"].([]any)[0].(map[string]any)
	if d["known"] != false || d["name"] != "Cobble Cottage" || !strings.HasPrefix(d["eula"].(string), "https://") {
		t.Fatalf("on the disk: %v", d)
	}
	p.mustDo(202, "POST", "/api/v1/backup-disk/servers/"+id, map[string]any{"acceptEula": true})
	b = waitFor(t, p, base, "bring back", 5*time.Minute, is("stopped"))
	if v := b["installed"].(map[string]any)["version"]; v != "1.21.4" {
		t.Fatalf("version = %v", v)
	}
	data := filepath.Join(p.app.Cfg.InstancesDir(), id)
	if fi, err := os.Stat(filepath.Join(data, "world", "level.dat")); err != nil || fi.Size() == 0 {
		t.Fatalf("the world is not there: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(data, "server.properties")); !strings.Contains(string(got), "motd=Still here") {
		t.Fatalf("server.properties:\n%s", got)
	}
	p.mustDo(202, "POST", base+"/actions/start", nil)
	waitFor(t, p, base, "start again", 5*time.Minute, is("running"))
}
