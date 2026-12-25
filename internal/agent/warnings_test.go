// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/agent/dockerx"
	"github.com/azzzooiho/hearthkeep/internal/agent/hostinfo"
)

func codes(h hostinfo.Info, d dockerx.Info) map[string]bool {
	out := map[string]bool{}
	for _, w := range Warnings(h, d, false) {
		out[w.Code] = true
	}
	return out
}

func goodHost() hostinfo.Info {
	return hostinfo.Info{
		OSID: "debian", OSVersionID: "12", Arch: "amd64", Virtualization: "kvm", CgroupVersion: "v2",
		MemoryTotalBytes: 16 * gib, DataDiskTotalBytes: 200 * gib, DataDiskFreeBytes: 150 * gib,
	}
}

func TestNoWarningsOnHealthyHost(t *testing.T) {
	got := codes(goodHost(), dockerx.Info{Reachable: true, ServerVersion: "29.1.0", CgroupVersion: "2"})
	if len(got) != 0 {
		t.Fatalf("unexpected warnings: %v", got)
	}
}

func TestWarnings(t *testing.T) {
	h := goodHost()
	h.Virtualization, h.IsContainer = "lxc", true
	h.MemoryTotalBytes = 2 * gib
	h.DataDiskFreeBytes = 1 * gib
	h.OSID, h.OSVersionID = "ubuntu", "24.04"
	got := codes(h, dockerx.Info{Reachable: true, ServerVersion: "20.10.24", Rootless: true})
	for _, c := range []string{"proxmox_lxc", "docker_old", "docker_rootless", "low_memory", "low_disk", "os_untested"} {
		if !got[c] {
			t.Errorf("missing %s in %v", c, got)
		}
	}
	got = codes(goodHost(), dockerx.Info{Error: "boom"})
	if !got["docker_unreachable"] {
		t.Errorf("missing docker_unreachable: %v", got)
	}
}
