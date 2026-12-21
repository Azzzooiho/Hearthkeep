// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseListeners(t *testing.T) {
	const tables = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:63DD 00000000:0000 0A 00000000:00000000 00:00000000 00000000   999        0 1 1 0 100 0 0 10 0
   1: 0200A8C0:9C40 08080808:01BB 01 00000000:00000000 00:00000000 00000000   999        0 2 1 0 100 0 0 10 0
  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:63DD 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000   999        0 3 1 0 100 0 0 10 0
   1: 0000000000000000FFFF00000100007F:1F90 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000   999        0 4 1 0 100 0 0 10 0
   sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops
  10: 00000000:4ABC 00000000:0000 07 00000000:00000000 00:00000000 00000000   999        0 5 2 0 0
`
	got := []string{}
	for _, l := range parseListeners([]byte(tables)) {
		got = append(got, fmt.Sprintf("%s %d %v", strings.TrimPrefix(l.GetProtocol().String(), "PROTOCOL_"), l.GetPort(), l.GetLoopbackOnly()))
	}
	if want := "TCP 25565 false, TCP 8080 true, UDP 19132 false"; strings.Join(got, ", ") != want {
		t.Fatalf("got %v", got)
	}
	if parseListeners([]byte("cat: not found")) != nil {
		t.Fatal("no tables should be nil")
	}
	if ls := parseListeners([]byte(strings.SplitAfter(tables, "\n")[0])); ls == nil || len(ls) != 0 {
		t.Fatal("an empty table is an answer")
	}
}
