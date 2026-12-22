// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/tailscale/tailscaletest"
)

// fakeTailscaleHelper stands in for the root helper.
type fakeTailscaleHelper struct {
	state   helper.TailscaleState
	err     error
	actions []string
}

func (f *fakeTailscaleHelper) TailscaleInstall(context.Context) (helper.TailscaleState, error) {
	return f.state, f.err
}

func (f *fakeTailscaleHelper) Tailscale(_ context.Context, action string) (helper.TailscaleState, error) {
	f.actions = append(f.actions, action)
	return f.state, f.err
}

func TestRemoteAccess(t *testing.T) {
	ts, h := tailscaletest.New(t), &fakeTailscaleHelper{}
	p := adminPanel(t, func(o *Options) { o.Tailscale, o.TailscaleHelper = ts.Client, h })
	get := func() map[string]any { return p.mustDo(200, "GET", "/api/v1/system/remote", nil) }
	if b := get(); b["state"] != "missing" || b["canChange"] != true {
		t.Fatalf("%v", b)
	}
	h.state.Installing = true
	if b := p.mustDo(200, "POST", "/api/v1/system/remote/install", nil); b["state"] != "installing" {
		t.Fatalf("%v", b)
	}
	h.state.Installing = false
	ts.Install(t)
	ts.Set(tailscaletest.Waiting)
	if b := p.mustDo(200, "POST", "/api/v1/system/remote/sign-in", nil); b["state"] != "signed-out" || b["signInUrl"] != "https://login.tailscale.com/a/123abc" {
		t.Fatalf("%v", b)
	}
	ts.Set(tailscaletest.Connected)
	b := get()
	if b["state"] != "connected" || b["address"] != "100.101.102.103" || b["name"] != "games.tail1234.ts.net" || b["keyExpiry"] == nil {
		t.Fatalf("%v", b)
	}
	ts.Set(tailscaletest.Paused)
	if b := get(); b["state"] != "paused" || len(b["problems"].([]any)) != 0 {
		t.Fatalf("%v", b)
	}
	p.mustDo(422, "POST", "/api/v1/system/remote/up", nil)
	h.err = fmt.Errorf("%w: no socket", helper.ErrUnavailable)
	if b := p.mustDo(503, "POST", "/api/v1/system/remote/pause", nil); !strings.Contains(fmt.Sprint(b["detail"]), "helper service is not running") {
		t.Fatalf("%v", b)
	}
	if b := get(); b["canChange"] != false {
		t.Fatalf("%v", b)
	}
	f := p.invite(map[string]any{"roleId": p.roleID("Manager")}, "friend")
	f.mustDo(403, "GET", "/api/v1/system/remote", nil)
	f.mustDo(403, "POST", "/api/v1/system/remote/pause", nil)
}
