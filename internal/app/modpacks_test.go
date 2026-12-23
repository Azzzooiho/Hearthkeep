// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestModpackAPI(t *testing.T) {
	admin := adminPanel(t)
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.Create("modrinth.index.json")
	_, _ = io.WriteString(w, `{"formatVersion":1,"game":"minecraft","versionId":"1.0","name":"Ours/../x","files":[],"dependencies":{"minecraft":"1.21.4"}}`)
	w, _ = z.Create("overrides/config/a.toml")
	_, _ = io.WriteString(w, "a")
	_ = z.Close()
	pack := buf.Bytes()

	viewer := admin.invite(map[string]any{"roleId": admin.roleID("Viewer")}, "viewer")
	if code, out := viewer.raw("PUT", "/api/v1/modpacks/upload?offset=0", "application/octet-stream", pack); code != 403 {
		t.Fatalf("a viewer uploads: %d %s", code, out)
	}
	viewer.mustDo(403, "GET", "/api/v1/modpacks", nil)
	admin.guest().mustDo(401, "GET", "/api/v1/modpacks", nil)

	code, out := admin.raw("PUT", "/api/v1/modpacks/upload?offset=0", "application/octet-stream", pack)
	if code != 200 {
		t.Fatalf("upload: %d %s", code, out)
	}
	_, id, _ := strings.Cut(out, `"upload":"`)
	id, _, _ = strings.Cut(id, `"`)
	choice := map[string]any{"source": "upload", "upload": id}
	viewer.mustDo(403, "POST", "/api/v1/modpacks/preview", choice)
	if pre := admin.mustDo(200, "POST", "/api/v1/modpacks/preview", choice); pre["minecraft"] != "1.21.4" || pre["flavor"] != "vanilla" {
		t.Fatalf("preview: %v", pre)
	}
	admin.mustDo(422, "POST", "/api/v1/modpacks/preview", map[string]any{"source": "upload", "upload": "../../x"})

	body := admin.mustDo(201, "POST", "/api/v1/instances", map[string]any{
		"name": "Pack", "templateId": "minecraft-java", "acceptEula": true, "modpack": choice, "acceptLowMemory": true,
	})
	inst := body["id"].(string)
	base := "/api/v1/instances/" + inst
	// The game itself cannot be downloaded in this test.
	for end := time.Now().Add(time.Minute); admin.mustDo(200, "GET", base, nil)["state"] == "installing"; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the install does not end")
		}
	}
	if have := admin.mustDo(200, "GET", base+"/modpack", nil); have["source"] != "upload" {
		t.Fatalf("modpack: %v", have)
	}
	if err := admin.app.Store.SetInstalled(context.Background(), inst, map[string]string{"flavor": "vanilla", "version": "1.21.4"}); err != nil {
		t.Fatal(err)
	}
	viewer.mustDo(403, "POST", base+"/modpack/check", choice)
	viewer.mustDo(403, "POST", base+"/modpack", map[string]any{"pack": choice, "confirm": "x"})
	other := admin.newInstance("Plain")
	admin.mustDo(404, "GET", "/api/v1/instances/"+other+"/modpack", nil)

	// Friends who may connect get the file, and only then.
	tok := admin.mustDo(200, "PUT", base+"/join", map[string]any{"place": "home", "link": true})["token"].(string)
	friend := &testPanel{t: t, app: admin.app, srv: admin.srv, c: &http.Client{}}
	friend.mustDo(404, "GET", "/api/v1/join/"+tok+"/modpack", nil)
	admin.mustDo(200, "PUT", base+"/join", map[string]any{"place": "home", "link": true, "showAddress": true})
	if p := friend.mustDo(200, "GET", "/api/v1/join/"+tok, nil)["modpack"].(map[string]any); p["download"] != true || p["url"] != nil {
		t.Fatalf("join page: %v", p)
	}
	res, err := friend.c.Get(friend.srv.URL + "/api/v1/join/" + tok + "/modpack")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	got, _ := io.ReadAll(res.Body)
	if cd := res.Header.Get("Content-Disposition"); res.StatusCode != 200 || !bytes.Equal(got, pack) || strings.Contains(cd, "/") || !strings.HasPrefix(cd, "attachment") {
		t.Fatalf("download: %d, %d bytes, %q", res.StatusCode, len(got), cd)
	}
	friend.mustDo(404, "GET", "/api/v1/join/"+strings.Repeat("x", 24)+"/modpack", nil)
	admin.mustDo(200, "PUT", base+"/join", map[string]any{"place": "home", "link": false})
	friend.mustDo(404, "GET", "/api/v1/join/"+tok+"/modpack", nil)
}
