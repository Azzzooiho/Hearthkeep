// SPDX-License-Identifier: AGPL-3.0-or-later

package httpx

import "testing"

func TestVisitor(t *testing.T) {
	for ip, want := range map[string]string{
		"203.0.113.5": "203.0.113.5", "::ffff:203.0.113.5": "203.0.113.5", "2001:db8:1:2:3::4": "2001:db8:1:2::/64",
		"fe80::1%eth0": "fe80::/64", "": "", "x": "x",
	} {
		if got := Visitor(ip); got != want {
			t.Errorf("%s: %s, want %s", ip, got, want)
		}
	}
}
