// SPDX-License-Identifier: AGPL-3.0-or-later

// Package hostcheck looks at the machine for the safety check: which ports
// are open, which program opened them, and which updates wait. It only
// reads, and needs no special rights.
package hostcheck

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// Port is an open port on this machine.
type Port struct {
	Protocol string // tcp or udp
	Port     int
	Addrs    []netip.Addr // it listens on; unspecified for all
	UID      int
	// Unit is the systemd service that opened it, Container the ID of the
	// container; both are empty when the kernel does not tell.
	Unit, Container string
}

// Everywhere reports whether it listens on more than this machine itself.
func (p Port) Everywhere() bool {
	return slices.ContainsFunc(p.Addrs, func(a netip.Addr) bool { return !a.IsLoopback() })
}

const (
	sockDiagByFamily = 20 // include/uapi/linux/sock_diag.h
	inetDiagCgroupID = 21 // INET_DIAG_CGROUP_ID in inet_diag.h, Linux 5.10
	stateClosed      = 7  // include/net/tcp_states.h; a UDP socket that waits
	stateListen      = 10
	diagMsgLen       = 72 // struct inet_diag_msg
)

type socket struct {
	proto  string
	addr   netip.AddrPort
	uid    int
	cgroup uint64
}

// Ports lists the open ports of this network namespace. The kernel tells
// for each socket which cgroup made it, and systemd and Docker name those.
func Ports(cgroupRoot string) ([]Port, error) {
	var socks []socket
	for _, q := range []struct {
		proto  string
		number uint8
		state  uint32
	}{{"tcp", unix.IPPROTO_TCP, stateListen}, {"udp", unix.IPPROTO_UDP, stateClosed}} {
		for _, family := range []uint8{unix.AF_INET, unix.AF_INET6} {
			s, err := diag(family, q.number, 1<<q.state)
			if err != nil {
				return nil, fmt.Errorf("list open ports: %w", err)
			}
			for i := range s {
				s[i].proto = q.proto
			}
			socks = append(socks, s...)
		}
	}
	return group(socks, cgroups(cgroupRoot)), nil
}

func group(socks []socket, names map[uint64]string) []Port {
	var out []Port
	for _, s := range socks {
		p := Port{Protocol: s.proto, Port: int(s.addr.Port()), UID: s.uid}
		p.Unit, p.Container = Owner(names[s.cgroup])
		i := slices.IndexFunc(out, func(o Port) bool {
			return o.Protocol == p.Protocol && o.Port == p.Port && o.UID == p.UID && o.Unit == p.Unit && o.Container == p.Container
		})
		if i < 0 {
			i = len(out)
			out = append(out, p)
		}
		if a := s.addr.Addr().Unmap(); !slices.Contains(out[i].Addrs, a) {
			out[i].Addrs = append(out[i].Addrs, a)
		}
	}
	slices.SortFunc(out, func(a, b Port) int {
		return cmp.Or(cmp.Compare(a.Port, b.Port), cmp.Compare(a.Protocol, b.Protocol), cmp.Compare(a.Unit, b.Unit))
	})
	return out
}

// diag asks the kernel for sockets, as ss does.
func diag(family, proto uint8, states uint32) ([]socket, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, unix.NETLINK_SOCK_DIAG)
	if err != nil {
		return nil, err
	}
	defer func() { _ = unix.Close(fd) }()
	_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 5})
	ne := binary.NativeEndian
	req := make([]byte, 16+56)              // nlmsghdr and inet_diag_req_v2
	ne.PutUint32(req[0:], uint32(len(req))) //nolint:gosec // 72
	ne.PutUint16(req[4:], sockDiagByFamily)
	ne.PutUint16(req[6:], unix.NLM_F_REQUEST|unix.NLM_F_DUMP)
	ne.PutUint32(req[8:], 1)
	req[16], req[17] = family, proto
	ne.PutUint32(req[20:], states)
	if err := unix.Sendto(fd, req, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, err
	}
	var out []socket
	buf := make([]byte, 64<<10)
	for {
		n, _, err := unix.Recvfrom(fd, buf, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return nil, err
		}
		msgs, err := syscall.ParseNetlinkMessage(buf[:n])
		if err != nil {
			return nil, err
		}
		for _, m := range msgs {
			switch m.Header.Type {
			case unix.NLMSG_DONE:
				return out, nil
			case unix.NLMSG_ERROR:
				if len(m.Data) >= 4 {
					if e := int32(ne.Uint32(m.Data)); e != 0 { //nolint:gosec // the kernel's errno
						return nil, unix.Errno(-e) //nolint:gosec // a small number
					}
				}
				return out, nil
			case sockDiagByFamily:
				if s, ok := parseDiag(m.Data); ok {
					out = append(out, s)
				}
			}
		}
	}
}

func parseDiag(b []byte) (socket, bool) {
	if len(b) < diagMsgLen {
		return socket{}, false
	}
	ne := binary.NativeEndian
	s := socket{uid: int(ne.Uint32(b[64:]))}
	port := binary.BigEndian.Uint16(b[4:])
	if b[0] == unix.AF_INET {
		s.addr = netip.AddrPortFrom(netip.AddrFrom4([4]byte(b[8:12])), port)
	} else {
		s.addr = netip.AddrPortFrom(netip.AddrFrom16([16]byte(b[8:24])), port)
	}
	for a := b[diagMsgLen:]; len(a) >= 4; {
		l := int(ne.Uint16(a))
		if l < 4 || l > len(a) {
			break
		}
		if ne.Uint16(a[2:])&0x3fff == inetDiagCgroupID && l >= 12 {
			s.cgroup = ne.Uint64(a[4:])
		}
		a = a[min((l+3)&^3, len(a)):]
	}
	return s, true
}

// maxCgroups is far more than a machine has.
const maxCgroups = 20000

// cgroups names every cgroup by its number, which is its folder's inode.
func cgroups(root string) map[uint64]string {
	if _, err := os.Stat(filepath.Join(root, "unified", "cgroup.procs")); err == nil {
		root = filepath.Join(root, "unified") // machines that still use both kinds
	}
	out := map[uint64]string{}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || len(out) >= maxCgroups {
			return fs.SkipDir
		}
		if !d.IsDir() {
			return nil
		}
		var st unix.Stat_t
		if unix.Lstat(p, &st) == nil {
			out[st.Ino] = "/" + strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
		}
		return nil
	})
	return out
}

var containerScope = regexp.MustCompile(`(?:^docker-|^)([0-9a-f]{64})(?:\.scope)?$`)

// Owner reads who a cgroup belongs to: a systemd service or a container.
func Owner(path string) (unit, container string) {
	for part := range strings.SplitSeq(path, "/") {
		if m := containerScope.FindStringSubmatch(part); m != nil {
			return "", m[1]
		}
		if strings.HasSuffix(part, ".service") {
			unit = part
		}
	}
	return unit, ""
}
