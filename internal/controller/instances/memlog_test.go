// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	builtin "github.com/azzzooiho/hearthkeep/templates"
)

func TestMemBucket(t *testing.T) {
	stalled := func(us uint64) *uint64 { return &us }
	b := &memBucket{}
	none, two := 0, 2
	b.java(nil)
	if !b.empty() {
		t.Error("nothing was read, but there is something to store")
	}
	b.java(&agentv1.JavaMemory{Count: 1, PausedMs: 5, LongestMs: 5, LowBytes: 300, HighBytes: 300, SizeBytes: 900})
	if b.empty() {
		t.Error("what Java said is lost")
	}
	b.java(nil)
	b.java(&agentv1.JavaMemory{Count: 2, PausedMs: 30, LongestMs: 20, LowBytes: 200, HighBytes: 400, NeedBytes: 210, SizeBytes: 900})
	b.add(&agentv1.InstanceStats{OwnBytes: 1000, CacheBytes: 50, MemoryLimitBytes: 4000, StalledUs: stalled(5_000_000)}, false, nil)
	b.add(&agentv1.InstanceStats{OwnBytes: 3000, CacheBytes: 150, MemoryLimitBytes: 4000, StalledUs: stalled(5_250_000)}, true, &none)
	b.add(&agentv1.InstanceStats{OwnBytes: 2000, CacheBytes: 100, MemoryLimitBytes: 4000, StalledUs: stalled(5_300_000)}, true, &two)
	u := b.done()
	if u.OwnAvg != 2000 || u.OwnMax != 3000 || u.CacheAvg != 100 || u.Limit != 4000 || u.Seconds != 15 || u.ReadyS != 10 || u.PlayedS != 5 || *u.PlayersMax != 2 || *u.StalledMs != 300 || u.SwapMax != nil {
		t.Errorf("use %+v", u)
	}
	if *u.GCCount != 3 || *u.GCPaused != 35 || *u.GCWorst != 20 || *u.HeapLow != 200 || *u.HeapHigh != 400 || *u.HeapNeed != 210 || *u.HeapSize != 900 {
		t.Errorf("java %+v", u)
	}
}

func TestMemorySetup(t *testing.T) {
	reg, err := templates.Load(builtin.FS(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	mc, _ := reg.Get("minecraft-java")
	in := store.Instance{TemplateID: "minecraft-java", Install: map[string]string{"version": "1.21.11", "build": "1"}, Settings: map[string]any{"view_distance": 10}}
	base := memorySetup(in, mc)
	same := in
	same.Install = map[string]string{"version": "1.21.11", "build": "2"}
	same.Settings = map[string]any{"view_distance": 10, "motd": "hi", "memory": 8192}
	if memorySetup(same, mc) != base {
		t.Error("a new build or another welcome text must not start learning again")
	}
	far, newer := in, in
	far.Settings = map[string]any{"view_distance": 20}
	newer.Install = map[string]string{"version": "26.1"}
	if memorySetup(far, mc) == base || memorySetup(newer, mc) == base {
		t.Error("view distance and version must start learning again")
	}
}
