// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/network"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/netinfo"
)

type openFirewall struct{ asked []helper.FirewallRequest }

func (f *openFirewall) Firewall(_ context.Context, r helper.FirewallRequest) (helper.FirewallResult, error) {
	f.asked = append(f.asked, r)
	return helper.FirewallResult{State: helper.PortBlocked, CanOpen: true}, nil
}

func TestNetworkAPI(t *testing.T) {
	const token = "a7c4d0ad-114e-40ef-ba1d-d217904a50f2"
	mux := http.NewServeMux()
	mux.HandleFunc("/ip", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "8.8.4.4") })
	mux.HandleFunc("/duck", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") == token {
			_, _ = fmt.Fprint(w, "OK")
			return
		}
		_, _ = fmt.Fprint(w, "KO")
	})
	web := httptest.NewServer(mux)
	defer web.Close()
	fw := &openFirewall{}
	p := adminPanel(t, func(o *Options) {
		old := o.Network
		o.Network = func(d *network.Deps) {
			old(d)
			d.HTTP, d.Lookups, d.DuckDNS, d.Firewall = web.Client(), []string{web.URL + "/ip"}, web.URL+"/duck", fw
			d.Net = func() netinfo.Info {
				return netinfo.Info{LAN: netip.MustParseAddr("192.168.1.20"), Tailscale: netip.MustParseAddr("100.101.1.2")}
			}
		}
	})
	id := p.newInstance("Survival")
	base := "/api/v1/instances/" + id + "/network"

	// ---- addresses ----
	v := p.mustDo(200, "GET", base, nil)
	port := int(v["ports"].([]any)[0].(map[string]any)["port"].(float64))
	got := fmt.Sprint(v["addresses"])
	for _, want := range []string{"192.168.1.20", "8.8.4.4", "100.101.1.2"} {
		if !strings.Contains(got, fmt.Sprintf("%s:%d", want, port)) {
			t.Errorf("addresses %s: no %s:%d", got, want, port)
		}
	}
	if v["forwardTo"] != "192.168.1.20" || v["ports"].([]any)[0].(map[string]any)["standard"] != float64(25565) {
		t.Errorf("network: %v", v)
	}
	prev := p.mustDo(200, "GET", "/api/v1/templates/minecraft-java/defaults", nil)
	if len(prev["ports"].([]any)) != 2 {
		t.Errorf("preview: %v", prev)
	}
	p.mustDo(404, "GET", "/api/v1/templates/nope/defaults", nil)

	// ---- the doctor stops at the first problem ----
	steps := p.mustDo(200, "POST", base+"/check", map[string]any{"outside": false})["steps"].([]any)
	first, second := steps[0].(map[string]any), steps[1].(map[string]any)
	if first["status"] != "fail" || first["action"] != "start" || second["status"] != "skipped" {
		t.Errorf("steps: %v", steps)
	}

	// ---- forwarding and firewall ----
	v = p.mustDo(200, "PUT", base+"/forwarding", map[string]any{"enabled": true})
	if f := v["forwarding"].(map[string]any); f["enabled"] != true || f["state"] == "ok" {
		t.Errorf("forwarding without a router: %v", f)
	}
	p.mustDo(204, "POST", base+"/firewall", nil)
	for _, r := range fw.asked {
		if r.Port != port {
			t.Errorf("asked to open %d, only %d is public", r.Port, port)
		}
	}
	if len(fw.asked) == 0 {
		t.Error("the firewall was not asked")
	}

	// ---- DuckDNS ----
	duck := "/api/v1/network/duckdns"
	p.mustDo(422, "PUT", duck, map[string]any{"name": "my home", "token": token})
	d := p.mustDo(200, "PUT", duck, map[string]any{"name": "Myhome.duckdns.org", "token": strings.Replace(token, "a", "b", 1)})["duckdns"].(map[string]any)
	if d["error"] == nil {
		t.Errorf("wrong token accepted: %v", d)
	}
	all := p.mustDo(200, "PUT", duck, map[string]any{"name": "myhome", "token": token})
	d = all["duckdns"].(map[string]any)
	if d["error"] != nil || d["name"] != "myhome" || d["ip"] != "8.8.4.4" || d["hasToken"] != true {
		t.Errorf("duckdns: %v", d)
	}
	all = p.mustDo(200, "POST", duck+"/update", nil)
	if strings.Contains(fmt.Sprint(all, p.mustDo(200, "GET", "/api/v1/audit", nil)), token) {
		t.Error("the token was shown")
	}
	if got := fmt.Sprint(p.mustDo(200, "GET", base, nil)["addresses"]); !strings.Contains(got, fmt.Sprintf("myhome.duckdns.org:%d", port)) {
		t.Errorf("addresses: %s", got)
	}
	d = p.mustDo(200, "PUT", duck, map[string]any{"name": ""})["duckdns"].(map[string]any)
	if d["hasToken"] != false {
		t.Errorf("turned off: %v", d)
	}
	if v := p.mustDo(200, "PUT", "/api/v1/network", map[string]any{"publicLookup": false}); v["publicLookup"] != false || v["publicIp"] != nil {
		t.Errorf("lookup off: %v", v)
	}
	if got := fmt.Sprint(p.mustDo(200, "GET", base, nil)["addresses"]); strings.Contains(got, "8.8.4.4") {
		t.Errorf("address looked up although turned off: %s", got)
	}

	// ---- who may do what ----
	friend := p.invite(map[string]any{"instanceId": id, "roleId": p.roleID("Viewer")}, "friend")
	friend.mustDo(200, "GET", base, nil)
	friend.mustDo(403, "POST", base+"/check", map[string]any{"outside": false})
	friend.mustDo(403, "PUT", base+"/forwarding", map[string]any{"enabled": false})
	friend.mustDo(403, "POST", base+"/firewall", nil)
	friend.mustDo(403, "GET", "/api/v1/templates/minecraft-java/defaults", nil)
	friend.mustDo(403, "GET", "/api/v1/network", nil)
	friend.mustDo(403, "PUT", "/api/v1/network", map[string]any{"publicLookup": true})
	friend.mustDo(403, "PUT", duck, map[string]any{"name": ""})
	friend.mustDo(403, "POST", duck+"/update", nil)
}
