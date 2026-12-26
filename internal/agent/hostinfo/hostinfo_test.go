// SPDX-License-Identifier: AGPL-3.0-or-later

package hostinfo

import (
	"context"
	"io/fs"
	"os"
	"testing"
	"testing/fstest"
)

type mapFS struct{ fstest.MapFS }

func (m mapFS) ReadFile(n string) ([]byte, error)  { return m.MapFS.ReadFile(trim(n)) }
func (m mapFS) Stat(n string) (os.FileInfo, error) { return fs.Stat(m.MapFS, trim(n)) }
func trim(n string) string                         { return n[1:] }

func TestCollectDebianLXC(t *testing.T) {
	f := mapFS{fstest.MapFS{
		"etc/os-release":                   {Data: []byte("PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\nID=debian\nVERSION_ID=\"12\"\n")},
		"proc/meminfo":                     {Data: []byte("MemTotal:        8000000 kB\nMemFree: 1 kB\nMemAvailable:    6000000 kB\n")},
		"proc/stat":                        {Data: []byte("cpu  100 1 50 800 9 0 10 30 7 0\ncpu0 1 1 1 1 1 1 1 1 1 1\n")},
		"proc/swaps":                       {Data: []byte("Filename Type Size Used Priority\n/dev/sda5 partition 999 0 -2\n/dev/zram1 partition 4000000 1000 100\n")},
		"sys/block/zram1/mm_stat":          {Data: []byte(" 3000 900 1000 0 1200 0 0 0 0\n")},
		"run/systemd/container":            {Data: []byte("lxc\n")},
		"sys/fs/cgroup/cgroup.controllers": {Data: []byte("cpu memory")},
	}}
	in := collect(context.Background(), f, "", nil)
	if in.OSID != "debian" || in.OSVersionID != "12" || in.OSName != "Debian GNU/Linux 12 (bookworm)" {
		t.Fatalf("os: %+v", in)
	}
	if in.MemoryTotalBytes != 8000000*1024 || in.MemoryAvailableBytes != 6000000*1024 {
		t.Fatalf("mem: %d %d", in.MemoryTotalBytes, in.MemoryAvailableBytes)
	}
	if in.Compressed != (Compressed{Size: 4000000 * 1024, Stored: 3000, Used: 1000}) {
		t.Fatalf("compressed: %+v", in.Compressed)
	}
	if in.CPUTicks != 1000 || in.CPUStealTicks != 30 {
		t.Fatalf("cpu: %d %d", in.CPUTicks, in.CPUStealTicks)
	}
	if in.Virtualization != "lxc" || !in.IsContainer {
		t.Fatalf("virt: %q %v", in.Virtualization, in.IsContainer)
	}
	if in.CgroupVersion != "v2" {
		t.Fatalf("cgroup: %q", in.CgroupVersion)
	}
}

func TestDetectVirtPrefersCommand(t *testing.T) {
	f := mapFS{fstest.MapFS{"proc/cpuinfo": {Data: []byte("flags : fpu hypervisor")}}}
	v, c := detectVirt(context.Background(), f, func(context.Context) (string, bool) { return "kvm", true })
	if v != "kvm" || c {
		t.Fatalf("got %q %v", v, c)
	}
	v, c = detectVirt(context.Background(), f, func(context.Context) (string, bool) { return "", false })
	if v != "vm-other" || c {
		t.Fatalf("fallback got %q %v", v, c)
	}
}

func TestProcEnvironContainer(t *testing.T) {
	f := mapFS{fstest.MapFS{"proc/1/environ": {Data: []byte("PATH=/bin\x00container=lxc\x00")}}}
	v, c := detectVirt(context.Background(), f, nil)
	if v != "lxc" || !c {
		t.Fatalf("got %q %v", v, c)
	}
}
