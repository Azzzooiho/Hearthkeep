// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/network"
)

func TestCheckWentWell(t *testing.T) {
	const ok, fail, unsure, skipped = network.StepOK, network.StepFail, network.StepUnsure, network.StepSkipped
	for name, c := range map[string]struct {
		firewall, internet   string
		untestable           bool
		wantGood, wantProven bool
	}{
		"answered from the internet":      {firewall: ok, internet: ok, wantGood: true, wantProven: true},
		"answered, firewall unknown":      {firewall: unsure, internet: ok, wantGood: true, wantProven: true},
		"not allowed to ask the website":  {firewall: ok, internet: skipped},
		"website gave no answer":          {firewall: ok, internet: unsure},
		"not reachable":                   {firewall: ok, internet: fail},
		"stopped earlier":                 {firewall: fail, internet: skipped},
		"no website knows the game":       {firewall: ok, internet: skipped, untestable: true, wantGood: true},
		"no website, and a doubt earlier": {firewall: unsure, internet: skipped, untestable: true},
		"no website, and a problem":       {firewall: fail, internet: skipped, untestable: true},
	} {
		steps := []network.Step{{ID: "server", Status: ok}, {ID: "firewall", Status: c.firewall}, {ID: "internet", Status: c.internet}}
		if good, proven := checkWentWell(steps, c.untestable); good != c.wantGood || proven != c.wantProven {
			t.Errorf("%s: got %v %v", name, good, proven)
		}
	}
	if good, _ := checkWentWell(nil, true); good {
		t.Error("no steps is not a good check")
	}
}
