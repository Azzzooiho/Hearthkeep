// SPDX-License-Identifier: AGPL-3.0-or-later

package defaults

import (
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	builtin "github.com/azzzooiho/hearthkeep/templates"
)

func TestPickMemory(t *testing.T) {
	reg, err := templates.Load(builtin.FS(), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	mc, ok := reg.Get("minecraft-java")
	if !ok {
		t.Fatal("no Minecraft template")
	}
	// The limit is the setting plus a quarter plus 512 MiB.
	for _, c := range []struct {
		name    string
		freeMiB int64
		want    int
		mib     int
		reason  string
	}{
		{"plenty", 16384, 0, 4096, Recommended},
		{"just enough", 5632, 0, 4096, Recommended},
		{"a little short", 5631, 0, 3584, Less},
		{"small machine", 3100, 0, 2048, Less},
		{"only the least", 1792, 0, 1024, Less},
		{"not even that", 900, 0, 1024, Tight},
		{"a big modpack", 16384, 8192, 8192, Recommended},
		{"a big modpack on a small machine", 8192, 8192, 6144, Less},
	} {
		got, ok := PickMemory(mc, c.freeMiB<<20, c.want)
		if !ok || got.MiB != c.mib || got.Reason != c.reason || got.Setting != "memory" {
			t.Errorf("%s: %+v; want %d MiB, %s", c.name, got, c.mib, c.reason)
		}
	}
	if got, _ := PickMemory(mc, -1, 0); got.MiB != 4096 || got.Reason != Unknown {
		t.Errorf("unknown memory: %+v", got)
	}
	// Every built-in game gets a value its own rules accept.
	for _, tpl := range reg.All() {
		for _, free := range []int64{-1, 0, 2 << 30, 64 << 30} {
			m, ok := PickMemory(tpl, free, 0)
			if !ok {
				continue
			}
			for i := range tpl.Settings {
				s := &tpl.Settings[i]
				if s.Key == m.Setting && (s.Min != nil && int64(m.MiB) < *s.Min || s.Max != nil && int64(m.MiB) > *s.Max) {
					t.Errorf("%s: %d MiB is outside the setting's limits", tpl.ID, m.MiB)
				}
			}
		}
	}
}
