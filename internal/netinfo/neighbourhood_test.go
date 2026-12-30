// SPDX-License-Identifier: AGPL-3.0-or-later

package netinfo

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestReadsRouters(t *testing.T) {
	v4 := routersV4("Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT\n" +
		"eth0\t00000000\t0101A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
		"eth0\t0001A8C0\t00000000\t0001\t0\t0\t100\t00FFFFFF\t0\t0\t0\n")
	if !slices.Equal(v4, []netip.Addr{netip.MustParseAddr("192.168.1.1")}) {
		t.Errorf("v4: %v", v4)
	}
	zero := strings.Repeat("0", 32)
	v6 := routersV6(zero + " 00 " + zero + " 00 fe800000000000000000000000000001 00000400 00000001 00000000 00000003 eth0\n" +
		zero + " 00 " + zero + " 00 " + zero + " ffffffff 00000001 00000000 00200200 lo\n")
	if !slices.Equal(v6, []netip.Addr{netip.MustParseAddr("fe80::1")}) {
		t.Errorf("v6: %v", v6)
	}
}

func TestStranger(t *testing.T) {
	n := Neighbourhood{
		Prefixes: []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24"), netip.MustParsePrefix("2001:db8:1::/64")},
		Routers:  []netip.Addr{netip.MustParseAddr("192.168.1.1")},
	}
	for a, want := range map[string]bool{
		"127.0.0.1": false, "::1": false, "192.168.1.50": false, "::ffff:192.168.1.50": false, "10.8.0.2": false,
		"100.101.102.103": false, "fe80::2%eth0": false, "fd7a:115c:a1e0::1": false, "2001:db8:1::7": false,
		"8.8.8.8": true, "::ffff:8.8.8.8": true, "2001:db8:2::7": true,
		"192.168.1.1": true, // the router, hiding who it really is
	} {
		if got := n.Stranger(netip.MustParseAddr(a)); got != want {
			t.Errorf("%s: stranger = %v, want %v", a, got, want)
		}
	}
	if !n.Stranger(netip.Addr{}) {
		t.Error("an unknown address must count as a stranger")
	}
}
