// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/helper"
)

// fakeMemoryHelper stands in for the root helper.
type fakeMemoryHelper struct {
	state helper.MemoryState
	err   error
	asked []bool
}

func (f *fakeMemoryHelper) Memory(context.Context) (helper.MemoryState, error) { return f.state, f.err }

func (f *fakeMemoryHelper) SetMemory(_ context.Context, on bool) (helper.MemoryState, error) {
	f.asked = append(f.asked, on)
	return f.state, f.err
}

func TestMachineMemory(t *testing.T) {
	h := &fakeMemoryHelper{}
	p := adminPanel(t, func(o *Options) { o.MemoryHelper = h })
	const path = "/api/v1/system/compressed-memory"
	b := p.mustDo(200, "GET", path, nil)
	if b["reason"] == "lxc" {
		t.Skip("this machine is a container")
	}
	if b["canChange"] != true || len(b["running"].([]any)) != 0 {
		t.Fatalf("%v", b)
	}
	p.mustDo(200, "PUT", path, map[string]any{"on": true})
	if len(h.asked) != 1 || !h.asked[0] {
		t.Fatalf("asked %v", h.asked)
	}
	p.mustDo(422, "PUT", path, map[string]any{"on": true, "size": 1})
	h.state = helper.MemoryState{On: true}
	if b := p.mustDo(200, "GET", path, nil); b["canChange"] != false || b["reason"] != "other" {
		t.Fatalf("%v", b)
	}
	h.err = fmt.Errorf("%w: no socket", helper.ErrUnavailable)
	if b := p.mustDo(503, "PUT", path, map[string]any{"on": true}); !strings.Contains(fmt.Sprint(b["detail"]), "helper service is not running") {
		t.Fatalf("%v", b)
	}
	f := p.invite(map[string]any{"roleId": p.roleID("Manager")}, "friend")
	f.mustDo(403, "GET", path, nil)
	f.mustDo(403, "PUT", path, map[string]any{"on": true})
	if len(h.asked) != 2 {
		t.Fatalf("asked %v", h.asked)
	}
}
