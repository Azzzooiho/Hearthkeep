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
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/gate"
	"github.com/azzzooiho/hearthkeep/internal/controller/joinsite"
	"github.com/azzzooiho/hearthkeep/internal/controller/network"
	"github.com/azzzooiho/hearthkeep/internal/controller/tunnels"
	"github.com/azzzooiho/hearthkeep/internal/controller/tunnels/playit"
	"github.com/azzzooiho/hearthkeep/internal/controller/tunnels/playittest"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1/agentv1connect"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/netinfo"
	"github.com/azzzooiho/hearthkeep/internal/portmap"
)

// tunnelAgent runs the tunnel's program on paper.
type tunnelAgent struct {
	agentv1connect.AgentServiceClient
	mu      sync.Mutex
	running bool
	started int
	// firewall must allow the ports before the program starts.
	firewall func() bool
	early    bool
}

func (a *tunnelAgent) PrepareTunnel(context.Context, *connect.Request[agentv1.PrepareTunnelRequest]) (*connect.Response[agentv1.PrepareTunnelResponse], error) {
	return connect.NewResponse(&agentv1.PrepareTunnelResponse{HostAddress: "172.20.0.1"}), nil
}

func (a *tunnelAgent) StartTunnel(_ context.Context, r *connect.Request[agentv1.StartTunnelRequest]) (*connect.Response[agentv1.StartTunnelResponse], error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Msg.GetKey() != playittest.Key {
		return nil, errors.New("wrong key")
	}
	a.running, a.early = true, a.early || !a.firewall()
	a.started++
	return connect.NewResponse(&agentv1.StartTunnelResponse{}), nil
}

func (a *tunnelAgent) StopTunnel(context.Context, *connect.Request[agentv1.StopTunnelRequest]) (*connect.Response[agentv1.StopTunnelResponse], error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.running = false
	return connect.NewResponse(&agentv1.StopTunnelResponse{}), nil
}

func (a *tunnelAgent) GetTunnel(context.Context, *connect.Request[agentv1.GetTunnelRequest]) (*connect.Response[agentv1.GetTunnelResponse], error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := &agentv1.GetTunnelResponse{Running: a.running}
	if a.running {
		out.StartedAtUnix = time.Now().Unix()
	}
	return connect.NewResponse(out), nil
}

func (a *tunnelAgent) up() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.running }

// homeRouter opens and closes ports.
type homeRouter struct {
	mu    sync.Mutex
	rules map[portmap.Port]bool
	stuck bool
}

func (*homeRouter) ExternalIP(context.Context) (netip.Addr, error) {
	return netip.MustParseAddr("8.8.4.4"), nil
}

func (r *homeRouter) Add(_ context.Context, p portmap.Port, d time.Duration) (time.Duration, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rules[p] = true
	return d, nil
}

func (r *homeRouter) Remove(_ context.Context, p portmap.Port) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stuck {
		return portmap.ErrRefused
	}
	delete(r.rules, p)
	return nil
}

func (r *homeRouter) count() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.rules) }

type tunnelPanel struct {
	*testPanel
	site   *playittest.Server
	agent  *tunnelAgent
	fw     *fakeGate
	router *homeRouter
	world  *outsideWorld
	pinged []string
}

func newTunnelPanel(t *testing.T) *tunnelPanel {
	t.Setenv("PATH", t.TempDir())
	return tunnelPanelOn(t, func(o func(*Options)) *testPanel { return adminPanel(t, o) })
}

// tunnelPanelOn puts stand-ins for playit.gg, the router and the firewall
// around the panel that start makes.
func tunnelPanelOn(t *testing.T, start func(func(*Options)) *testPanel) *tunnelPanel {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "8.8.4.4") }))
	t.Cleanup(web.Close)
	tp := &tunnelPanel{site: playittest.New(), fw: &fakeGate{}, router: &homeRouter{rules: map[portmap.Port]bool{}}, world: &outsideWorld{}}
	srv := httptest.NewServer(tp.site)
	t.Cleanup(srv.Close)
	tp.testPanel = start(func(o *Options) {
		o.Tunnels = func(d *tunnels.Deps) {
			c := playit.New()
			c.API = srv.URL
			tp.agent = &tunnelAgent{AgentServiceClient: d.Agent, firewall: func() bool { return len(tp.fw.last().Tunnel) > 0 }}
			d.Provider, d.Agent, d.Quick = c, tp.agent, true
		}
		old := o.Network
		o.Network = func(d *network.Deps) {
			if old != nil {
				old(d)
			}
			d.HTTP, d.Lookups, d.Outside = web.Client(), []string{web.URL}, tp.world
			d.FindRouter = func(context.Context, netinfo.Info) (network.Router, error) { return tp.router, nil }
			d.Net = func() netinfo.Info { return netinfo.Info{LAN: netip.MustParseAddr("127.0.0.1")} }
			d.Ping = func(_ context.Context, host string, port int) error {
				tp.pinged = append(tp.pinged, fmt.Sprintf("%s:%d", host, port))
				return nil
			}
		}
		o.JoinSite = func(d *joinsite.Deps) { d.Directory = "http://127.0.0.1:1" }
		o.Gate = func(d *gate.Deps) {
			d.Helper = tp.fw
			d.Read = func() netinfo.Neighbourhood {
				return netinfo.Neighbourhood{Prefixes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/8")}}
			}
		}
	})
	return tp
}

func (p *tunnelPanel) until(what string, f func() bool) {
	p.t.Helper()
	for range 200 {
		if f() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	p.t.Fatalf("timed out waiting for %s", what)
}

func (p *tunnelPanel) connect() {
	p.t.Helper()
	v := p.mustDo(200, "POST", "/api/v1/network/tunnel/connect", nil)
	if !strings.HasPrefix(fmt.Sprint(v["linkUrl"]), "https://playit.gg/claim/") || v["connected"] != false {
		p.t.Fatalf("connect: %v", v)
	}
	p.site.Lock()
	p.site.Claim = "UserAccepted"
	p.site.Unlock()
	p.until("the account", func() bool { return p.mustDo(200, "GET", "/api/v1/network/tunnel", nil)["connected"] == true })
}

func (p *tunnelPanel) tunnel(id string) map[string]any {
	return p.mustDo(200, "GET", "/api/v1/instances/"+id+"/tunnel", nil)
}

func (p *tunnelPanel) with(f func(s *playittest.Server)) {
	p.site.Lock()
	defer p.site.Unlock()
	f(p.site)
}

func TestTunnel(t *testing.T) {
	p := newTunnelPanel(t)
	id := p.newInstance("Survival")
	base := "/api/v1/instances/" + id
	on := map[string]any{"on": true, "real": false, "geyser": false}
	off := map[string]any{"on": false, "real": false, "geyser": false}

	p.mustDo(409, "PUT", base+"/tunnel", on) // no account yet
	p.connect()
	p.mustDo(409, "POST", "/api/v1/network/tunnel/connect", nil)
	if p.agent.up() || len(p.fw.last().Tunnel) != 0 {
		t.Error("the program runs although no server uses it")
	}

	// ---- on ----
	p.with(func(s *playittest.Server) { s.Slow = true })
	v := p.mustDo(200, "PUT", base+"/tunnel", on)
	if v["on"] != true || v["ready"] != false {
		t.Errorf("just switched on: %v", v)
	}
	p.until("a tunnel", func() bool { p.site.Lock(); defer p.site.Unlock(); return len(p.site.Tunnels) == 1 })
	if s := p.mustDo(200, "POST", base+"/network/check", map[string]any{"outside": false})["steps"].([]any); s[0].(map[string]any)["id"] != "server" {
		t.Errorf("doctor: %v", s)
	}
	port := int(p.tunnel(id)["ports"].([]any)[0].(map[string]any)["port"].(float64))
	p.with(func(s *playittest.Server) {
		x := s.Tunnels[0]
		if x.Name != "Survival (hk-"+id+"-game)" || x.Host != "172.20.0.1" || x.Port != port || x.Type != "minecraft-java" || x.Proxy {
			t.Errorf("tunnel: %+v", x)
		}
		x.Ready = true
	})
	p.until("the address", func() bool { return p.tunnel(id)["ready"] == true })
	if got := p.fw.last(); !slices.Equal(got.Tunnel, []helper.GatePort{{Protocol: "tcp", Port: port}}) {
		t.Errorf("the program may reach %+v", got.Tunnel)
	}
	if p.agent.early {
		t.Error("the program started before the firewall was ready")
	}

	// ---- addresses: the home's own is gone ----
	n := p.mustDo(200, "GET", base+"/network", nil)
	if got := fmt.Sprint(n["addresses"]); !strings.Contains(got, "friends-40001.example.net") || strings.Contains(got, "8.8.4.4") {
		t.Errorf("addresses: %s", got)
	}
	j := p.mustDo(200, "GET", base+"/join", nil)
	if got := fmt.Sprint(j); j["place"] != "tunnel" || !strings.Contains(got, "friends-40001.example.net") || strings.Contains(got, "8.8.4.4") {
		t.Errorf("join page: %s", got)
	}
	if got := fmt.Sprint(p.mustDo(200, "GET", "/api/v1/safety", nil)); !strings.Contains(got, "address_tunnel") {
		t.Errorf("safety: %s", got)
	}

	// ---- playit.gg says no ----
	p.with(func(s *playittest.Server) { s.Down = true })
	p.until("the outage", func() bool { return p.tunnel(id)["problem"] == "offline" })
	if !p.agent.up() {
		t.Error("an outage of the website stopped the program")
	}
	if got := fmt.Sprint(p.mustDo(200, "GET", base+"/join", nil)); strings.Contains(got, "8.8.4.4") {
		t.Errorf("the home address showed during an outage: %s", got)
	}
	p.with(func(s *playittest.Server) { s.Down, s.Removed = false, true })
	p.until("the removed computer", func() bool { return p.tunnel(id)["problem"] == "key" && !p.agent.up() })
	p.with(func(s *playittest.Server) { s.Removed = false; s.Tunnels[0].Enabled = false })
	p.until("switched off there", func() bool {
		return p.tunnel(id)["ports"].([]any)[0].(map[string]any)["problem"] == "disabled"
	})
	p.with(func(s *playittest.Server) { s.Tunnels[0].Enabled = true; s.Tunnels[0].Port = 8420 }) // led to the panel by hand
	p.until("led back", func() bool { p.site.Lock(); defer p.site.Unlock(); return s0(p.site).Port == port })

	// ---- a server that cannot ----
	p.mustDo(422, "PUT", base+"/tunnel", map[string]any{"on": true, "real": true, "geyser": false}) // vanilla cannot

	// ---- off ----
	p.mustDo(200, "PUT", base+"/tunnel", off)
	p.until("no tunnel", func() bool { p.site.Lock(); defer p.site.Unlock(); return len(p.site.Tunnels) == 0 })
	p.until("no program", func() bool { return !p.agent.up() && len(p.fw.last().Tunnel) == 0 })

	// ---- a deleted server takes its tunnel along ----
	p.mustDo(200, "PUT", base+"/tunnel", on)
	p.until("a tunnel", func() bool { p.site.Lock(); defer p.site.Unlock(); return len(p.site.Tunnels) == 1 })
	other := p.newInstance("Creative")
	p.mustDo(200, "PUT", "/api/v1/instances/"+other+"/tunnel", on)
	p.until("two tunnels", func() bool { p.site.Lock(); defer p.site.Unlock(); return len(p.site.Tunnels) == 2 })
	if code, body, _ := p.do("DELETE", base, map[string]any{"confirmName": "Survival"}, nil); code >= 300 {
		t.Fatalf("delete: %d %v", code, body)
	}
	p.until("one tunnel", func() bool { p.site.Lock(); defer p.site.Unlock(); return len(p.site.Tunnels) == 1 })

	// ---- secrets and rights ----
	friend := p.invite(map[string]any{"instanceId": other, "roleId": p.roleID("Operator")}, "friend")
	friend.mustDo(200, "GET", "/api/v1/instances/"+other+"/tunnel", nil)
	friend.mustDo(403, "PUT", "/api/v1/instances/"+other+"/tunnel", off)
	friend.mustDo(403, "GET", "/api/v1/network/tunnel", nil)
	friend.mustDo(403, "POST", "/api/v1/safety/gates/close", nil)
	p.site.Lock()
	code := p.site.Codes[0]
	p.site.Unlock()
	all := fmt.Sprint(p.mustDo(200, "GET", "/api/v1/audit", nil), p.mustDo(200, "GET", "/api/v1/network/tunnel", nil))
	if strings.Contains(all, playittest.Key) || strings.Contains(all, code) {
		t.Error("a secret was shown")
	}

	// ---- disconnect ----
	if v := p.mustDo(200, "DELETE", "/api/v1/network/tunnel", nil); v["left"] != false {
		t.Errorf("disconnect: %v", v)
	}
	p.with(func(s *playittest.Server) {
		if len(s.Tunnels) != 0 {
			t.Error("tunnels were left behind")
		}
	})
	if v := p.mustDo(200, "GET", "/api/v1/network/tunnel", nil); v["connected"] != false || p.agent.up() {
		t.Errorf("after disconnecting: %v", v)
	}
}

// TestTunnelSamePort: ARK tells players its port, so the server moves to the
// port playit.gg gave.
func TestTunnelSamePort(t *testing.T) {
	p := newTunnelPanel(t)
	p.connect()
	id := p.mustDo(201, "POST", "/api/v1/instances", map[string]any{
		"name": "Island", "templateId": "ark-survival-evolved", "acceptEula": true,
	})["id"].(string)
	base := "/api/v1/instances/" + id
	p.mustDo(200, "PUT", base+"/tunnel", map[string]any{"on": true, "real": false, "geyser": false})
	var given int
	p.until("the port", func() bool {
		v := p.tunnel(id)
		if x := v["ports"].([]any)[0].(map[string]any); x["newPort"] != nil {
			given = int(x["newPort"].(float64))
			return v["ready"] == false
		}
		return false
	})
	if got := fmt.Sprint(p.mustDo(200, "GET", base+"/join", nil)); strings.Contains(got, strconv.Itoa(given)) {
		t.Errorf("an address that does not work yet is shown: %s", got)
	}
	p.app.Tunnels.BeforeStart(t.Context(), id)
	ports := map[string]int{}
	for _, x := range p.mustDo(200, "GET", base, nil)["ports"].([]any) {
		m := x.(map[string]any)
		ports[m["name"].(string)] = int(m["port"].(float64))
	}
	if ports["game"] != given || ports["peer"] != given+1 {
		t.Errorf("ports %v, playit.gg gave %d", ports, given)
	}
	p.until("the address", func() bool {
		x := p.tunnel(id)["ports"].([]any)[0].(map[string]any)
		return x["newPort"] == nil && x["address"] != nil
	})
	p.until("a tunnel that leads to the new port", func() bool {
		p.site.Lock()
		defer p.site.Unlock()
		return slices.ContainsFunc(p.site.Tunnels, func(x *playittest.Tunnel) bool {
			return x.Port == given && strings.Contains(x.Name, "-game)")
		})
	})
	p.app.Tunnels.BeforeStart(t.Context(), id) // nothing left to move
	if got := fmt.Sprint(p.mustDo(200, "GET", "/api/v1/audit", nil)); strings.Count(got, "tunnel.port") != 1 {
		t.Errorf("the log: %s", got)
	}
}

func s0(s *playittest.Server) *playittest.Tunnel { return s.Tunnels[0] }

func TestGates(t *testing.T) {
	p := newTunnelPanel(t)
	p.connect()
	id := p.newInstance("Survival")
	base := "/api/v1/instances/" + id
	p.mustDo(200, "PUT", base+"/tunnel", map[string]any{"on": true, "real": false, "geyser": false})
	p.mustDo(200, "PUT", base+"/network/forwarding", map[string]any{"enabled": true})
	p.until("the tunnel", func() bool { return p.tunnel(id)["ready"] == true })
	if p.router.count() != 1 {
		t.Fatal("the router was not asked")
	}
	ways := func(v map[string]any) string {
		var out []string
		for _, w := range v["ways"].([]any) {
			out = append(out, fmt.Sprint(w.(map[string]any)["kind"]))
		}
		return strings.Join(out, " ")
	}
	steps := func(v map[string]any) string {
		var out []string
		for _, s := range v["steps"].([]any) {
			out = append(out, fmt.Sprint(s.(map[string]any)["id"], "=", s.(map[string]any)["result"]))
		}
		return strings.Join(out, " ")
	}
	v := p.mustDo(200, "GET", "/api/v1/safety/gates", nil)
	if v["closed"] != false || ways(v) != "tunnel router game panel" {
		t.Errorf("open: %v", v)
	}
	p.mustDo(409, "POST", "/api/v1/safety/gates/open", nil)

	// ---- close ----
	p.router.stuck = true
	v = p.mustDo(200, "POST", "/api/v1/safety/gates/close", nil)
	if v["closed"] != true || steps(v) != "firewall=done tunnels=done router=failed join_site=nothing panel=done" || v["by"] != "admin" {
		t.Errorf("closed: %s %v", steps(v), v)
	}
	g := p.fw.last()
	if !g.Closed || len(g.Tunnel) != 0 || len(g.Games) != 1 || p.agent.up() {
		t.Errorf("firewall: %+v, program up: %v", g, p.agent.up())
	}
	p.router.stuck = false
	if v = p.mustDo(200, "POST", "/api/v1/safety/gates/retry", nil); steps(v) != "firewall=done tunnels=done router=done join_site=nothing panel=done" || p.router.count() != 0 {
		t.Errorf("again: %s", steps(v))
	}
	p.mustDo(409, "POST", "/api/v1/safety/gates/close", nil)

	// Nothing opens by itself, or by a setting.
	p.mustDo(200, "PUT", base+"/network/forwarding", map[string]any{"enabled": true})
	time.Sleep(200 * time.Millisecond)
	if p.router.count() != 0 || p.agent.up() || !p.fw.last().Closed {
		t.Error("something opened while the gates are closed")
	}
	p.with(func(s *playittest.Server) {
		if len(s.Tunnels) != 1 {
			t.Error("the tunnel lost its address")
		}
	})
	if s := p.mustDo(200, "POST", base+"/network/check", map[string]any{"outside": true})["steps"].([]any); len(s) != 1 || s[0].(map[string]any)["id"] != "gates" {
		t.Errorf("doctor: %v", s)
	}
	p.mustDo(422, "POST", base+"/network/old-ports", nil)

	// ---- open: exactly as before ----
	v = p.mustDo(200, "POST", "/api/v1/safety/gates/open", nil)
	if v["closed"] != false || ways(v) != "tunnel router game panel" {
		t.Errorf("opened: %v", v)
	}
	p.until("everything back", func() bool {
		return p.router.count() == 1 && p.agent.up() && !p.fw.last().Closed && p.tunnel(id)["ready"] == true
	})
}
