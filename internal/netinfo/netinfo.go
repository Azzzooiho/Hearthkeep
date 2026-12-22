// SPDX-License-Identifier: AGPL-3.0-or-later

// Package netinfo finds this machine's place in the home network: its LAN
// address, its router and its Tailscale address. It sends nothing.
package netinfo

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"net"
	"net/netip"
	"os"
	"strings"
)

// Info describes the machine's network. Unknown addresses are invalid.
type Info struct {
	// Gateway is the router, LAN this machine's address on its network.
	Gateway, LAN netip.Addr
	// Tailscale is this machine's Tailscale address, when it is connected.
	Tailscale netip.Addr
}

var (
	tailscaleRange = netip.MustParsePrefix("100.64.0.0/10")
	// benchmark, documentation and other ranges that are never a public
	// address, beyond what netip knows.
	reserved = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	}
)

// Shared reports whether a is in 100.64.0.0/10, the range providers use
// when many customers share one public address (CGNAT, RFC 6598).
func Shared(a netip.Addr) bool { return tailscaleRange.Contains(a.Unmap()) }

// Public reports whether a can be reached from the internet.
func Public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || !a.IsGlobalUnicast() || a.IsPrivate() || Shared(a) {
		return false
	}
	for _, p := range reserved {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// Get reads the current addresses.
func Get() Info {
	var in Info
	routes, _ := os.ReadFile("/proc/net/route")
	ifname, gw := defaultRoute(routes)
	in.Gateway = gw
	ifs, err := net.Interfaces()
	if err != nil {
		return in
	}
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(ipn.IP)
			if !ok || !ip.Unmap().Is4() {
				continue
			}
			ip = ip.Unmap()
			switch {
			case strings.HasPrefix(ifc.Name, "tailscale") && Shared(ip):
				in.Tailscale = ip
			case ifc.Name == ifname && (!in.LAN.IsValid() || ipn.Contains(gw.AsSlice())):
				in.LAN = ip
			}
		}
	}
	return in
}

// defaultRoute finds the interface and gateway of the IPv4 default route
// with the lowest metric in /proc/net/route.
func defaultRoute(b []byte) (string, netip.Addr) {
	var name string
	var gw netip.Addr
	best := ""
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		raw, err := hex.DecodeString(f[2])
		if err != nil || len(raw) != 4 {
			continue
		}
		var a [4]byte
		binary.BigEndian.PutUint32(a[:], binary.LittleEndian.Uint32(raw))
		ip := netip.AddrFrom4(a)
		if ip.IsUnspecified() {
			continue
		}
		metric := strings.Repeat("0", max(0, 10-len(f[6]))) + f[6]
		if best == "" || metric < best {
			best, name, gw = metric, f[0], ip
		}
	}
	return name, gw
}
