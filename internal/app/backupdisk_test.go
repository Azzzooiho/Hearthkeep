// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/discord"
)

// Only administrators see the backup disk and the Discord link: a copy can
// be a server they have no access to, and the link is a secret.
func TestBackupDiskAndMessagesPermissions(t *testing.T) {
	p := adminPanel(t)
	id := p.newInstance("Survival")
	friend := p.invite(map[string]any{"instanceId": id, "roleId": p.roleID("Manager")}, "tom")
	guest := p.guest()
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/backup-disk", nil},
		{"PUT", "/backup-disk", map[string]any{"enabled": false, "retention": map[string]any{"keepLast": 1, "keepDaily": 0}}},
		{"POST", "/backup-disk/check", nil},
		{"POST", "/backup-disk/servers/" + id, map[string]any{}},
		{"DELETE", "/backup-disk/servers/" + id, nil},
		{"DELETE", "/instances/" + id + "/backup-copies/abc", nil},
		{"GET", "/messages/discord", nil},
		{"PUT", "/messages/discord", map[string]any{"joinRequests": true, "crashes": true, "backups": true}},
		{"PUT", "/messages/discord/link", map[string]any{"link": "x"}},
		{"DELETE", "/messages/discord/link", nil},
		{"POST", "/messages/discord/test", nil},
	} {
		friend.mustDo(403, c.method, "/api/v1"+c.path, c.body)
		if code, _, _ := guest.do(c.method, "/api/v1"+c.path, c.body, nil); code != 401 && code != 403 {
			t.Errorf("guest %s %s: %d", c.method, c.path, code)
		}
	}
	// With the backups right they may use copies of their own server.
	friend.mustDo(404, "POST", "/api/v1/instances/"+id+"/backup-copies/abc/restore", map[string]any{"safetyBackup": false})
	friend.mustDo(404, "GET", "/api/v1/instances/"+id+"/backup-copies/abc/download", nil)

	v := p.mustDo(200, "GET", "/api/v1/backup-disk", nil)
	if v["state"] != "absent" || v["enabled"] != false {
		t.Fatalf("disk = %v", v)
	}
	p.mustDo(422, "PUT", "/api/v1/backup-disk", map[string]any{"enabled": true, "retention": map[string]any{"keepLast": 0, "keepDaily": 0}})
}

func TestDiscordFromThePanel(t *testing.T) {
	got := make(chan string, 20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var m struct{ Content string }
		_ = json.Unmarshal(raw, &m)
		got <- m.Content
		w.WriteHeader(204)
	}))
	defer srv.Close()
	p := adminPanel(t, func(o *Options) {
		o.Discord = func(d *discord.Deps) { d.Base, d.Gather = srv.URL, 10*time.Millisecond }
	})
	next := func() string {
		t.Helper()
		select {
		case s := <-got:
			return s
		case <-time.After(5 * time.Second):
			t.Fatal("no message")
			return ""
		}
	}
	p.mustDo(422, "PUT", "/api/v1/messages/discord/link", map[string]any{"link": "https://example.com/api/webhooks/1/x"})
	link := "https://discord.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz_-0123456789"
	v := p.mustDo(200, "PUT", "/api/v1/messages/discord/link", map[string]any{"link": link})
	next()
	if raw, _ := json.Marshal(v); v["connected"] != true || strings.Contains(string(raw), "webhooks") {
		t.Fatalf("view = %s", raw)
	}
	p.mustDo(200, "POST", "/api/v1/messages/discord/test", nil)
	next()
	v = p.mustDo(200, "PUT", "/api/v1/messages/discord", map[string]any{"joinRequests": false, "crashes": true, "backups": true})
	if v["joinRequests"] != false || v["crashes"] != true {
		t.Fatalf("view = %v", v)
	}
	raw, _ := json.Marshal(p.mustDo(200, "GET", "/api/v1/audit", nil))
	if !strings.Contains(string(raw), "messages.discord_connect") || strings.Contains(string(raw), "abcdefghij") {
		t.Fatalf("audit = %s", raw)
	}
}
