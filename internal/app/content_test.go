// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"archive/zip"
	"bytes"
	"fmt"
	"testing"
)

func TestContentPermissions(t *testing.T) {
	p := adminPanel(t)
	id := p.newInstance("Survival")
	hidden := p.newInstance("Hidden")
	base, other := "/api/v1/instances/"+id, "/api/v1/instances/"+hidden
	friend := p.invite(map[string]any{"roleId": p.roleID("Viewer"), "instanceId": id}, "friend")

	p.mustDo(200, "PUT", base+"/settings", map[string]any{"values": map[string]any{"max_players": 9}})
	p.mustDo(200, "PUT", other+"/settings", map[string]any{"values": map[string]any{"max_players": 9}})
	hist := func(b string) map[string]any {
		return p.mustDo(200, "GET", b+"/history?path=server.properties", nil)["versions"].([]any)[0].(map[string]any)
	}
	v := hist(base)
	if v["source"] != "form" || v["by"] != "admin" || v["current"] != true {
		t.Fatalf("%v", v)
	}
	ver := func(b string) string { return fmt.Sprintf("%s/history/%.0f", b, hist(b)["id"]) }
	if l := p.mustDo(200, "GET", ver(base), nil)["lines"].([]any); len(l) == 0 {
		t.Fatal("no changes")
	}
	// Another server's version is not found under this one.
	p.mustDo(404, "GET", fmt.Sprintf("%s/history/%.0f", base, hist(other)["id"]), nil)
	p.mustDo(204, "POST", ver(base)+"/restore", nil)

	// A viewer cannot read files, change them or save presets.
	friend.mustDo(403, "GET", base+"/history?path=server.properties", nil)
	friend.mustDo(403, "GET", ver(base), nil)
	friend.mustDo(403, "POST", ver(base)+"/restore", nil)
	friend.mustDo(403, "GET", base+"/worlds", nil)
	friend.mustDo(403, "GET", base+"/worlds/download?folder=world", nil)
	friend.mustDo(403, "POST", base+"/worlds/check", map[string]any{"name": "a.zip"})
	friend.mustDo(403, "POST", base+"/worlds/import", map[string]any{"folder": ""})
	friend.mustDo(403, "DELETE", base+"/worlds/upload", nil)
	friend.mustDo(403, "POST", base+"/mods/updates", nil)
	friend.mustDo(403, "POST", base+"/presets", map[string]any{"name": "x"})
	friend.mustDo(403, "GET", "/api/v1/presets", nil)
	friend.mustDo(404, "GET", other+"/worlds", nil)
	friend.mustDo(404, "GET", ver(other), nil)

	p.mustDo(200, "GET", base+"/worlds", nil)
	p.mustDo(404, "GET", base+"/worlds/download?folder=nope", nil)
}

func TestPresetOwnership(t *testing.T) {
	p := adminPanel(t)
	id := p.newInstance("Survival")
	base := "/api/v1/instances/" + id
	friend := p.invite(map[string]any{"roleId": p.roleID("Manager"), "instanceId": id}, "friend")
	mine := p.mustDo(201, "POST", base+"/presets", map[string]any{"name": "Admin's"})
	theirs := friend.mustDo(201, "POST", base+"/presets", map[string]any{"name": "Theirs"})

	friend.mustDo(409, "POST", base+"/presets", map[string]any{"name": "admin's"})
	friend.mustDo(403, "POST", base+"/presets", map[string]any{"name": " admin's ", "replace": true})
	friend.mustDo(201, "POST", base+"/presets", map[string]any{"name": "theirs", "replace": true})
	friend.mustDo(403, "DELETE", fmt.Sprintf("/api/v1/presets/%.0f", mine["id"]), nil)
	friend.mustDo(204, "DELETE", fmt.Sprintf("/api/v1/presets/%.0f", theirs["id"]), nil)
	friend.mustDo(404, "DELETE", fmt.Sprintf("/api/v1/presets/%.0f", theirs["id"]), nil)
	if l := p.mustDo(200, "GET", "/api/v1/presets", nil)["presets"].([]any); len(l) != 1 {
		t.Fatalf("%v", l)
	}
}

func TestWorldUploadAPI(t *testing.T) {
	p := adminPanel(t)
	base := "/api/v1/instances/" + p.newInstance("Survival")
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, err := zw.Create("My World/level.dat")
	if err != nil {
		t.Fatal(err)
	}
	// The end of a compressed file's header is enough for "a Java world".
	_, _ = w.Write([]byte{0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 0, 0xff})
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	up := base + "/worlds/upload?name=a.zip&offset=0&final=true"
	if code, out := p.raw("PUT", up, "text/plain", b.Bytes()); code != 415 {
		t.Fatalf("a form-like upload: %d %s", code, out)
	}
	if code, out := p.raw("PUT", up, "application/octet-stream", b.Bytes()); code != 200 {
		t.Fatalf("upload: %d %s", code, out)
	}
	ws := p.mustDo(200, "POST", base+"/worlds/check", map[string]any{"name": "a.zip"})["worlds"].([]any)
	if len(ws) != 1 || ws[0].(map[string]any)["folder"] != "My World" {
		t.Fatalf("%v", ws)
	}
	p.mustDo(204, "DELETE", base+"/worlds/upload", nil)
}
