// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"net/netip"
	"strconv"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/hostcheck"
)

func TestJoinPorts(t *testing.T) {
	all, self := netip.MustParseAddr("0.0.0.0"), netip.MustParseAddr("127.0.0.1")
	got := joinPorts([]hostcheck.Port{
		{Protocol: "tcp", Port: 22, Addrs: []netip.Addr{all}, Unit: "ssh.service"},
		{Protocol: "tcp", Port: 25565, Addrs: []netip.Addr{all}, Unit: "docker.service"}, // Docker's own program
		{Protocol: "udp", Port: 19132, Addrs: []netip.Addr{all}, Container: "cid2"},      // on the host's network
		{Protocol: "tcp", Port: 5432, Addrs: []netip.Addr{self}, UID: 7},
	}, []box{
		{id: "cid1", name: "hearthkeep-a", instance: "a", ports: []published{{"tcp", 25565, all}, {"tcp", 25565, netip.MustParseAddr("::")}, {"udp", 25566, all}, {"tcp", 8080, self}}},
		{id: "cid2", name: "hearthkeep-b", instance: "b"},
	})
	want := []string{"tcp 22 ssh.service   false", "tcp 5432    true", "tcp 8080  hearthkeep-a a true", "udp 19132  hearthkeep-b b false", "tcp 25565  hearthkeep-a a false", "udp 25566  hearthkeep-a a false"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i, p := range got {
		if s := p.GetProtocol() + " " + strconv.Itoa(int(p.GetPort())) + " " + p.GetUnit() + " " + p.GetContainer() + " " + p.GetInstanceId() + " " + map[bool]string{true: "true", false: "false"}[p.GetLoopbackOnly()]; s != want[i] {
			t.Errorf("%d: got %q, want %q", i, s, want[i])
		}
	}
	if len(got[4].GetAddresses()) != 2 || !got[5].GetPublished() {
		t.Errorf("published %+v %+v", got[4], got[5])
	}
}
