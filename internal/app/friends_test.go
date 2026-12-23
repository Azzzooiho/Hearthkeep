// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/api"
	"github.com/azzzooiho/hearthkeep/internal/controller/players"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

const notchID = "069a79f4-44e9-4726-a5be-fca90e38aaf5"

// friendsPanel is a panel where the Java account Notch exists.
func friendsPanel(t *testing.T) *testPanel {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/name/notch"):
			_, _ = w.Write([]byte(`{"id":"069a79f444e94726a5befca90e38aaf5","name":"Notch"}`))
		case strings.HasSuffix(r.URL.Path, "/name/down"):
			w.WriteHeader(http.StatusBadGateway)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(site.Close)
	return adminPanel(t, func(o *Options) {
		o.Accounts = &players.Lookup{Java: site.URL, Xbox: site.URL, Session: site.URL, Textures: site.URL, HTTP: site.Client()}
		o.UI = fstest.MapFS{
			"index.html": {Data: []byte("the panel")}, "join.html": {Data: []byte("the join page")}, "favicon.svg": {Data: []byte("<svg/>")}, "theme.js": {Data: []byte("1")},
			"assets/join.js": {Data: []byte("join")}, "assets/shared.js": {Data: []byte("shared")}, "assets/panel.js": {Data: []byte("panel secrets")},
			".vite/manifest.json": {Data: []byte(`{"index.html":{"file":"assets/panel.js","imports":["_shared"]},"join.html":{"file":"assets/join.js","imports":["_shared"]},"_shared":{"file":"assets/shared.js"}}`)},
		}
		fixedAddresses(o, netip.MustParseAddr("192.168.1.20"))
	})
}

// visitor uses the public join page as someone from the internet.
type visitor struct {
	t    *testing.T
	h    http.Handler
	ip   string
	code string
}

func (p *testPanel) visitor(ip string) *visitor {
	d := api.Deps{Store: p.app.Store, Instances: p.app.Instances, Network: p.app.Network, JoinSite: p.app.JoinSite, JoinLimits: p.app.joinLimits, Log: p.app.Log}
	return &visitor{t: p.t, h: joinSiteHandler(p.app.ui, api.NewJoinSite(d)), ip: ip}
}

func (v *visitor) send(method, path string, body []byte, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "https://home.duckdns.org:8443"+path, bytes.NewReader(body))
	r.RemoteAddr = v.ip + ":1000"
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "https://home.duckdns.org:8443")
	}
	if v.code != "" {
		r.Header.Set("X-Join-Code", v.code)
	}
	for k, x := range hdr {
		r.Header.Set(k, x)
	}
	w := httptest.NewRecorder()
	v.h.ServeHTTP(w, r)
	return w
}

func (v *visitor) mustDo(want int, method, path string, body any) map[string]any {
	v.t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	w := v.send(method, "/api/v1"+path, b, nil)
	if w.Code != want {
		v.t.Fatalf("%s %s: %d, want %d: %s", method, path, w.Code, want, w.Body)
	}
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

func TestAskToJoin(t *testing.T) {
	p := friendsPanel(t)
	id := p.newInstance("Survival")
	base := "/api/v1/instances/" + id
	page := p.mustDo(200, "PUT", base+"/join", map[string]any{"place": "home", "link": true})
	if page["showAddress"] != false || page["allowlistOn"] != false || page["hasAllowlist"] != true {
		t.Fatalf("a new link: %v", page)
	}
	link := "/join/" + page["token"].(string)

	v := p.visitor("203.0.113.5")
	see := v.mustDo(200, "GET", link, nil)
	if see["name"] != "Survival" || see["canAsk"] != true || see["open"] != false || see["state"] != "" {
		t.Fatalf("%v", see)
	}
	if w := v.send("GET", "/api/v1"+link, nil, nil); strings.Contains(w.Body.String(), "192.168.") || strings.Contains(w.Body.String(), id) || strings.Contains(w.Body.String(), "25565") {
		t.Errorf("the page tells too much: %s", w.Body)
	}
	if c := v.mustDo(200, "POST", link+"/name", map[string]any{"edition": "java", "name": "notch"}); c["status"] != "found" || c["name"] != "Notch" {
		t.Errorf("%v", c)
	}
	v.mustDo(422, "POST", link+"/requests", map[string]any{"edition": "java", "name": "ntoch"})
	v.mustDo(502, "POST", link+"/requests", map[string]any{"edition": "java", "name": "down"})
	v.code = v.mustDo(201, "POST", link+"/requests", map[string]any{"edition": "java", "name": "notch", "message": "Hi!\n\n<script>alert(1)</script>\u202e\u0000 it's me"})["code"].(string)
	if s := v.mustDo(200, "GET", link, nil); s["state"] != "waiting" || s["player"] != "Notch" || s["open"] != false {
		t.Errorf("%v", s)
	}
	p.visitor("203.0.113.6").mustDo(409, "POST", link+"/requests", map[string]any{"edition": "java", "name": "Notch"})

	// ---- the owner ----
	if in := p.mustDo(200, "GET", base, nil); in["joinRequests"] != 1.0 {
		t.Errorf("badge: %v", in["joinRequests"])
	}
	l := p.mustDo(200, "GET", base+"/join/requests", nil)["requests"].([]any)
	r := l[0].(map[string]any)
	if len(l) != 1 || r["accountId"] != notchID || r["checked"] != true || r["message"] != "Hi! <script>alert(1)</script> it's me" {
		t.Fatalf("%v", l)
	}
	answer := fmt.Sprintf("%s/join/requests/%v", base, r["id"])
	viewer := p.invite(map[string]any{"instanceId": id, "roleId": p.roleID("Viewer")}, "viewer")
	viewer.mustDo(403, "GET", base+"/join/requests", nil)
	viewer.mustDo(403, "POST", answer, map[string]any{"approve": true})
	if in := viewer.mustDo(200, "GET", base, nil); in["joinRequests"] != nil {
		t.Errorf("a viewer sees requests: %v", in["joinRequests"])
	}
	other := p.newInstance("Other")
	p.mustDo(409, "POST", fmt.Sprintf("/api/v1/instances/%s/join/requests/%v", other, r["id"]), map[string]any{"approve": true})
	p.mustDo(200, "POST", answer, map[string]any{"approve": true})
	p.mustDo(409, "POST", answer, map[string]any{"approve": false})
	if ppl := p.mustDo(200, "GET", base+"/people", nil)["players"].([]any); len(ppl) != 1 || ppl[0].(map[string]any)["allowed"] != true {
		t.Errorf("whitelist: %v", ppl)
	}

	// ---- let in ----
	s := v.mustDo(200, "GET", link, nil)
	if s["state"] != "approved" || s["open"] != true || len(s["guides"].([]any)) == 0 || s["hidden"] != false {
		t.Errorf("%v", s)
	}
	if s := v.mustDo(200, "PUT", link+"/hidden", map[string]any{"hidden": true}); s["hidden"] != true {
		t.Errorf("%v", s)
	}
	stranger := p.visitor("203.0.113.7")
	if s := stranger.mustDo(200, "GET", link, nil); s["open"] != false || s["state"] != "" {
		t.Errorf("a stranger: %v", s)
	}
	stranger.mustDo(404, "PUT", link+"/hidden", map[string]any{"hidden": false})
	// The code is worth nothing on another server's link.
	op := p.mustDo(200, "PUT", "/api/v1/instances/"+other+"/join", map[string]any{"place": "home", "link": true})
	if s := v.mustDo(200, "GET", "/join/"+op["token"].(string), nil); s["open"] != false {
		t.Errorf("another server: %v", s)
	}

	// The same page inside the panel, for someone at home without an account.
	home := &testPanel{t: t, app: p.app, srv: p.srv, c: &http.Client{}}
	if s := home.mustDo(200, "GET", "/api/v1"+link, nil); s["open"] != false {
		t.Errorf("at home: %v", s)
	}
	home.mustDo(201, "POST", "/api/v1"+link+"/requests", map[string]any{"edition": "java", "name": "notch"})

	// ---- the link ----
	old := page["token"]
	page = p.mustDo(200, "PUT", base+"/join", map[string]any{"place": "home", "link": true, "expiresDays": 7, "showAddress": true})
	if page["token"] != old || page["expiresAt"] == nil {
		t.Errorf("%v", page)
	}
	if s := stranger.mustDo(200, "GET", link, nil); s["open"] != true || s["canAsk"] != false {
		t.Errorf("shown to everyone: %v", s)
	}
	stranger.mustDo(409, "POST", link+"/requests", map[string]any{"edition": "java", "name": "notch"})
	past := time.Now().Add(-time.Minute)
	jp, _ := p.app.Store.JoinPage(context.Background(), id)
	jp.ExpiresAt = &past
	if err := p.app.Store.SetJoinPage(context.Background(), jp); err != nil {
		t.Fatal(err)
	}
	stranger.mustDo(404, "GET", link, nil)
	page = p.mustDo(200, "PUT", base+"/join", map[string]any{"place": "home", "link": true})
	if page["token"] == old || page["expiresAt"] != nil {
		t.Errorf("an old link came back: %v", page)
	}
	p.mustDo(200, "PUT", base+"/join", map[string]any{"place": "home", "link": false})
	stranger.mustDo(404, "GET", "/join/"+page["token"].(string), nil)
}

// TestJoinSiteAttacks treats the public page the way the internet will.
func TestJoinSiteAttacks(t *testing.T) {
	p := friendsPanel(t)
	id := p.newInstance("Survival")
	token := p.mustDo(200, "PUT", "/api/v1/instances/"+id+"/join", map[string]any{"place": "home", "link": true})["token"].(string)
	link := "/api/v1/join/" + token
	v := p.visitor("198.51.100.1")

	if w := v.send("GET", "/join/"+token, nil, nil); w.Code != 200 || w.Body.String() != "the join page" || w.Header().Get("Content-Security-Policy") == "" {
		t.Errorf("page: %d %s", w.Code, w.Body)
	}
	for _, f := range []string{"/assets/join.js", "/assets/shared.js", "/favicon.svg"} {
		if w := v.send("GET", f, nil, nil); w.Code != 200 {
			t.Errorf("%s: %d", f, w.Code)
		}
	}
	// Half a link gets the page that says so, without a word about any server.
	for _, path := range []string{"/", "/join", "/join/"} {
		if w := v.send("GET", path, nil, nil); w.Code != 404 || w.Body.String() != "the join page" || w.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	// Nothing of the panel is here, with an admin's session or without.
	var session string
	for _, c := range p.c.Jar.Cookies(mustURL(t, p.srv.URL)) {
		session += c.Name + "=" + c.Value + "; "
	}
	if session == "" {
		t.Fatal("no session to try")
	}
	for _, path := range []string{"/", "/index.html", "/login", "/assets/panel.js", "/assets/", "/.vite/manifest.json", "/join/x/../../index.html", "/sw.js", "/healthz",
		"/api/v1/", "/api/v1/auth/me", "/api/v1/instances", "/api/v1/instances/" + id, "/api/v1/instances/" + id + "/console", "/api/v1/instances/" + id + "/join/requests",
		"/api/v1/users", "/api/v1/setup", "/api/v1/network", "/api/v1/network/join-site", "/api/v1/openapi.json", "/api/v1/docs", "/api/v1/schemas/JoinView.json",
		"/api/v1/join/../instances", "/api/v1/join/%2e%2e/instances", "//api/v1/instances"} {
		for _, method := range []string{"GET", "POST", "PUT", "DELETE"} {
			var body []byte
			if method != "GET" {
				body = []byte("{}")
			}
			if w := v.send(method, path, body, map[string]string{"Cookie": session}); w.Code < 300 || w.Code >= 500 {
				t.Errorf("%s %s: %d %.80s", method, path, w.Code, w.Body)
			}
		}
	}
	// A signed-in admin is a stranger here too.
	if w := v.send("GET", link, nil, map[string]string{"Cookie": session}); !strings.Contains(w.Body.String(), `"open":false`) {
		t.Errorf("a session counts on the public page: %s", w.Body)
	}
	good := []byte(`{"edition":"java","name":"notch"}`)
	for name, c := range map[string]struct {
		body []byte
		hdr  map[string]string
	}{
		"another website":     {good, map[string]string{"Origin": "https://evil.example"}},
		"a form":              {good, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}},
		"not JSON":            {[]byte("{{"), nil},
		"too big":             {[]byte(`{"edition":"java","name":"notch","message":"` + strings.Repeat("a", 20<<10) + `"}`), nil},
		"a long message":      {[]byte(`{"edition":"java","name":"notch","message":"` + strings.Repeat("a", 301) + `"}`), nil},
		"a long name":         {[]byte(`{"edition":"java","name":"` + strings.Repeat("a", 33) + `"}`), nil},
		"another edition":     {[]byte(`{"edition":"pocket","name":"notch"}`), nil},
		"a command":           {[]byte(`{"edition":"java","name":"a\nop b"}`), nil},
		"a path":              {[]byte(`{"edition":"java","name":"../../x"}`), nil},
		"more than was asked": {[]byte(`{"edition":"java","name":"notch","state":"approved"}`), nil},
	} {
		w := p.visitor("198.51.100."+fmt.Sprint(len(name)+20)).send("POST", link+"/requests", c.body, c.hdr)
		if w.Code < 400 || w.Code >= 500 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if n, _ := p.app.Store.CountWaiting(context.Background(), id); n != 0 {
		t.Errorf("%d requests came through", n)
	}

	// Guessing links gets a visitor stopped, but nobody else.
	g, codes := p.visitor("198.51.100.90"), map[int]int{}
	for i := range 200 {
		codes[g.send("GET", fmt.Sprintf("/api/v1/join/%024d", i), nil, nil).Code]++
	}
	if codes[404] > 60 || codes[429] < 140 {
		t.Errorf("guessing: %v", codes)
	}
	v.send("GET", link, nil, nil)
	if w := v.send("GET", link, nil, nil); w.Code != 200 {
		t.Errorf("someone else is locked out: %d", w.Code)
	}
	if code, _ := p.guest().login("admin", "a-long-password", ""); code >= 400 {
		t.Errorf("the owner cannot sign in any more: %d", code)
	}
	// Asking again and again, from a whole IPv6 network.
	codes = map[int]int{}
	for i := range 30 {
		x := p.visitor(fmt.Sprintf("[2001:db8:1:2::%x]", i+1))
		codes[x.send("POST", link+"/requests", []byte(`{"edition":"java","name":"typo"}`), nil).Code]++
	}
	if codes[422] > 4 || codes[429] < 26 {
		t.Errorf("flood: %v", codes)
	}
	// A crowd cannot fill the list without end.
	for i := range 25 {
		_ = p.app.Store.AddJoinRequest(context.Background(), store.JoinRequest{InstanceID: id, Edition: "java", Name: fmt.Sprint("p", i), CodeHash: fmt.Sprint(i), CreatedAt: time.Now()}, 20)
	}
	if w := p.visitor("198.51.100.77").send("POST", link+"/requests", good, nil); w.Code != 409 {
		t.Errorf("full: %d %s", w.Code, w.Body)
	}
}

func TestLeaderboards(t *testing.T) {
	p := friendsPanel(t)
	id := p.newInstance("Survival")
	base := "/api/v1/instances/" + id
	if s := p.mustDo(200, "GET", base+"/stats", nil); s["season"] != 1.0 || len(s["boards"].([]any)) != 0 {
		t.Errorf("empty: %v", s)
	}
	data := filepath.Join(p.app.Cfg.InstancesDir(), id)
	write := func(rel, text string) {
		t.Helper()
		f := filepath.Join(data, rel)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bob := "61699b2e-d327-4a01-9f1e-0ea8c3f06bc6"
	write("usercache.json", `[{"name":"Notch","uuid":"`+notchID+`"},{"name":"Bob","uuid":"`+bob+`"}]`)
	write("world/stats/"+notchID+".json", `{"stats":{"minecraft:custom":{"minecraft:play_time":720000,"minecraft:deaths":2},"minecraft:mined":{"minecraft:stone":50}}}`)
	write("world/stats/"+bob+".json", `{"stats":{"minecraft:custom":{"minecraft:play_time":72000,"minecraft:deaths":9}}}`)
	write("world/advancements/"+notchID+".json", `{"minecraft:story/enter_the_nether":{"criteria":{"entered_nether":"2026-05-01 20:11:02 +0000"},"done":true}}`)
	if err := p.app.Instances.CountPlayers(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	board := func(q *testPanel, name string) []string {
		for _, b := range q.mustDo(200, "GET", base+"/stats", nil)["boards"].([]any) {
			if m := b.(map[string]any); m["id"] == name {
				var out []string
				for _, e := range m["entries"].([]any) {
					out = append(out, fmt.Sprint(e.(map[string]any)["name"], " ", e.(map[string]any)["value"]))
				}
				return out
			}
		}
		return nil
	}
	if got := fmt.Sprint(board(p, "playtime"), board(p, "deaths"), board(p, "cake")); got != "[Notch 36000 Bob 3600] [Bob 9 Notch 2] []" {
		t.Errorf("boards: %s", got)
	}
	one := p.mustDo(200, "GET", base+"/stats/players/"+notchID, nil)
	if one["name"] != "Notch" || one["firsts"].(map[string]any)["nether"] == nil || len(one["blocks"].([]any)) != 1 {
		t.Errorf("%v", one)
	}
	p.mustDo(404, "GET", base+"/stats/players/"+strings.Replace(notchID, "0", "1", 1), nil)
	p.mustDo(404, "GET", base+"/stats?season=4", nil)

	viewer := p.invite(map[string]any{"instanceId": id, "roleId": p.roleID("Viewer")}, "viewer")
	viewer.mustDo(403, "PUT", base+"/stats/players/"+notchID+"/hidden", map[string]any{"hidden": true})
	p.mustDo(204, "PUT", base+"/stats/players/"+notchID+"/hidden", map[string]any{"hidden": true})
	if got := board(viewer, "playtime"); fmt.Sprint(got) != "[Bob 3600]" {
		t.Errorf("a hidden player: %v", got)
	}
	viewer.mustDo(404, "GET", base+"/stats/players/"+notchID, nil)
	p.mustDo(200, "GET", base+"/stats/players/"+notchID, nil)
	p.invite(map[string]any{"instanceId": p.newInstance("Other"), "roleId": p.roleID("Manager")}, "other").mustDo(404, "GET", base+"/stats", nil)
}

func TestJoinSiteSettings(t *testing.T) {
	p := friendsPanel(t)
	s := p.mustDo(200, "GET", "/api/v1/network/join-site", nil)
	if s["enabled"] != false || s["state"] != "off" || s["port"] != 8443.0 || s["hasName"] != false {
		t.Errorf("%v", s)
	}
	e := p.mustDo(422, "PUT", "/api/v1/network/join-site", map[string]any{"enabled": true, "port": 8443, "forward": false})
	if !strings.Contains(fmt.Sprint(e["detail"]), "DuckDNS") {
		t.Errorf("%v", e)
	}
	id := p.newInstance("A")
	m := p.invite(map[string]any{"instanceId": id, "roleId": p.roleID("Manager")}, "manager")
	m.mustDo(403, "GET", "/api/v1/network/join-site", nil)
	m.mustDo(403, "PUT", "/api/v1/network/join-site", map[string]any{"enabled": false, "port": 8443, "forward": false})
	m.mustDo(403, "POST", "/api/v1/network/join-site/check", map[string]any{"outside": false})
	m.mustDo(403, "POST", "/api/v1/network/join-site/firewall", nil)
}
