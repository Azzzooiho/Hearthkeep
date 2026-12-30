// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// ownMemory separates what the programs use from the cache of files, by
// the kernel's memory.stat. https://docs.kernel.org/admin-guide/cgroup-v2.html
func ownMemory(st map[string]uint64) (own, cache uint64) {
	if anon, ok := st["anon"]; ok { // cgroup v2
		shared := st["shmem"] // counted under "file", but it cannot be given back
		own = anon + shared + st["slab_unreclaimable"] + st["kernel_stack"] + st["pagetables"] + st["percpu"] + st["sock"]
		return own, st["file"] - min(shared, st["file"])
	}
	shared := st["total_shmem"]
	return st["total_rss"] + shared, st["total_cache"] - min(shared, st["total_cache"])
}

// cgroupDir finds a container's folder with memory numbers, or "".
func cgroupDir(root, cid string) string {
	for _, d := range []string{
		filepath.Join(root, "system.slice", "docker-"+cid+".scope"), // systemd's way, Debian's default
		filepath.Join(root, "docker", cid),
	} {
		if _, err := os.Stat(filepath.Join(d, "memory.swap.current")); err == nil {
			return d
		}
	}
	return ""
}

// readCgroup adds what Docker does not tell: swap, and time spent waiting
// for memory.
func readCgroup(dir string, st *agentv1.InstanceStats) {
	if dir == "" || dir == "-" {
		return
	}
	if b, err := os.ReadFile(filepath.Join(dir, "memory.swap.current")); err == nil { //nolint:gosec // built from a container ID
		if v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64); err == nil {
			st.SwapBytes = &v
		}
	}
	// "some avg10=0.00 avg60=0.00 avg300=0.00 total=1234"
	b, err := os.ReadFile(filepath.Join(dir, "memory.pressure")) //nolint:gosec // built from a container ID
	if err != nil {
		return
	}
	line, _, _ := strings.Cut(string(b), "\n")
	if _, total, ok := strings.Cut(line, "total="); ok && strings.HasPrefix(line, "some ") {
		if v, err := strconv.ParseUint(strings.TrimSpace(total), 10, 64); err == nil {
			st.StalledUs = &v
		}
	}
}
