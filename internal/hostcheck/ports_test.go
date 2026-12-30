// SPDX-License-Identifier: AGPL-3.0-or-later

package hostcheck

import (
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"
)

func TestOwner(t *testing.T) {
	id := strings.Repeat("ab", 32)
	for path, want := range map[string][2]string{
		"/system.slice/ssh.service":             {"ssh.service", ""},
		"/system.slice/docker-" + id + ".scope": {"", id},
		"/docker/" + id:                         {"", id},
		"/user.slice/user-1000.slice/user@1000.service/app.slice/x.scope": {"user@1000.service", ""},
		"/init.scope": {}, "": {}, "/": {},
	} {
		if u, c := Owner(path); u != want[0] || c != want[1] {
			t.Errorf("%s: %q %q", path, u, c)
		}
	}
}

// The kernel's answer is right about sockets this test opens itself.
func TestPorts(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	u, err := net.ListenPacket("udp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = u.Close() }()
	ps, err := Ports("/sys/fs/cgroup")
	if err != nil {
		t.Skip("this kernel does not list sockets: ", err)
	}
	find := func(proto string, port int) Port {
		t.Helper()
		for _, p := range ps {
			if p.Protocol == proto && p.Port == port {
				return p
			}
		}
		t.Fatalf("%s %d not found in %+v", proto, port, ps)
		return Port{}
	}
	tp := find("tcp", l.Addr().(*net.TCPAddr).Port)
	if tp.Everywhere() || len(tp.Addrs) != 1 || tp.Addrs[0] != netip.MustParseAddr("127.0.0.1") || tp.UID != os.Getuid() {
		t.Errorf("tcp %+v", tp)
	}
	if up := find("udp", u.LocalAddr().(*net.UDPAddr).Port); !up.Everywhere() {
		t.Errorf("udp %+v", up)
	}
	for _, p := range ps {
		t.Logf("%s/%d %v uid %d unit %q container %.12s", p.Protocol, p.Port, p.Addrs, p.UID, p.Unit, p.Container)
	}
}
