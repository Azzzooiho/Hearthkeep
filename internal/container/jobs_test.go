// SPDX-License-Identifier: AGPL-3.0-or-later

package container

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/mount"

	"github.com/azzzooiho/hearthkeep/internal/helper"
)

func TestRunJobAnswers(t *testing.T) {
	ask := func(args ...string) jobReply {
		t.Helper()
		var out bytes.Buffer
		if err := RunJob(t.Context(), args, &out, slog.New(slog.DiscardHandler)); err != nil {
			t.Fatal(err)
		}
		var rep jobReply
		if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
			t.Fatalf("%v: %q", err, out.String())
		}
		return rep
	}
	for _, args := range [][]string{{}, {"reboot"}, {jobGate}, {jobGate, "no json"}} {
		if rep := ask(args...); rep.Error == "" {
			t.Errorf("%q was accepted: %+v", args, rep)
		}
	}
	// A network that is not a game server's is refused before anything runs.
	b, err := json.Marshal(gateJob{Request: helper.GateRequest{Action: helper.GateSet, GateRules: helper.GateRules{Fence: true, Bridges: []string{"eth0"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if rep := ask(jobGate, string(b)); !strings.Contains(rep.Refused, "eth0") {
		t.Errorf("reply = %+v", rep)
	}
}

func TestJobRights(t *testing.T) {
	g := (&Jobs{}).gate(jobGate, "{}")
	if len(g.caps) != 1 || g.caps[0] != "NET_ADMIN" || !g.keep || len(g.mounts) != 0 {
		t.Errorf("firewall job = %+v", g)
	}
	for _, m := range aptMounts() {
		if !m.ReadOnly || m.Type != mount.TypeBind {
			t.Errorf("%s can be changed", m.Target)
		}
	}
}
