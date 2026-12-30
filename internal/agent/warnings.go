// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/agent/dockerx"
	"github.com/azzzooiho/hearthkeep/internal/agent/hostinfo"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// MinDockerMajor is the oldest Docker Engine major version we support.
const MinDockerMajor = 24

const gib = 1 << 30

// Warnings turns host facts into actionable messages for the admin.
//
// ownImage says that the panel runs from Hearthkeep's own container image.
func Warnings(h hostinfo.Info, d dockerx.Info, ownImage bool) []*agentv1.HostWarning {
	var w []*agentv1.HostWarning
	add := func(code string, sev agentv1.WarningSeverity, msg string) {
		w = append(w, &agentv1.HostWarning{Code: code, Severity: sev, Message: msg})
	}
	const (
		info = agentv1.WarningSeverity_WARNING_SEVERITY_INFO
		warn = agentv1.WarningSeverity_WARNING_SEVERITY_WARNING
		crit = agentv1.WarningSeverity_WARNING_SEVERITY_CRITICAL
	)

	if h.IsContainer && strings.HasPrefix(h.Virtualization, "lxc") {
		add("proxmox_lxc", warn,
			"Hearthkeep is running inside an LXC container. Docker inside LXC needs nesting enabled "+
				"(Proxmox: container → Options → Features → nesting=1, and keyctl=1 for unprivileged containers). "+
				"A Proxmox VM is the recommended host.")
	} else if h.IsContainer {
		add("in_container", warn, fmt.Sprintf(
			"Hearthkeep is running inside a %q container. It is designed to run directly on a VM or physical host.", h.Virtualization))
	}
	if !d.Reachable {
		add("docker_unreachable", crit, "Cannot reach Docker: "+d.Error)
	} else {
		if major, ok := dockerMajor(d.ServerVersion); ok && major < MinDockerMajor {
			add("docker_old", warn, fmt.Sprintf(
				"Docker %s is older than the supported minimum (%d.0). Install Docker CE from Docker's apt repository.",
				d.ServerVersion, MinDockerMajor))
		}
		if d.Rootless {
			add("docker_rootless", info, "Docker is running in rootless mode. Resource limits and low ports may behave differently.")
		}
	}
	if h.CgroupVersion == "v1" || d.CgroupVersion == "1" {
		add("cgroup_v1", warn, "The host uses cgroup v1. Per-instance CPU and memory limits are more reliable with cgroup v2 (the Debian 12/13 default).")
	}
	if h.Arch != "amd64" {
		add("arch_unsupported", warn, "Hearthkeep v1 supports x86_64 (amd64) hosts only; "+h.Arch+" is untested and the Wine/Proton games will not run.")
	}
	if ownImage {
		if strings.Contains(d.OSName, "Docker Desktop") {
			add("docker_desktop", crit, "This is Docker Desktop. Hearthkeep needs Docker on Linux: with Docker Desktop, players cannot reach the game servers.")
		}
	} else if h.OSID != "debian" || (h.OSVersionID != "12" && h.OSVersionID != "13") {
		name := h.OSName
		if name == "" {
			name = "this OS"
		}
		add("os_untested", info, name+" is not a tested platform. Debian 12 and 13 are supported.")
	}
	if h.MemoryTotalBytes > 0 && h.MemoryTotalBytes < 4*gib {
		add("low_memory", info, fmt.Sprintf(
			"The host has %.1f GiB of RAM. Most game servers want 2–4 GiB each; ARK: Survival Ascended needs 12 GiB or more.",
			float64(h.MemoryTotalBytes)/gib))
	}
	switch {
	case h.DataDiskTotalBytes == 0:
	case h.DataDiskFreeBytes < 3*gib && h.DataDiskFreeBytes < h.DataDiskTotalBytes/10:
		add("disk_nearly_full", crit, fmt.Sprintf(
			"The disk is almost full: %.1f GiB is left. Uploads, installs and backups stop, so that running worlds can still be saved. Delete old backups or servers you no longer need.",
			float64(h.DataDiskFreeBytes)/gib))
	case h.DataDiskFreeBytes < 10*gib:
		add("low_disk", warn, fmt.Sprintf(
			"Only %.1f GiB free on the data disk. Game installs need 1–15 GiB each, plus space for backups.",
			float64(h.DataDiskFreeBytes)/gib))
	}
	return w
}

func dockerMajor(v string) (int, bool) {
	maj, _, _ := strings.Cut(v, ".")
	n, err := strconv.Atoi(maj)
	return n, err == nil
}
