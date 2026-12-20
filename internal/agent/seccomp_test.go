// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"encoding/json"
	"testing"
)

func TestSteamCMDSeccompProfile(t *testing.T) {
	var p struct {
		DefaultAction string `json:"defaultAction"`
		Syscalls      []struct {
			Names  []string          `json:"names"`
			Action string            `json:"action"`
			Args   []json.RawMessage `json:"args"`
		} `json:"syscalls"`
	}
	if err := json.Unmarshal([]byte(steamcmdSeccomp), &p); err != nil {
		t.Fatal(err)
	}
	// Everything not listed is still refused.
	if p.DefaultAction != "SCMP_ACT_ERRNO" {
		t.Fatalf("default action %q", p.DefaultAction)
	}
	var socketcall bool
	for _, s := range p.Syscalls {
		for _, n := range s.Names {
			if n == "socketcall" && s.Action == "SCMP_ACT_ALLOW" && len(s.Args) == 0 {
				socketcall = true
			}
		}
	}
	if !socketcall {
		t.Fatal("socketcall is not allowed")
	}
	if len(p.Syscalls) < 50 {
		t.Fatalf("only %d rules: not Docker's default profile", len(p.Syscalls))
	}
}
