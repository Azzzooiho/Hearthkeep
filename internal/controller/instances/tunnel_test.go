// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// Behind a tunnel everyone shares one address, so banning it bans everyone.
func TestAddressBan(t *testing.T) {
	shared := store.Instance{Tunnel: true}
	for line, refused := range map[string]bool{
		"ban-ip 172.20.0.2": true, "/ban-ip 172.20.0.2": true, " BAN-IP Steve rude": true, "minecraft:ban-ip Steve": true,
		"ban-ip 127.0.0.1": true, "banip Steve": true,
		"ban-ip 203.0.113.9": false, "ban Steve": false, "ban-ip": false, "say ban-ip Steve": false, "pardon-ip 172.20.0.2": false,
	} {
		if got := checkAddressBan(shared, line) != nil; got != refused {
			t.Errorf("%q: refused %v", line, got)
		}
	}
	for _, in := range []store.Instance{{}, {Tunnel: true, TunnelReal: true}} {
		if checkAddressBan(in, "ban-ip 172.20.0.2") != nil {
			t.Errorf("%+v: refused, but the server knows real addresses", in)
		}
	}
}
