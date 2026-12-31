// SPDX-License-Identifier: AGPL-3.0-or-later

package netinfo

import (
	"encoding/binary"
	"encoding/hex"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
)

// GameBridge starts the name of every game server's network interface. The
// server's ID follows. Linux allows 15 characters, so 11 for the ID, which
// has 8.
const GameBridge = "hkg-"

// TunnelBridge starts the name of the interface of a tunnel's program.
const TunnelBridge = "hkt-"

// Neighbourhood is what the machine's network settings say about the home.
type Neighbourhood struct {
	// Prefixes are the networks this machine is part of.
	Prefixes []netip.Prefix `json:"prefixes"`
	// Routers are the way out. A router that hides where a visitor comes
	// from puts its own address there instead.
	Routers []netip.Addr `json:"routers"`
	// RouterMACs are the routers' hardware addresses. Everything a router
	// passes in carries one, whatever address it puts on it.
	RouterMACs []string `json:"routerMacs,omitempty"`
}

// Home lists the addresses that never belong to someone on the internet:
// private ones, Tailscale (100.64.0.0/10) and this machine's neighbours.
var Home = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("::1/128"), netip.MustParsePrefix("fc00::/7"), netip.MustParsePrefix("fe80::/10"),
}

// Stranger reports whether a visitor comes from the internet. An address
// that cannot be read counts as one.
func (n Neighbourhood) Stranger(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if !a.IsValid() || slices.Contains(n.Routers, a) {
		return true
	}
	in := func(p netip.Prefix) bool { return p.Contains(a) }
	return !slices.ContainsFunc(Home, in) && !slices.ContainsFunc(n.Prefixes, in)
}

// Or fills in what is not known yet with what was there before, because a
// network that is still starting has no router.
func (n Neighbourhood) Or(before Neighbourhood) Neighbourhood {
	if len(n.Routers) > 0 {
		if len(n.RouterMACs) == 0 && slices.Equal(n.Routers, before.Routers) {
			n.RouterMACs = before.RouterMACs // it was quiet for a while
		}
		return n
	}
	n.Routers, n.RouterMACs = before.Routers, before.RouterMACs
	if len(n.Prefixes) == 0 {
		n.Prefixes = before.Prefixes
	}
	return n
}

// Equal reports whether nothing changed.
func (n Neighbourhood) Equal(o Neighbourhood) bool {
	return slices.Equal(n.Prefixes, o.Prefixes) && slices.Equal(n.Routers, o.Routers) &&
		slices.Equal(n.RouterMACs, o.RouterMACs)
}

// ReadNeighbourhood reads the machine's own networks and its way out. What
// cannot be read is left out: private addresses count as home anyway.
func ReadNeighbourhood() Neighbourhood {
	var n Neighbourhood
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || !homeIface(i.Name) {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			addr, ok := netip.AddrFromSlice(ipn.IP)
			ones, _ := ipn.Mask.Size()
			if !ok || addr.IsLoopback() || addr.IsLinkLocalUnicast() {
				continue
			}
			n.Prefixes = append(n.Prefixes, netip.PrefixFrom(addr.Unmap(), ones).Masked())
		}
	}
	v4, _ := os.ReadFile("/proc/net/route")
	v6, _ := os.ReadFile("/proc/net/ipv6_route")
	n.Routers = append(routersV4(string(v4)), routersV6(string(v6))...)
	arp, _ := os.ReadFile("/proc/net/arp")
	n.RouterMACs = macs(string(arp), n.Routers)
	slices.SortFunc(n.Prefixes, func(a, b netip.Prefix) int { return strings.Compare(a.String(), b.String()) })
	n.Prefixes = slices.Compact(n.Prefixes)
	return n
}

// homeIface leaves out the networks Docker makes: they are private
// addresses, and the fence is about what is behind them.
func homeIface(name string) bool {
	for _, p := range []string{"lo", "docker", "br-", "veth", GameBridge, TunnelBridge} {
		if name == p || p != "lo" && strings.HasPrefix(name, p) {
			return false
		}
	}
	return true
}

// routersV4 reads the default routes from /proc/net/route, where addresses
// are little-endian hex.
func routersV4(s string) []netip.Addr {
	var out []netip.Addr
	for line := range strings.Lines(s) {
		f := strings.Fields(line)
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" || !homeIface(f[0]) {
			continue
		}
		v, err := strconv.ParseUint(f[2], 16, 32)
		if err != nil || v == 0 {
			continue
		}
		var a [4]byte
		binary.LittleEndian.PutUint32(a[:], uint32(v))
		out = append(out, netip.AddrFrom4(a))
	}
	return dedupe(out)
}

// routersV6 reads the default routes from /proc/net/ipv6_route.
func routersV6(s string) []netip.Addr {
	var out []netip.Addr
	zero := strings.Repeat("0", 32)
	for line := range strings.Lines(s) {
		f := strings.Fields(line)
		if len(f) < 10 || f[0] != zero || f[1] != "00" || f[4] == zero || !homeIface(f[9]) {
			continue
		}
		b, err := hex.DecodeString(f[4])
		if err != nil {
			continue
		}
		if a, ok := netip.AddrFromSlice(b); ok {
			out = append(out, a)
		}
	}
	return dedupe(out)
}

// macs reads the routers' hardware addresses from /proc/net/arp.
func macs(s string, routers []netip.Addr) []string {
	var out []string
	for line := range strings.Lines(s) {
		f := strings.Fields(line)
		if len(f) < 6 || !homeIface(f[5]) {
			continue
		}
		a, err := netip.ParseAddr(f[0])
		if err != nil || !slices.Contains(routers, a) {
			continue
		}
		if m, err := net.ParseMAC(f[3]); err == nil && len(m) == 6 && !slices.Equal(m, make(net.HardwareAddr, 6)) {
			out = append(out, m.String())
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func dedupe(a []netip.Addr) []netip.Addr {
	slices.SortFunc(a, netip.Addr.Compare)
	return slices.Compact(a)
}

// OnInternet reports whether this machine has a public IPv4 address itself,
// as a rented server does.
func OnInternet(n Neighbourhood) bool {
	return slices.ContainsFunc(n.Prefixes, func(p netip.Prefix) bool { return p.Addr().Is4() && Public(p.Addr()) })
}
