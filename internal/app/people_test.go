// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/network"
	"github.com/azzzooiho/hearthkeep/internal/controller/players"
	"github.com/azzzooiho/hearthkeep/internal/netinfo"
)

// fixedAddresses gives the panel's machine a home address.
func fixedAddresses(o *Options, lan netip.Addr) {
	old := o.Network
	o.Network = func(d *network.Deps) {
		old(d)
		d.Net = func() netinfo.Info { return netinfo.Info{LAN: lan} }
	}
}

func TestPeopleAPI(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/name/notch") {
			_, _ = w.Write([]byte(`{"id":"069a79f444e94726a5befca90e38aaf5","name":"Notch"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer site.Close()
	p := adminPanel(t, func(o *Options) {
		o.Accounts = &players.Lookup{Java: site.URL, Xbox: site.URL, HTTP: site.Client()}
	})
	id := p.newInstance("Survival")
	base := "/api/v1/instances/" + id

	c := p.mustDo(200, "GET", base+"/people/lookup?edition=java&name=notch", nil)
	if c["status"] != "found" || c["name"] != "Notch" {
		t.Errorf("lookup: %v", c)
	}
	if c := p.mustDo(200, "GET", base+"/people/lookup?edition=java&name=ntoch", nil); c["status"] != "unknown" {
		t.Errorf("typo: %v", c)
	}
	p.mustDo(200, "POST", base+"/people/action", map[string]any{"action": "allow", "name": "notch", "edition": "java"})
	v := p.mustDo(200, "GET", base+"/people", nil)
	if l := v["players"].([]any); len(l) != 1 || l[0].(map[string]any)["allowed"] != true || v["allowlistOn"] != false {
		t.Errorf("people: %v", v)
	}
	e := p.mustDo(422, "POST", base+"/people/action", map[string]any{"action": "allow", "name": "ntoch"})
	if d := fmt.Sprint(e["detail"]); !strings.HasPrefix(d, "There is no Minecraft Java account") {
		t.Errorf("message: %s", d)
	}
	p.mustDo(422, "POST", base+"/people/action", map[string]any{"action": "stop", "name": "notch"})
	p.mustDo(409, "POST", base+"/people/action", map[string]any{"action": "kick", "name": "notch"})

	// ---- letting Bedrock players in ----
	b := p.mustDo(200, "GET", base+"/bridge", nil)
	if b["supported"] != false || b["enabled"] != false {
		t.Errorf("bridge on a server that is not installed: %v", b)
	}
	p.mustDo(422, "PUT", base+"/bridge", map[string]any{"enabled": true})

	// ---- who may do what ----
	viewer := p.invite(map[string]any{"instanceId": id, "roleId": p.roleID("Viewer")}, "viewer")
	viewer.mustDo(200, "GET", base+"/people", nil)
	viewer.mustDo(200, "GET", base+"/join", nil)
	viewer.mustDo(403, "POST", base+"/people/action", map[string]any{"action": "allow", "name": "notch"})
	viewer.mustDo(403, "GET", base+"/people/lookup?edition=java&name=notch", nil)
	viewer.mustDo(403, "PUT", base+"/bridge", map[string]any{"enabled": true})
	viewer.mustDo(403, "PUT", base+"/join", map[string]any{"place": "home", "link": true})
	op := p.invite(map[string]any{"instanceId": id, "roleId": p.roleID("Operator")}, "operator")
	op.mustDo(200, "POST", base+"/people/action", map[string]any{"action": "disallow", "name": "Notch"})
	op.mustDo(403, "PUT", base+"/bridge", map[string]any{"enabled": true})
	op.mustDo(403, "PUT", base+"/join", map[string]any{"place": "home", "link": true})
	other := p.invite(map[string]any{"instanceId": p.newInstance("Other"), "roleId": p.roleID("Manager")}, "other")
	other.mustDo(404, "GET", base+"/people", nil)
	other.mustDo(404, "GET", base+"/join", nil)
	other.mustDo(404, "POST", base+"/people/action", map[string]any{"action": "allow", "name": "notch"})
}

func TestJoinPage(t *testing.T) {
	p := adminPanel(t, func(o *Options) { fixedAddresses(o, netip.MustParseAddr("192.168.1.20")) })
	id := p.newInstance("Survival")
	base := "/api/v1/instances/" + id + "/join"
	v := p.mustDo(200, "GET", base, nil)
	if v["token"] != nil || v["place"] != "internet" {
		t.Fatalf("a new server has no link: %v", v)
	}
	if v["available"] != false || len(v["guides"].([]any)) != 0 {
		t.Errorf("no internet address is known here: %v", v)
	}
	v = p.mustDo(200, "PUT", base, map[string]any{"place": "home", "link": true})
	tok, _ := v["token"].(string)
	if len(tok) < 20 || v["available"] != true {
		t.Fatalf("link: %v", v)
	}
	if again := p.mustDo(200, "PUT", base, map[string]any{"place": "home", "link": true, "showAddress": true}); again["token"] != tok {
		t.Error("saving again changed the link")
	}
	if err := p.app.Store.SetInstalled(context.Background(), id, map[string]string{"flavor": "paper", "version": "26.1.2"}); err != nil {
		t.Fatal(err)
	}

	// Someone without an account.
	friend := &testPanel{t: t, app: p.app, srv: p.srv, c: &http.Client{}}
	pub := friend.mustDo(200, "GET", "/api/v1/join/"+tok, nil)
	g := pub["guides"].([]any)
	if pub["name"] != "Survival" || len(g) != 1 || !strings.HasPrefix(g[0].(map[string]any)["address"].(string), "192.168.1.20") {
		t.Fatalf("public page: %v", pub)
	}
	for k := range pub {
		if !slices.Contains([]string{"name", "game", "look", "guides", "available", "modpack", "canAsk", "editions", "state", "open", "$schema"}, k) {
			t.Errorf("the public page shows %q", k)
		}
	}
	friend.mustDo(401, "GET", base, nil)

	// Off means off, and a new link is another one.
	p.mustDo(200, "PUT", base, map[string]any{"place": "home", "link": false})
	friend.mustDo(404, "GET", "/api/v1/join/"+tok, nil)
	if v := p.mustDo(200, "PUT", base, map[string]any{"place": "home", "link": true}); v["token"] == tok {
		t.Error("the old link came back")
	}

	// Guessing is slowed down.
	limited := false
	for i := range 80 {
		code, _, _ := friend.do("GET", fmt.Sprintf("/api/v1/join/%024d", i), nil, nil)
		if limited = code == 429; limited {
			break
		}
	}
	if !limited {
		t.Error("links can be guessed without limit")
	}
}
