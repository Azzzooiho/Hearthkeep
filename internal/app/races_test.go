// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRacingAPI(t *testing.T) {
	p := adminPanel(t)
	id := p.mustDo(201, "POST", "/api/v1/instances", map[string]any{"name": "AC", "templateId": "assetto-corsa"})["id"].(string)
	for i := 0; ; i++ { // there is no Docker here, so installing fails
		if v := p.mustDo(200, "GET", "/api/v1/instances/"+id, nil); v["busy"] == nil || v["busy"] == "" {
			break
		} else if i > 500 {
			t.Fatalf("%v", v)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := p.app.Store.SetInstalled(context.Background(), id, nil); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(p.app.Cfg.DataDir, "instances", id)
	for f, s := range map[string]string{
		"cfg/server_cfg.ini": "[SERVER]\nTRACK=imola\nPASSWORD=secret\n[PRACTICE]\nTIME=10\n", "cfg/entry_list.ini": "[CAR_0]\nMODEL=abarth500\n",
		"content/cars/abarth500/data.acd": "x", "content/tracks/imola/data/surfaces.ini": "x", "content/tracks/imola/ui/ui_track.json": `{"name":"Imola","pitboxes":"24"}`,
	} {
		full := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	base := "/api/v1/instances/" + id

	v := p.mustDo(200, "GET", base+"/race-weekend", nil)
	plan := v["now"].(map[string]any)
	if v["game"] != "ac" || plan["track"] != "imola" || len(v["presets"].([]any)) != 3 {
		t.Fatalf("%v", v)
	}
	plan["values"].(map[string]any)["race_laps"] = "5"
	c := p.mustDo(200, "POST", base+"/race-weekend/check", plan)
	if len(c["issues"].([]any)) != 0 || len(c["files"].([]any)) != 2 {
		t.Fatalf("%v", c)
	}
	p.mustDo(204, "PUT", base+"/race-weekend", map[string]any{"weekend": plan})
	if now := p.mustDo(200, "GET", base+"/race-weekend", nil)["now"].(map[string]any); now["values"].(map[string]any)["race_laps"] != "5" {
		t.Errorf("%v", now)
	}
	saved := p.mustDo(200, "POST", base+"/race-weekend/saved", map[string]any{"name": "Friday", "plan": plan})["saved"].([]any)
	if len(saved) != 1 {
		t.Errorf("%v", saved)
	}

	upload := func(who *testPanel, name string, want int) map[string]any {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "controller", "racing", "testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		code, body := who.raw("PUT", base+"/races/upload?name="+name, "application/octet-stream", b)
		if code != want {
			t.Fatalf("%s: %d %v", name, code, body)
		}
		var res map[string]any
		if err := json.Unmarshal([]byte(body), &res); err != nil {
			t.Fatal(err)
		}
		return res
	}
	upload(p, "2019_3_2_21_21_QUALIFY.json", 200)
	race := upload(p, "2019_3_2_21_36_RACE.json", 200)
	if race["added"] != true || upload(p, "2019_3_2_21_36_RACE.json", 200)["added"] != false {
		t.Errorf("%v", race)
	}
	at := base + "/races/" + fmt.Sprint(race["id"])
	r := p.mustDo(200, "GET", at, nil)
	rows, people := r["rows"].([]any), r["people"].([]any)
	if r["qualifying"].(float64) == 0 || r["uploaded"] != true || len(rows) == 0 || len(rows[0].(map[string]any)["places"].([]any)) == 0 || r["winner"] == "" {
		t.Fatalf("%v", r)
	}
	who := people[int(rows[0].(map[string]any)["drivers"].([]any)[0].(float64))].(map[string]any)
	fix := map[string]any{"driver": who["key"], "kind": "disqualify", "reason": "Cut the chicane"}

	champ := p.mustDo(200, "POST", base+"/championships", map[string]any{"name": "Winter", "points": map[string]any{"positions": []int{10, 5, 1}, "pole": 1, "fastest": 0},
		"rounds": []any{map[string]any{"name": "Imola", "race": race["id"], "qualify": r["qualifying"]}, map[string]any{"name": "Spa"}}})
	if d := champ["drivers"].([]any); len(d) == 0 || d[0].(map[string]any)["wins"].(float64) != 1 {
		t.Fatalf("%v", champ)
	}

	// Friends may look, and say who they are, but not change anything.
	kim := p.invite(map[string]any{"roleId": p.roleID("Viewer"), "instanceId": id}, "kim")
	kim.mustDo(200, "GET", at, nil)
	kim.mustDo(200, "GET", base+"/championships", nil)
	kim.mustDo(200, "GET", base+"/race-records", nil)
	kim.mustDo(403, "GET", base+"/race-weekend", nil)
	kim.mustDo(403, "PUT", base+"/race-weekend", map[string]any{"weekend": plan})
	kim.mustDo(403, "POST", at+"/corrections", fix)
	kim.mustDo(403, "DELETE", at, nil)
	upload(kim, "2019_3_2_22_28_RACE.json", 403)
	kim.mustDo(403, "PUT", base+"/race-drivers", map[string]any{"driver": who["key"], "account": "admin"})
	kim.mustDo(204, "PUT", base+"/race-drivers", map[string]any{"driver": who["key"], "account": "kim"})
	mine := false
	for _, x := range kim.mustDo(200, "GET", at, nil)["people"].([]any) {
		mine = mine || x.(map[string]any)["me"] == true
	}
	if !mine {
		t.Error("kim is nobody")
	}
	lee := p.invite(map[string]any{"roleId": p.roleID("Viewer"), "instanceId": id}, "lee")
	lee.mustDo(403, "PUT", base+"/race-drivers", map[string]any{"driver": who["key"], "account": "lee"})
	lee.mustDo(403, "PUT", base+"/race-drivers", map[string]any{"driver": who["key"], "account": ""})

	r = p.mustDo(200, "POST", at+"/corrections", fix)
	list := r["corrections"].([]any)
	if len(list) != 1 || r["winner"] == who["name"] {
		t.Fatalf("%v", r["corrections"])
	}
	p.mustDo(200, "DELETE", at+"/corrections/"+fmt.Sprint(list[0].(map[string]any)["id"]), nil)
	p.mustDo(422, "DELETE", at, nil) // it counts
	p.mustDo(204, "DELETE", base+"/championships/"+fmt.Sprint(champ["id"]), nil)
	p.mustDo(204, "DELETE", at, nil)
	p.mustDo(404, "GET", at, nil)

	other := p.newInstance("Survival")
	p.mustDo(422, "GET", "/api/v1/instances/"+other+"/race-weekend", nil)
	p.mustDo(404, "GET", "/api/v1/instances/"+other+"/races/1", nil)
}
