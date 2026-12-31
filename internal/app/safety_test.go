// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/gate"
	"github.com/azzzooiho/hearthkeep/internal/controller/network"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/netinfo"
)

// fakeGate is a firewall that does what it is told.
type fakeGate struct {
	mu  sync.Mutex
	set []helper.GateRequest
}

func (g *fakeGate) Gate(_ context.Context, r helper.GateRequest) (helper.GateState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.Action == helper.GateSet {
		g.set = append(g.set, r)
	}
	return helper.GateState{Active: true}, nil
}

func (g *fakeGate) last() helper.GateRequest {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.set[len(g.set)-1]
}

// outsideWorld answers which ports it can reach.
type outsideWorld struct{ open []int }

func (o outsideWorld) Reachable(_ context.Context, ip netip.Addr, port int, protocol, _ string) (bool, error) {
	if ip.String() != "8.8.4.4" || protocol != "tcp" {
		return false, errors.New("wrong question")
	}
	return slices.Contains(o.open, port), nil
}

func TestSafetyCheck(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no apt: tests do not ask Debian
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "8.8.4.4") }))
	defer web.Close()
	fw := &fakeGate{}
	world := &outsideWorld{open: []int{8420}}
	p := adminPanel(t, func(o *Options) {
		old := o.Network
		o.Network = func(d *network.Deps) {
			old(d)
			d.HTTP, d.Lookups, d.Outside = web.Client(), []string{web.URL}, world
		}
		o.Gate = func(d *gate.Deps) {
			d.Helper = fw
			d.Read = func() netinfo.Neighbourhood {
				// A rented server starts open.
				return netinfo.Neighbourhood{Prefixes: []netip.Prefix{netip.MustParsePrefix("192.168.1.20/24"), netip.MustParsePrefix("8.8.4.4/24")}}
			}
		}
	})
	id := p.newInstance("Survival")

	report := func(v map[string]any) func(id string) string {
		return func(id string) string {
			for _, x := range v["checks"].([]any) {
				c := x.(map[string]any)
				if c["id"] == id {
					out := []string{fmt.Sprint(c["status"], " ", c["code"])}
					for _, i := range c["items"].([]any) {
						out = append(out, fmt.Sprint(i.(map[string]any)["code"]))
					}
					return strings.Join(out, " ")
				}
			}
			return "missing"
		}
	}
	first := p.mustDo(200, "GET", "/api/v1/safety", nil)
	c := report(first)
	if first["status"] != "bad" || first["lookedAt"] != nil || c("panel") != "bad internet panel_plain" || c("router") != "unknown not_looked" || c("fence") != "ok closed" || c("minecraft") != "warn asked mc_everyone" {
		t.Errorf("first look: %v", first)
	}

	// ---- the thorough look ----
	v := p.mustDo(200, "POST", "/api/v1/safety/check", map[string]any{"outside": true})
	c = report(v)
	if v["lookedAt"] == nil || v["outsideAt"] == nil || c("panel") != "bad reachable panel_plain" || c("router") != "ok silent" || !strings.HasPrefix(c("updates"), "unknown asked machine_unsupported") {
		t.Errorf("thorough look: %v", v)
	}

	// ---- fix and undo ----
	p.mustDo(409, "POST", "/api/v1/safety/fix", map[string]any{"kind": "fence"})  // nothing to fix
	p.mustDo(409, "POST", "/api/v1/safety/fix", map[string]any{"kind": "panel"})  // has its own way
	p.mustDo(422, "POST", "/api/v1/safety/fix", map[string]any{"kind": "reboot"}) // no such thing
	v = p.mustDo(200, "POST", "/api/v1/safety/fix", map[string]any{"kind": "whitelist", "target": id})
	done := v["done"].([]any)
	if c := report(v); c("minecraft") != "ok asked mc_guarded" || len(done) != 1 || done[0].(map[string]any)["name"] != "Survival" || done[0].(map[string]any)["by"] != "admin" {
		t.Errorf("whitelist on: %v", v)
	}
	v = p.mustDo(200, "POST", "/api/v1/safety/undo/"+done[0].(map[string]any)["id"].(string), nil)
	if c := report(v); c("minecraft") != "warn asked mc_everyone" || len(v["done"].([]any)) != 0 {
		t.Errorf("whitelist undone: %v", v)
	}
	p.mustDo(409, "POST", "/api/v1/safety/undo/nope", nil)

	p.mustDo(200, "PUT", "/api/v1/safety/gate/fence", map[string]any{"on": false})
	if c := report(p.mustDo(200, "GET", "/api/v1/safety", nil)); c("fence") != "bad off" {
		t.Errorf("fence off: %s", c("fence"))
	}
	v = p.mustDo(200, "POST", "/api/v1/safety/fix", map[string]any{"kind": "fence"})
	if c := report(v); c("fence") != "ok closed" || !fw.last().Fence {
		t.Errorf("fence on again: %v %+v", c("fence"), fw.last())
	}
	p.mustDo(200, "PATCH", "/api/v1/instances/"+id, map[string]any{"homeAccess": true})
	v = p.mustDo(200, "POST", "/api/v1/safety/fix", map[string]any{"kind": "home", "target": id})
	if c := report(v); c("fence") != "ok closed" {
		t.Errorf("exception removed: %v", c("fence"))
	}

	// ---- closing the panel ----
	if g := p.mustDo(200, "POST", "/api/v1/safety/gate/close-panel", nil); g["trialUntil"] == nil || g["panelLocal"] != false || !fw.last().Trial {
		t.Errorf("try: %v", g)
	}
	if g := p.mustDo(200, "POST", "/api/v1/safety/gate/confirm", nil); g["panelLocal"] != true || fw.last().Trial || !fw.last().PanelLocal {
		t.Errorf("confirm: %v", g)
	}
	if c := report(p.mustDo(200, "GET", "/api/v1/safety", nil)); !strings.HasPrefix(c("panel"), "warn reachable_closed") {
		t.Errorf("closed after the test: %s", c("panel"))
	}
	world.open = nil
	if c := report(p.mustDo(200, "POST", "/api/v1/safety/check", map[string]any{"outside": true})); c("panel") != "ok closed" {
		t.Errorf("tested again: %s", c("panel"))
	}
	p.mustDo(200, "POST", "/api/v1/safety/gate/open-panel", nil)

	// ---- admins only ----
	friend := p.invite(map[string]any{"instanceId": id, "roleId": p.roleID("Manager")}, "friend")
	for _, x := range [][2]string{{"GET", "/safety"}, {"POST", "/safety/check"}, {"POST", "/safety/fix"}, {"POST", "/safety/undo/x"}, {"GET", "/safety/gate"}, {"POST", "/safety/gate/open-panel"}} {
		var body any
		if x[1] == "/safety/check" || x[1] == "/safety/fix" {
			if x[1] == "/safety/check" {
				body = map[string]any{"outside": false}
			} else {
				body = map[string]any{"kind": "fence"}
			}
		}
		friend.mustDo(403, x[0], "/api/v1"+x[1], body)
	}
	friend.mustDo(403, "PATCH", "/api/v1/instances/"+id, map[string]any{"homeAccess": true})
}
