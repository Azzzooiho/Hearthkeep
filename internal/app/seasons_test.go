// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMemories(t *testing.T) {
	p := friendsPanel(t)
	id := p.newInstance("Survival")
	base := "/api/v1/instances/" + id
	friend := p.invite(map[string]any{"instanceId": id, "roleId": p.roleID("Viewer")}, "friend")
	other := p.invite(map[string]any{"instanceId": id, "roleId": p.roleID("Viewer")}, "other")
	stranger := p.invite(map[string]any{"instanceId": p.newInstance("Elsewhere"), "roleId": p.roleID("Manager")}, "stranger")

	code, _, _ := stranger.do("POST", base+"/memories", map[string]any{"title": "Hi"}, nil)
	if code != 404 {
		t.Errorf("a stranger's memory: %d", code)
	}
	mem := friend.mustDo(201, "POST", base+"/memories", map[string]any{"title": "The castle", "text": "We built it"})
	one := fmt.Sprintf("%s/memories/%.0f", base, mem["id"])
	if mem["author"] != "friend" || mem["canEdit"] != true || mem["canHide"] != false || mem["instance"] != "Survival" {
		t.Errorf("%v", mem)
	}
	edit := map[string]any{"title": "The big castle", "text": "We built it", "hidden": false}
	other.mustDo(403, "PUT", one, edit)
	other.mustDo(403, "DELETE", one, nil)
	stranger.mustDo(404, "PUT", one, edit)
	if m := friend.mustDo(200, "PUT", one, edit); m["title"] != "The big castle" {
		t.Errorf("%v", m)
	}

	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 20, 10))); err != nil {
		t.Fatal(err)
	}
	if code, _ := other.raw("PUT", one+"/photo", "application/octet-stream", pic.Bytes()); code != 403 {
		t.Errorf("another's photo: %d", code)
	}
	if code, b := friend.raw("PUT", one+"/photo", "application/octet-stream", []byte("<html>")); code != 422 {
		t.Errorf("no photo: %d %s", code, b)
	}
	if code, _ := friend.raw("PUT", one+"/photo", "application/octet-stream", make([]byte, 16<<20)); code != http.StatusRequestEntityTooLarge {
		t.Errorf("a huge photo: %d", code)
	}
	code, b := friend.raw("PUT", one+"/photo", "application/octet-stream", pic.Bytes())
	var got map[string]any
	if err := json.Unmarshal([]byte(b), &got); code != 200 || err != nil || got["photo"] == nil {
		t.Fatalf("%d %s", code, b)
	}
	if code, b := other.raw("GET", one+"/photo", "", nil); code != 200 || b[:2] != "\xff\xd8" {
		t.Errorf("the photo: %d", code)
	}
	if code, _ := stranger.raw("GET", one+"/photo", "", nil); code != 404 {
		t.Errorf("a stranger sees the photo: %d", code)
	}

	list := func(q *testPanel, query string) []any {
		t.Helper()
		return q.mustDo(200, "GET", "/api/v1/memories"+query, nil)["memories"].([]any)
	}
	edit["hidden"] = true
	friend.mustDo(403, "PUT", one, edit)
	p.mustDo(200, "PUT", one, edit)
	if len(list(other, "")) != 0 || len(list(p, "")) != 1 || len(list(stranger, "")) != 0 {
		t.Error("a hidden memory shows, or not to the manager")
	}
	if code, _ := other.raw("GET", one+"/photo", "", nil); code != 404 {
		t.Errorf("a hidden photo: %d", code)
	}
	stranger.mustDo(404, "GET", "/api/v1/memories?instance="+id, nil)
	edit["hidden"] = false
	p.mustDo(200, "PUT", one, edit)
	friend.mustDo(201, "POST", base+"/memories", map[string]any{"title": "Older", "at": time.Now().Add(-48 * time.Hour)})
	first := friend.mustDo(200, "GET", "/api/v1/memories?limit=1", nil)
	if l := list(friend, "?limit=1&before="+first["next"].(string)); len(l) != 1 || l[0].(map[string]any)["title"] != "Older" {
		t.Errorf("the second page: %v", l)
	}
	friend.mustDo(422, "GET", "/api/v1/memories?before=a-b", nil)

	if r := stranger.mustDo(200, "GET", "/api/v1/recap", nil); r["memories"] != 0.0 || len(r["moments"].([]any)) != 0 {
		t.Errorf("a stranger's year: %v", r)
	}

	// Photos go with their server.
	photos := func() int {
		l, _ := os.ReadDir(filepath.Join(p.app.Cfg.DataDir, "photos"))
		return len(l)
	}
	if photos() != 1 {
		t.Errorf("%d photos", photos())
	}
	friend.mustDo(204, "DELETE", one, nil)
	if photos() != 0 {
		t.Errorf("%d photos after deleting", photos())
	}
}

func TestSeasons(t *testing.T) {
	p := friendsPanel(t)
	id := p.newInstance("Survival")
	base := "/api/v1/instances/" + id
	ctx := context.Background()
	manager := p.invite(map[string]any{"instanceId": id, "roleId": p.roleID("Manager")}, "manager")
	friend := p.invite(map[string]any{"instanceId": id, "roleId": p.roleID("Viewer")}, "friend")

	data := filepath.Join(p.app.Cfg.InstancesDir(), id)
	write := func(rel, text string) {
		t.Helper()
		f := filepath.Join(data, rel)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	keep := map[string]any{"plugins": true, "settings": true, "gamerules": true, "whitelist": true, "inventories": false, "stats": false, "pluginData": false}
	manager.mustDo(409, "POST", base+"/seasons/preview", keep) // not installed
	if err := p.app.Store.SetInstalled(ctx, id, map[string]string{"flavor": "vanilla", "version": "1.21.4"}); err != nil {
		t.Fatal(err)
	}
	write("usercache.json", `[{"name":"Notch","uuid":"`+notchID+`"}]`)
	write("world/level.dat", "level")
	write("world/region/r.0.0.mca", "blocks")
	write("world/stats/"+notchID+".json", `{"stats":{"minecraft:custom":{"minecraft:play_time":720000,"minecraft:deaths":2}}}`)
	if err := p.app.Instances.CountPlayers(ctx, id); err != nil {
		t.Fatal(err)
	}
	friend.mustDo(403, "POST", base+"/seasons/preview", keep)
	pre := manager.mustDo(200, "POST", base+"/seasons/preview", keep)
	if pre["world"] != "world" || pre["bytes"].(float64) == 0 {
		t.Errorf("%v", pre)
	}
	start := map[string]any{"name": "Season 1", "carry": keep, "confirm": "survival"}
	friend.mustDo(403, "POST", base+"/seasons", start)
	manager.mustDo(422, "POST", base+"/seasons", start)
	start["confirm"] = "Survival"
	manager.mustDo(202, "POST", base+"/seasons", start)
	var v map[string]any
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if v = friend.mustDo(200, "GET", base+"/seasons", nil); len(v["seasons"].([]any)) == 2 && v["step"] == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("no new season: %v; %v", v, manager.mustDo(200, "GET", base, nil)["message"])
		}
	}
	old := v["seasons"].([]any)[1].(map[string]any)
	if old["name"] != "Season 1" || old["winner"] != "Notch" || old["endedAt"] == nil || old["archiveSize"].(float64) == 0 {
		t.Errorf("%v", old)
	}
	if _, err := os.Stat(filepath.Join(data, "world")); !os.IsNotExist(err) {
		t.Errorf("the old world is still there: %v", err)
	}
	if code, _ := friend.raw("GET", base+"/seasons/1/archive", "", nil); code != 403 {
		t.Errorf("a friend downloads the world: %d", code)
	}
	if code, b := manager.raw("GET", base+"/seasons/1/archive", "", nil); code != 200 || b[:2] != "PK" {
		t.Errorf("the archive: %d", code)
	}
	manager.mustDo(404, "GET", base+"/seasons/7/archive", nil)
	manager.mustDo(200, "PUT", base+"/seasons/1", map[string]any{"name": "The first"})
	friend.mustDo(403, "DELETE", base+"/seasons/1/archive", nil)
	v = manager.mustDo(200, "DELETE", base+"/seasons/1/archive", nil)
	if s := v["seasons"].([]any)[1].(map[string]any); s["archiveSize"] != nil || s["name"] != "The first" || s["winner"] != "Notch" {
		t.Errorf("%v", s)
	}
	manager.mustDo(404, "DELETE", base+"/seasons/1/archive", nil)

	if err := p.app.Instances.FindMemories(ctx, id); err != nil {
		t.Fatal(err)
	}
	r := friend.mustDo(200, "GET", "/api/v1/recap", nil)
	if r["year"] != float64(time.Now().Year()) || len(r["moments"].([]any)) != 1 {
		t.Errorf("%v", r)
	}
}
