// SPDX-License-Identifier: AGPL-3.0-or-later

package helper

import (
	"encoding/hex"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
)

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
	slices.SortFunc(n.Prefixes, func(a, b netip.Prefix) int { return strings.Compare(a.String(), b.String()) })
	n.Prefixes = slices.Compact(n.Prefixes)
	return n
}

// homeIface leaves out the networks Docker makes: they are private
// addresses, and the fence is about what is behind them.
func homeIface(name string) bool {
	for _, p := range []string{"lo", "docker", "br-", "veth", GameBridge} {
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
		out = append(out, netip.AddrFrom4([4]byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)}))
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

func dedupe(a []netip.Addr) []netip.Addr {
	slices.SortFunc(a, netip.Addr.Compare)
	return slices.Compact(a)
}
