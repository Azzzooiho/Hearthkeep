// SPDX-License-Identifier: AGPL-3.0-or-later

// Package hostinfo inspects the machine the agent runs on.
package hostinfo

import (
	"bufio"
	"bytes"
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Info describes the host.
type Info struct {
	Hostname             string
	OSName               string
	OSID                 string
	OSVersionID          string
	Kernel               string
	Arch                 string
	CPUCount             int
	MemoryTotalBytes     uint64
	MemoryAvailableBytes uint64
	// CPUTicks is the processor time since the start, and CPUStealTicks
	// what other virtual machines on the same hardware took of it.
	CPUTicks, CPUStealTicks uint64
	Virtualization          string // kvm, lxc, none, ... ("unknown" if undetectable)
	IsContainer             bool
	CgroupVersion           string // v1, v2, unknown
	DataDiskTotalBytes      uint64
	DataDiskFreeBytes       uint64
	// IPAddresses of up interfaces, without loopback, link-local and
	// container bridges.
	IPAddresses []string
	Compressed  Compressed
}

// Compressed is the machine's compressed memory (zram): how much fits, how
// much is put away and the memory that takes.
type Compressed struct{ Size, Stored, Used uint64 }

// CompressedMemory reads the machine's compressed memory.
func CompressedMemory() Compressed { return compressed(osFS{}) }

func compressed(fsys FS) Compressed {
	var c Compressed
	b, err := fsys.ReadFile("/proc/swaps")
	if err != nil {
		return c
	}
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 3 || !strings.HasPrefix(f[0], "/dev/zram") {
			continue
		}
		kb, err := strconv.ParseUint(f[2], 10, 64)
		if err != nil {
			continue
		}
		c.Size += kb * 1024
		// The first three numbers: what is stored, compressed, and with
		// everything around it.
		st, err := fsys.ReadFile("/sys/block/" + strings.TrimPrefix(f[0], "/dev/") + "/mm_stat")
		if n := strings.Fields(string(st)); err == nil && len(n) >= 3 {
			stored, err1 := strconv.ParseUint(n[0], 10, 64)
			used, err2 := strconv.ParseUint(n[2], 10, 64)
			if err1 == nil && err2 == nil {
				c.Stored += stored
				c.Used += used
			}
		}
	}
	return c
}

// FS abstracts the files hostinfo reads, so tests can supply fakes.
type FS interface {
	ReadFile(name string) ([]byte, error)
	Stat(name string) (os.FileInfo, error)
}

type osFS struct{}

func (osFS) ReadFile(n string) ([]byte, error)  { return os.ReadFile(n) } //nolint:gosec // fixed /proc, /sys and /etc paths
func (osFS) Stat(n string) (os.FileInfo, error) { return os.Stat(n) }

// Collect gathers host information. dataDir is the directory whose disk
// usage is reported (the panel's data root).
func Collect(ctx context.Context, dataDir string) Info {
	return collect(ctx, osFS{}, dataDir, detectVirtCommand)
}

func collect(ctx context.Context, fsys FS, dataDir string, detect func(context.Context) (string, bool)) Info {
	var in Info
	in.Hostname, _ = os.Hostname()
	in.Arch = runtime.GOARCH
	in.CPUCount = runtime.NumCPU()

	if b, err := fsys.ReadFile("/etc/os-release"); err == nil {
		kv := parseOSRelease(b)
		in.OSName, in.OSID, in.OSVersionID = kv["PRETTY_NAME"], kv["ID"], kv["VERSION_ID"]
	}
	if b, err := fsys.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		in.Kernel = strings.TrimSpace(string(b))
	}
	if b, err := fsys.ReadFile("/proc/meminfo"); err == nil {
		in.MemoryTotalBytes, in.MemoryAvailableBytes = parseMeminfo(b)
	}
	if b, err := fsys.ReadFile("/proc/stat"); err == nil {
		in.CPUTicks, in.CPUStealTicks = parseStat(b)
	}
	in.Virtualization, in.IsContainer = detectVirt(ctx, fsys, detect)
	in.CgroupVersion = cgroupVersion(fsys)
	if dataDir != "" {
		in.DataDiskTotalBytes, in.DataDiskFreeBytes = diskUsage(dataDir)
	}
	in.IPAddresses = ipAddresses()
	in.Compressed = compressed(fsys)
	return in
}

// ipAddresses lists the node's addresses that players or a router could
// reach: IPv4 first, without loopback, link-local and Docker bridges.
func ipAddresses() []string {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var v4, v6 []string
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || isBridge(ifc.Name) {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.IsLinkLocalUnicast() || ipn.IP.IsLoopback() {
				continue
			}
			if ipn.IP.To4() != nil {
				v4 = append(v4, ipn.IP.String())
			} else {
				v6 = append(v6, ipn.IP.String())
			}
		}
	}
	return append(v4, v6...)
}

func isBridge(name string) bool {
	for _, p := range []string{"docker", "br-", "veth", "virbr", "cni", "flannel"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func parseOSRelease(b []byte) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if uq, err := strconv.Unquote(v); err == nil {
			v = uq
		} else {
			v = strings.Trim(v, `'"`)
		}
		out[k] = v
	}
	return out
}

func parseMeminfo(b []byte) (total, avail uint64) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 2 {
			continue
		}
		n, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			continue
		}
		switch f[0] {
		case "MemTotal:":
			total = n * 1024
		case "MemAvailable:":
			avail = n * 1024
		}
	}
	return total, avail
}

// parseStat reads the first line of /proc/stat: user, nice, system, idle,
// iowait, irq, softirq, steal. The two after them are part of user and nice.
func parseStat(b []byte) (total, steal uint64) {
	line, _, _ := bytes.Cut(b, []byte("\n"))
	f := strings.Fields(string(line))
	if len(f) < 9 || f[0] != "cpu" {
		return 0, 0
	}
	for i, s := range f[1:9] {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return 0, 0
		}
		total += n
		if i == 7 {
			steal = n
		}
	}
	return total, steal
}

// containerVirts are systemd-detect-virt answers that mean "OS container".
var containerVirts = map[string]bool{
	"lxc": true, "lxc-libvirt": true, "openvz": true, "docker": true, "podman": true,
	"systemd-nspawn": true, "rkt": true, "wsl": true, "proot": true, "pouch": true, "container-other": true,
}

// detectVirt prefers systemd-detect-virt and falls back to files that are
// readable without root.
func detectVirt(ctx context.Context, fsys FS, detect func(context.Context) (string, bool)) (string, bool) {
	if detect != nil {
		if v, ok := detect(ctx); ok {
			return v, containerVirts[v]
		}
	}
	// systemd writes the container manager name here, e.g. "lxc".
	if b, err := fsys.ReadFile("/run/systemd/container"); err == nil {
		v := strings.TrimSpace(string(b))
		if v != "" {
			return v, true
		}
	}
	if _, err := fsys.Stat("/.dockerenv"); err == nil {
		return "docker", true
	}
	if b, err := fsys.ReadFile("/proc/1/environ"); err == nil {
		for _, kv := range bytes.Split(b, []byte{0}) {
			if v, ok := bytes.CutPrefix(kv, []byte("container=")); ok && len(v) > 0 {
				return string(v), true
			}
		}
	}
	if b, err := fsys.ReadFile("/proc/cpuinfo"); err == nil {
		if bytes.Contains(b, []byte(" hypervisor")) {
			return "vm-other", false
		}
		return "none", false
	}
	return "unknown", false
}

func detectVirtCommand(ctx context.Context) (string, bool) {
	path, err := exec.LookPath("systemd-detect-virt")
	if err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// Ask about containers first: in an LXC guest inside a VM, the container
	// is what matters for Docker.
	out, _ := exec.CommandContext(ctx, path, "--container").Output() //nolint:gosec // path comes from LookPath
	if v := strings.TrimSpace(string(out)); v != "" && v != "none" {
		return v, true
	}
	out, _ = exec.CommandContext(ctx, path).Output() //nolint:gosec // path comes from LookPath; exits 1 with "none" on bare metal
	if v := strings.TrimSpace(string(out)); v != "" {
		return v, true
	}
	return "", false
}

func cgroupVersion(fsys FS) string {
	if _, err := fsys.Stat("/sys/fs/cgroup/cgroup.controllers"); err == nil {
		return "v2"
	}
	if _, err := fsys.Stat("/sys/fs/cgroup/memory"); err == nil {
		return "v1"
	}
	return "unknown"
}

func diskUsage(dir string) (total, free uint64) {
	// Walk up to the nearest existing directory (the data dir may not exist yet).
	for d := dir; ; d = filepath.Dir(d) {
		var st unix.Statfs_t
		if err := unix.Statfs(d, &st); err == nil {
			bs := uint64(st.Bsize) //nolint:gosec // block size is never negative
			return st.Blocks * bs, st.Bavail * bs
		}
		if d == "/" || d == "." {
			return 0, 0
		}
	}
}
