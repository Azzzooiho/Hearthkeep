// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestModsAPI(t *testing.T) {
	var cfKey string
	modrinth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/search" {
			_, _ = w.Write([]byte(`{"hits":[{"project_id":"P1","slug":"lith","title":"Lithium","project_type":"mod","downloads":5}],"total_hits":1}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer modrinth.Close()
	cf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfKey = r.Header.Get("x-api-key")
		if r.Method == http.MethodPost && r.URL.Path == "/v1/mods" {
			_, _ = w.Write([]byte(`{"data":[{"id":928708,"name":"Cybers Structures","slug":"cs","summary":"s"}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer cf.Close()

	admin := adminPanel(t, func(o *Options) {
		o.ModBases["modrinth"] = modrinth.URL
		o.ModBases["curseforge"] = cf.URL
	})
	id := admin.newInstance("Modded")
	base := "/api/v1/instances/" + id

	// Vanilla takes no mods.
	ctx := context.Background()
	if err := admin.app.Store.SetInstalled(ctx, id, map[string]string{"flavor": "vanilla", "version": "1.21.4"}); err != nil {
		t.Fatal(err)
	}
	out := admin.mustDo(200, "GET", base+"/mods", nil)
	if out["available"] != false || !strings.Contains(out["message"].(string), "Fabric") {
		t.Fatalf("vanilla: %v", out)
	}
	for _, x := range admin.mustDo(200, "GET", "/api/v1/templates", nil)["templates"].([]any) {
		tm := x.(map[string]any)
		if want := tm["id"] == "minecraft-java"; tm["features"].(map[string]any)["mods"] != want {
			t.Fatalf("%v features: %v", tm["id"], tm["features"])
		}
	}
	if err := admin.app.Store.SetInstalled(ctx, id, map[string]string{"flavor": "paper", "version": "1.21.4"}); err != nil {
		t.Fatal(err)
	}
	out = admin.mustDo(200, "GET", base+"/mods", nil)
	if out["available"] != true || out["label"] != "Plugins" || out["dir"] != "plugins" || out["curseforgeKey"] != false {
		t.Fatalf("paper: %v", out)
	}
	if got := out["sources"].([]any); len(got) != 3 {
		t.Fatalf("sources %v", got)
	}
	found := admin.mustDo(200, "GET", base+"/mods/search?source=modrinth&query=lith", nil)
	if p := found["projects"].([]any); len(p) != 1 || p[0].(map[string]any)["name"] != "Lithium" {
		t.Fatalf("search: %v", found)
	}
	// Without a key, CurseForge says so.
	admin.mustDo(422, "GET", base+"/mods/search?source=curseforge&query=x", nil)
	admin.mustDo(422, "GET", "/api/v1/curseforge/mods?ids=928708", nil)

	// Only admins set the key, and it is never shown back.
	viewer := admin.invite(map[string]any{"roleId": admin.roleID("Viewer"), "instanceId": id}, "viewer")
	viewer.mustDo(403, "PUT", "/api/v1/integrations/curseforge-key", map[string]any{"key": "nope"})
	viewer.mustDo(403, "GET", base+"/mods", nil)
	admin.mustDo(204, "PUT", "/api/v1/integrations/curseforge-key", map[string]any{"key": " cf-secret "})
	if in := viewer.mustDo(200, "GET", "/api/v1/integrations", nil); in["curseforgeKey"] != true {
		t.Fatalf("integrations: %v", in)
	}
	names := viewer.mustDo(200, "GET", "/api/v1/curseforge/mods?ids=928708", nil)
	if p := names["projects"].([]any); len(p) != 1 || p[0].(map[string]any)["name"] != "Cybers Structures" || cfKey != "cf-secret" {
		t.Fatalf("lookup: %v (key %q)", names, cfKey)
	}
	admin.mustDo(422, "GET", "/api/v1/curseforge/mods?ids=1,../x", nil)
	admin.mustDo(204, "DELETE", "/api/v1/integrations/curseforge-key", nil)
	if in := admin.mustDo(200, "GET", "/api/v1/integrations", nil); in["curseforgeKey"] != false {
		t.Fatalf("after delete: %v", in)
	}
}
