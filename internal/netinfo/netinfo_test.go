// SPDX-License-Identifier: AGPL-3.0-or-later

package netinfo

import (
	"net/netip"
	"testing"
)

func TestDefaultRoute(t *testing.T) {
	const routes = "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT\n" +
		"wlan0\t00000000\t0101A8C0\t0003\t0\t0\t600\t00000000\t0\t0\t0\n" +
		"ens18\t00000000\tFE01A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
		"ens18\t0001A8C0\t00000000\t0001\t0\t0\t100\t00FFFFFF\t0\t0\t0\n"
	name, gw := defaultRoute([]byte(routes))
	if name != "ens18" || gw != netip.MustParseAddr("192.168.1.254") {
		t.Fatalf("%s %s", name, gw)
	}
	if name, gw := defaultRoute(nil); name != "" || gw.IsValid() {
		t.Fatalf("empty table: %s %s", name, gw)
	}
}

func TestPublic(t *testing.T) {
	for a, want := range map[string]bool{
		"8.8.8.8": true, "192.168.1.1": false, "10.0.0.1": false, "172.16.4.4": false, "100.64.0.1": false,
		"100.127.255.254": false, "100.128.0.1": true, "169.254.1.1": false, "127.0.0.1": false, "0.0.0.0": false,
		"192.0.0.4": false, "::ffff:192.168.1.1": false, "2606:4700::1111": true, "fd00::1": false,
	} {
		if got := Public(netip.MustParseAddr(a)); got != want {
			t.Errorf("Public(%s) = %v", a, got)
		}
	}
	if Public(netip.Addr{}) {
		t.Error("the zero address is public")
	}
}
