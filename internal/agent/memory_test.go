// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"os"
	"path/filepath"
	"testing"

	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

func TestOwnMemory(t *testing.T) {
	// Shared memory is counted under "file", but cannot be given back.
	own, cache := ownMemory(map[string]uint64{"anon": 1000, "file": 500, "shmem": 200, "slab_unreclaimable": 10, "kernel_stack": 5, "pagetables": 5})
	if own != 1220 || cache != 300 {
		t.Errorf("v2: %d %d", own, cache)
	}
	if own, cache = ownMemory(map[string]uint64{"total_rss": 1000, "total_cache": 500, "total_shmem": 200}); own != 1200 || cache != 300 {
		t.Errorf("v1: %d %d", own, cache)
	}
	if own, cache = ownMemory(nil); own != 0 || cache != 0 {
		t.Errorf("nothing told: %d %d", own, cache)
	}
}

func TestReadCgroup(t *testing.T) {
	root := t.TempDir()
	d := filepath.Join(root, "system.slice", "docker-abc.scope")
	if err := os.MkdirAll(d, 0o750); err != nil {
		t.Fatal(err)
	}
	for f, s := range map[string]string{"memory.swap.current": "4096\n", "memory.pressure": "some avg10=0.00 avg60=0.00 avg300=0.00 total=1234\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=99\n"} {
		if err := os.WriteFile(filepath.Join(d, f), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if cgroupDir(root, "other") != "" || cgroupDir(root, "abc") != d {
		t.Fatal("wrong folder")
	}
	var st, unknown agentv1.InstanceStats
	readCgroup(d, &st)
	if st.GetSwapBytes() != 4096 || st.GetStalledUs() != 1234 {
		t.Errorf("read %+v", &st)
	}
	readCgroup("-", &unknown)
	if unknown.SwapBytes != nil || unknown.StalledUs != nil {
		t.Error("what is not visible must stay unknown")
	}
}
