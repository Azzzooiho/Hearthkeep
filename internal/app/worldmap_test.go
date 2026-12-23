// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// TestLiveMap shows a map the way a browser asks for it: from a locked-off
// frame, without a session.
func TestLiveMap(t *testing.T) {
	p := adminPanel(t)
	id := p.newInstance("Survival")
	base := "/api/v1/instances/" + id
	if m := p.mustDo(200, "GET", base+"/map", nil); m["enabled"] != false || m["path"] != nil {
		t.Fatalf("%v", m)
	}
	ctx := context.Background()
	if err := p.app.Store.SetWorldMap(ctx, store.WorldMap{InstanceID: id, Enabled: true, ShowPlayers: true, Token: "a-public-link-of-24-chars"}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(p.app.Cfg.DataDir, "instances", id)
	for name, text := range map[string]string{
		"index.html": "<html><head><title>BlueMap</title></head></html>", "settings.json": "{}", "assets/index-1.js": "run()", "sql.php": "secret",
		"maps/world/textures.json.gz": "zipped", "maps/world/live/players.json": `{"players":[{"name":"Hidden"}]}`,
	} {
		f := filepath.Join(dir, "bluemap", "web", name)
		if err := os.MkdirAll(filepath.Dir(f), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte("rcon.password=x"), 0o600); err != nil {
		t.Fatal(err)
	}

	frame := &testPanel{t: t, app: p.app, srv: p.srv, c: &http.Client{Transport: &http.Transport{DisableCompression: true}}}
	get := func(path string) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, p.srv.URL+path, nil)
		res, err := frame.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		var b strings.Builder
		if err := res.Write(&b); err != nil {
			t.Fatal(err)
		}
		_, body, _ := strings.Cut(b.String(), "\r\n\r\n")
		return res, body
	}
	friend := p.invite(map[string]any{"roleId": p.roleID("Viewer"), "instanceId": id}, "tom")
	at := friend.mustDo(200, "GET", base+"/map", nil)["path"].(string)
	for _, link := range []string{at, "/map/a-public-link-of-24-chars/"} {
		res, body := get(link)
		h := res.Header
		if res.StatusCode != 200 || !strings.Contains(body, `<head><script src="hk.js"></script>`) {
			t.Fatalf("%s: %d %s", link, res.StatusCode, body)
		}
		// Opened on its own, it is as locked off as in the frame.
		if csp := h.Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox allow-scripts allow-pointer-lock") || strings.Contains(csp, "allow-same-origin") || h.Get("X-Frame-Options") != "SAMEORIGIN" {
			t.Errorf("%v", h)
		}
		if res, body := get(link + "maps/world/textures.json"); res.Header.Get("Content-Encoding") != "gzip" || body != "zipped" || res.Header.Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("%v %s", res.Header, body)
		}
		if res, _ := get(link + "maps/world/tiles/0/x1/z1.prbm"); res.StatusCode != 204 {
			t.Errorf("a tile that is not drawn: %d", res.StatusCode)
		}
		if res, body := get(link + "maps/world/live/players.json"); res.StatusCode != 200 || strings.Contains(body, "Hidden") {
			t.Errorf("players from the disk: %d %s", res.StatusCode, body)
		}
		for _, bad := range []string{"sql.php", "../../server.properties", "..%2f..%2fserver.properties", "maps/..%2f..%2f..%2fserver.properties", "maps/world/live/%70layers.json.gz", "assets/"} {
			if res, body := get(link + bad); res.StatusCode == 200 && !strings.Contains(body, `"players":[]`) && !strings.Contains(body, "<!doctype") {
				t.Errorf("%s: %d %s", bad, res.StatusCode, body)
			}
		}
	}
	res, _ := get(at + "assets/index-1.js")
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Errorf("%s", ct)
	}
	if res, _ := get("/map/wrong/"); res.StatusCode != 404 {
		t.Errorf("a wrong link: %d", res.StatusCode)
	}

	// Friends cannot change it, and signing out closes it.
	friend.mustDo(403, "GET", base+"/map/settings", nil)
	friend.mustDo(403, "GET", base+"/lag", nil)
	friend.mustDo(403, "GET", base+"/lag/profile", nil)
	friend.mustDo(403, "POST", base+"/pregen/start", nil)
	friend.mustDo(403, "DELETE", base+"/map", nil)
	if code, _, _ := friend.do("POST", "/api/v1/auth/logout", nil, nil); code >= 300 {
		t.Fatalf("sign out: %d", code)
	}
	if res, _ := get(at); res.StatusCode != 404 {
		t.Errorf("after signing out: %d", res.StatusCode)
	}
	// Off means off, for tickets and for the public link.
	mine := p.mustDo(200, "GET", base+"/map", nil)["path"].(string)
	if err := p.app.Store.SetWorldMap(ctx, store.WorldMap{InstanceID: id, Token: "a-public-link-of-24-chars"}); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{mine, "/map/a-public-link-of-24-chars/"} {
		if res, _ := get(link); res.StatusCode != 404 {
			t.Errorf("%s while off: %d", link, res.StatusCode)
		}
	}
}
