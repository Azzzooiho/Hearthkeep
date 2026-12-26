// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import "testing"

func TestSleepSettingsAPI(t *testing.T) {
	p := adminPanel(t)
	id := p.newInstance("Survival")
	base := "/api/v1/instances/" + id

	v := p.mustDo(200, "PATCH", base, map[string]any{"stopWhenEmpty": 15, "wakeOnJoin": true})
	if v["stopWhenEmpty"] != float64(15) || v["wakeOnJoin"] != true {
		t.Errorf("patched: %v", v)
	}
	// Other changes leave it alone.
	if v = p.mustDo(200, "PATCH", base, map[string]any{"autostart": true}); v["wakeOnJoin"] != true {
		t.Errorf("autostart changed sleep: %v", v)
	}
	p.mustDo(422, "PATCH", base, map[string]any{"stopWhenEmpty": 0})
	p.mustDo(422, "PATCH", base, map[string]any{"stopWhenEmpty": 1441})
	p.mustDo(200, "PATCH", base, map[string]any{"stopWhenEmpty": 0, "wakeOnJoin": false})

	p.mustDo(422, "PATCH", base, map[string]any{"compressedMemory": true}) // Minecraft does not offer it

	r := p.mustDo(200, "GET", base+"/resources", nil)
	if r["memoryLimitBytes"].(float64) < 1<<30 || r["run"] != nil {
		t.Errorf("resources: %v", r)
	}
	p.mustDo(409, "POST", base+"/countdown", map[string]any{"minutes": 5})
	p.mustDo(422, "POST", base+"/countdown", map[string]any{"minutes": 0})
	p.mustDo(409, "DELETE", base+"/countdown", nil)
}

func TestForcedStartIsForAdmins(t *testing.T) {
	p := adminPanel(t)
	id := p.newInstance("Survival")
	hidden := p.newInstance("Hidden")
	friend := p.invite(map[string]any{"roleId": p.roleID("Operator"), "instanceId": id}, "friend")
	base := "/api/v1/instances/"
	friend.mustDo(403, "POST", base+id+"/actions/start?force=true", nil)
	friend.mustDo(404, "GET", base+hidden+"/resources", nil)
	friend.mustDo(404, "POST", base+hidden+"/countdown", map[string]any{"minutes": 5})
	friend.mustDo(403, "PATCH", base+id, map[string]any{"stopWhenEmpty": 5})
}
