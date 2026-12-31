// SPDX-License-Identifier: AGPL-3.0-or-later

package netinfo

import (
	"net/netip"
	"slices"
	"testing"
)

func TestRouterHardwareAddresses(t *testing.T) {
	const arp = `IP address       HW type     Flags       HW address            Mask     Device
192.168.1.1      0x1         0x2         AA:bb:cc:00:11:22     *        eth0
192.168.1.7      0x1         0x2         aa:bb:cc:00:11:33     *        eth0
192.168.1.2      0x1         0x0         00:00:00:00:00:00     *        eth0
192.168.1.1      0x1         0x2         aa:bb:cc:00:11:44     *        br-0123456789ab
`
	got := macs(arp, []netip.Addr{netip.MustParseAddr("192.168.1.1"), netip.MustParseAddr("192.168.1.2")})
	if !slices.Equal(got, []string{"aa:bb:cc:00:11:22"}) {
		t.Fatalf("got %v", got)
	}
}
