// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestMaintenanceAPI(t *testing.T) {
	p := adminPanel(t)
	id := p.newInstance("Survival")
	base := "/api/v1/instances/" + id
	friend := p.invite(map[string]any{"roleId": p.roleID("Manager"), "instanceId": id}, "friend")
	on := map[string]any{"on": true}

	// Even someone who manages the server cannot switch it.
	friend.mustDo(403, "PUT", base+"/maintenance", on)
	friend.mustDo(403, "PUT", "/api/v1/system/maintenance", on)
	p.mustDo(404, "PUT", "/api/v1/instances/nope/maintenance", on)

	blocked := func() bool {
		a := friend.mustDo(409, "POST", base+"/actions/start", nil)
		return strings.Contains(fmt.Sprint(a["detail"]), "aintenance mode is on")
	}
	if blocked() {
		t.Error("blocked before maintenance")
	}
	if v := p.mustDo(200, "PUT", base+"/maintenance", on); v["maintenance"] != true {
		t.Errorf("%v", v)
	}
	if !blocked() {
		t.Error("server maintenance does not block")
	}
	p.mustDo(200, "PUT", base+"/maintenance", map[string]any{"on": false})
	if blocked() {
		t.Error("still blocked")
	}
	p.mustDo(200, "PUT", "/api/v1/system/maintenance", on)
	if v := friend.mustDo(200, "GET", "/api/v1/system/maintenance", nil); v["on"] != true || v["by"] != "admin" {
		t.Errorf("%v", v)
	}
	if !blocked() {
		t.Error("panel maintenance does not block")
	}
}

func TestActivityShowsOnlyWhatOneMaySee(t *testing.T) {
	p := adminPanel(t)
	id := p.newInstance("Survival")
	hidden := p.newInstance("Hidden")
	gone := p.newInstance("Gone")
	friend := p.invite(map[string]any{"roleId": p.roleID("Viewer"), "instanceId": id}, "friend")
	for _, i := range []string{id, hidden} {
		b := "/api/v1/instances/" + i
		p.mustDo(200, "PUT", b+"/settings", map[string]any{"values": map[string]any{"max_players": 9}})
		p.mustDo(200, "PUT", b+"/maintenance", map[string]any{"on": true})
	}
	p.mustDo(204, "DELETE", "/api/v1/instances/"+gone, nil)

	list := func(c *testPanel, q string) (out []string) {
		t.Helper()
		for _, e := range c.mustDo(200, "GET", "/api/v1/activity"+q, nil)["entries"].([]any) {
			m := e.(map[string]any)
			for _, k := range []string{"ip", "target"} {
				if _, ok := m[k]; ok {
					t.Errorf("%s in the feed: %v", k, m)
				}
			}
			out = append(out, fmt.Sprintf("%v %v %v", m["username"], m["action"], m["instance"]))
		}
		return out
	}
	all := list(p, "?limit=100")
	for _, want := range []string{"admin instance.maintenance Hidden", "admin instance.settings Survival", "admin instance.delete Gone"} {
		if !slices.Contains(all, want) {
			t.Errorf("admin misses %q in %v", want, all)
		}
	}
	mine := list(friend, "?limit=100")
	if !slices.Contains(mine, "admin instance.maintenance Survival") {
		t.Errorf("%v", mine)
	}
	for _, e := range mine {
		if strings.Contains(e, "Hidden") || strings.Contains(e, "Gone") || strings.Contains(e, "instance.settings") {
			t.Errorf("leaked: %s", e)
		}
	}
	if l := list(p, "?limit=100&instance="+id); slices.ContainsFunc(l, func(s string) bool { return !strings.HasSuffix(s, "Survival") }) {
		t.Errorf("%v", l)
	}
	friend.mustDo(404, "GET", "/api/v1/activity?instance="+hidden, nil)
	p.mustDo(404, "GET", "/api/v1/activity?instance=nope", nil)

	// Pages follow each other without gaps.
	first := p.mustDo(200, "GET", "/api/v1/activity?limit=1", nil)
	next := list(p, fmt.Sprintf("?limit=100&before=%.0f", first["next"]))
	if len(next) != len(all)-1 || next[0] != all[1] {
		t.Errorf("%v then %v", all, next)
	}
}

func TestFileSearchAPI(t *testing.T) {
	p := adminPanel(t)
	id := p.newInstance("Survival")
	hidden := p.newInstance("Hidden")
	viewer := p.invite(map[string]any{"roleId": p.roleID("Viewer"), "instanceId": id}, "viewer")
	manager := p.invite(map[string]any{"roleId": p.roleID("Manager"), "instanceId": id}, "manager")
	for _, i := range []string{id, hidden} {
		p.mustDo(204, "POST", "/api/v1/instances/"+i+"/files/mkdir", map[string]any{"path": "findme"})
	}
	count := func(c *testPanel, q string) int {
		t.Helper()
		return len(c.mustDo(200, "GET", "/api/v1/search/files?q="+q, nil)["files"].([]any))
	}
	if n := count(p, "FINDM"); n != 2 {
		t.Errorf("admin finds %d", n)
	}
	if n := count(manager, "findme"); n != 1 {
		t.Errorf("manager finds %d", n)
	}
	if n := count(viewer, "findme"); n != 0 {
		t.Errorf("viewer finds %d", n)
	}
	p.mustDo(422, "GET", "/api/v1/search/files?q=f", nil)
}
