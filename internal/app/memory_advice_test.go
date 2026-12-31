// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

func TestMemoryAdvice(t *testing.T) {
	p := adminPanel(t)
	id := p.newInstance("Survival")
	base := "/api/v1/instances/" + id
	get := func(who *testPanel) map[string]any {
		t.Helper()
		a, _ := who.mustDo(200, "GET", base+"/memory-advice", nil)["advice"].(map[string]any)
		if a == nil {
			t.Fatal("no advice")
		}
		return a
	}
	if a := get(p); a["state"] != "learning" || a["fromMiB"] != 4096.0 {
		t.Errorf("%v", a)
	}

	// Ten minutes before a crash are enough to ask for more.
	ctx := context.Background()
	if err := p.app.Store.SetInstalled(ctx, id, map[string]string{}); err != nil {
		t.Fatal(err)
	}
	limit := int64(4096+1024+512) << 20
	if err := p.app.Store.AddMemoryUse(ctx, id, store.MemoryUse{TS: time.Now().Unix()/600*600 - 600, Span: 600, Seconds: 600, ReadyS: 600, Limit: limit, OwnMax: limit, OutOfMemory: 1, Setup: p.app.Instances.MemorySetup(ctx, id)}); err != nil {
		t.Fatal(err)
	}
	// The answer is kept for up to ten minutes; a change asks again.
	for _, m := range []int{4608, 4096} {
		p.mustDo(200, "PUT", base+"/settings", map[string]any{"values": map[string]any{"memory": m}})
		get(p)
	}
	if a := get(p); a["state"] != "raise" || a["toMiB"] != 6144.0 {
		t.Fatalf("%v", a)
	}

	// A friend may look, but only change it with the permission.
	friend := p.invite(map[string]any{"roleId": p.roleID("Viewer")}, "tom")
	if a := get(friend); a["state"] != "raise" {
		t.Errorf("%v", a)
	}
	friend.mustDo(403, "POST", base+"/memory-advice", map[string]any{"do": "apply", "toMiB": 6144})
	friend.mustDo(403, "GET", "/api/v1/memory/shelf", nil)
	if h := friend.mustDo(200, "GET", "/api/v1/memory-advice", nil)["hints"].([]any); len(h) != 0 {
		t.Errorf("hints for someone who may not follow them: %v", h)
	}
	if h := p.mustDo(200, "GET", "/api/v1/memory-advice", nil)["hints"].([]any); len(h) != 1 {
		t.Errorf("%v", h)
	}

	p.mustDo(409, "POST", base+"/memory-advice", map[string]any{"do": "apply", "toMiB": 5120})
	if a, _ := p.mustDo(200, "POST", base+"/memory-advice", map[string]any{"do": "apply", "toMiB": 6144})["advice"].(map[string]any); a["fromMiB"] != 6144.0 || a["undoMiB"] != 4096.0 {
		t.Errorf("%v", a)
	}
	if v := p.mustDo(200, "GET", base+"/settings", nil)["values"].(map[string]any); v["memory"] != 6144.0 {
		t.Errorf("memory %v", v["memory"])
	}
	p.mustDo(200, "POST", base+"/memory-advice", map[string]any{"do": "undo"})
	if v := p.mustDo(200, "GET", base+"/settings", nil)["values"].(map[string]any); v["memory"] != 4096.0 {
		t.Errorf("memory %v", v["memory"])
	}
	p.mustDo(409, "POST", base+"/memory-advice", map[string]any{"do": "undo"})

	s := p.mustDo(200, "GET", "/api/v1/memory/shelf?choose=true&servers="+id, nil)
	if s["known"] != true || s["totalBytes"].(float64) <= 0 {
		t.Errorf("%v", s)
	}
}
