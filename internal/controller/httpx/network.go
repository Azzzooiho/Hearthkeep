// SPDX-License-Identifier: AGPL-3.0-or-later

package httpx

import "net/netip"

// Visitor turns an address into who is behind it, for limits: the address
// itself, or for IPv6 the network, because every home has billions of
// addresses there.
func Visitor(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap().WithZone("")
	if a.Is6() {
		if p, err := a.Prefix(64); err == nil {
			return p.String()
		}
	}
	return a.String()
}
