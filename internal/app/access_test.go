// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// guest returns a client for the same panel with no session.
func (p *testPanel) guest() *testPanel {
	jar, _ := cookiejar.New(nil)
	return &testPanel{t: p.t, app: p.app, srv: p.srv, c: &http.Client{Jar: jar}}
}

func (p *testPanel) mustDo(want int, method, path string, body any) map[string]any {
	p.t.Helper()
	code, out, _ := p.do(method, path, body, nil)
	if code != want {
		p.t.Fatalf("%s %s: got %d, want %d: %v", method, path, code, want, out)
	}
	return out
}

func (p *testPanel) newInstance(name string) string {
	p.t.Helper()
	out := p.mustDo(201, "POST", "/api/v1/instances", map[string]any{
		"name": name, "templateId": "minecraft-java", "acceptEula": true, "ports": map[string]any{"game": freeTCPPort(p.t)},
	})
	return out["id"].(string)
}

func (p *testPanel) roleID(name string) float64 {
	p.t.Helper()
	for _, r := range p.mustDo(200, "GET", "/api/v1/roles", nil)["roles"].([]any) {
		if m := r.(map[string]any); m["name"] == name {
			return m["id"].(float64)
		}
	}
	p.t.Fatalf("no role %q", name)
	return 0
}

// invite creates an invite as admin and accepts it as a new user.
func (p *testPanel) invite(body map[string]any, username string) *testPanel {
	p.t.Helper()
	tok := p.mustDo(201, "POST", "/api/v1/invites", body)["token"].(string)
	g := p.guest()
	info := g.mustDo(200, "GET", "/api/v1/invite/"+tok, nil)
	if info["expiresAt"] == nil {
		p.t.Fatalf("invite info: %v", info)
	}
	s := g.mustDo(201, "POST", "/api/v1/invite/"+tok+"/accept", map[string]any{"username": username, "password": "friend-password"})
	g.csrf = s["csrfToken"].(string)
	// The link works once.
	if code, _, _ := p.guest().do("POST", "/api/v1/invite/"+tok+"/accept", map[string]any{"username": username + "2", "password": "friend-password"}, nil); code != 404 {
		p.t.Fatalf("invite reused: %d", code)
	}
	return g
}

func strs(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, fmt.Sprint(x))
	}
	return out
}

func TestPerServerPermissions(t *testing.T) {
	admin := adminPanel(t)
	a := admin.newInstance("Alpha")
	b := admin.newInstance("Beta")

	friend := admin.invite(map[string]any{"note": "Sam", "roleId": admin.roleID("Operator"), "instanceId": a}, "sam")

	// Sam only sees Alpha.
	list := friend.mustDo(200, "GET", "/api/v1/instances", nil)["instances"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["id"] != a {
		t.Fatalf("sam's list: %v", list)
	}
	// Live numbers need a sign-in, and are for those who may see the server.
	if n := len(friend.mustDo(200, "GET", "/api/v1/usage", nil)["servers"].(map[string]any)); n != 0 {
		t.Errorf("usage of %d servers, but none runs", n)
	}
	admin.guest().mustDo(401, "GET", "/api/v1/usage", nil)
	perms := strs(list[0].(map[string]any)["permissions"])
	if !slices.Contains(perms, "power") || slices.Contains(perms, "files.write") {
		t.Fatalf("operator permissions: %v", perms)
	}
	// Beta does not exist for Sam, whatever they ask.
	for _, path := range []string{"", "/settings", "/files?path=/", "/metrics", "/backups"} {
		if code, _, _ := friend.do("GET", "/api/v1/instances/"+b+path, nil, nil); code != 404 {
			t.Errorf("GET beta%s: %d, want 404", path, code)
		}
	}
	if code, _, _ := friend.do("POST", "/api/v1/instances/"+b+"/actions/start", nil, nil); code != 404 {
		t.Errorf("start beta: %d", code)
	}
	// On Alpha they may start, but not change files, settings or the server.
	if code, body, _ := friend.do("POST", "/api/v1/instances/"+a+"/actions/start", nil, nil); code == 403 || code == 404 {
		t.Errorf("start alpha refused: %d %v", code, body)
	}
	denied := []struct {
		method, path string
		body         any
	}{
		{"POST", "/files/mkdir", map[string]any{"path": "x"}},
		{"GET", "/settings", nil},
		{"PATCH", "", map[string]any{"name": "x"}},
		{"DELETE", "", nil},
		{"POST", "/actions/install", nil},
	}
	for _, d := range denied {
		if code, out, _ := friend.do(d.method, "/api/v1/instances/"+a+d.path, d.body, nil); code != 403 {
			t.Errorf("%s alpha%s: %d, want 403: %v", d.method, d.path, code, out)
		}
	}
	// What Sam used is noted once, for the safety check; what was refused,
	// what only looks, and what admins do are not.
	uses, err := admin.app.Store.PermissionUses(context.Background())
	if err != nil || len(uses) != 1 || uses[0].Permission != "power" || uses[0].InstanceID != a || time.Since(uses[0].LastDay) > 25*time.Hour {
		t.Errorf("permission use %+v, %v", uses, err)
	}
	// Operators handle backups; a new server keeps 7 recent and 7 daily ones.
	bk := friend.mustDo(200, "GET", "/api/v1/instances/"+a+"/backups", nil)
	if r := bk["retention"].(map[string]any); r["keepLast"] != 7.0 || r["keepDaily"] != 7.0 || len(bk["backups"].([]any)) != 0 {
		t.Fatalf("backups: %v", bk)
	}
	friend.mustDo(404, "GET", "/api/v1/instances/"+a+"/backups/nope/download", nil)
	friend.mustDo(409, "POST", "/api/v1/instances/"+a+"/backups", map[string]any{"note": "not installed yet"})

	// No panel-wide rights.
	friend.mustDo(403, "POST", "/api/v1/instances", map[string]any{"name": "Mine", "templateId": "minecraft-java", "acceptEula": true})
	friend.mustDo(403, "GET", "/api/v1/users", nil)
	friend.mustDo(403, "POST", "/api/v1/invites", map[string]any{})
	if s := friend.mustDo(200, "GET", "/api/v1/auth/session", nil); len(s["permissions"].([]any)) != 0 {
		t.Fatalf("sam's panel permissions: %v", s["permissions"])
	}

	// The admin sees the grant on the server and takes it away.
	grants := admin.mustDo(200, "GET", "/api/v1/instances/"+a+"/grants", nil)["grants"].([]any)
	if len(grants) != 1 || grants[0].(map[string]any)["username"] != "sam" {
		t.Fatalf("alpha grants: %v", grants)
	}
	gid := grants[0].(map[string]any)["id"].(float64)
	admin.mustDo(204, "DELETE", fmt.Sprintf("/api/v1/grants/%d", int64(gid)), nil)
	if l := friend.mustDo(200, "GET", "/api/v1/instances", nil)["instances"].([]any); len(l) != 0 {
		t.Fatalf("after revoke: %v", l)
	}

	// Disabling signs Sam out.
	var samID float64
	for _, u := range admin.mustDo(200, "GET", "/api/v1/users", nil)["users"].([]any) {
		if m := u.(map[string]any); m["username"] == "sam" {
			samID = m["id"].(float64)
		}
	}
	admin.mustDo(200, "PATCH", fmt.Sprintf("/api/v1/users/%d", int64(samID)), map[string]any{"disabled": true})
	friend.mustDo(401, "GET", "/api/v1/auth/session", nil)
	if code, _, _ := friend.guest().do("POST", "/api/v1/auth/login", map[string]any{"username": "sam", "password": "friend-password"}, nil); code != 401 {
		t.Fatalf("disabled login: %d", code)
	}
}

func TestServerCreatorManagesOwnServers(t *testing.T) {
	admin := adminPanel(t)
	other := admin.newInstance("Admin's")
	maker := admin.invite(map[string]any{"roleId": admin.roleID("Server creator")}, "maker")

	s := maker.mustDo(200, "GET", "/api/v1/auth/session", nil)
	if !slices.Contains(strs(s["permissions"]), "instances.create") {
		t.Fatalf("creator permissions: %v", s["permissions"])
	}
	id := maker.newInstance("Mine")
	got := maker.mustDo(200, "GET", "/api/v1/instances/"+id, nil)
	if !slices.Contains(strs(got["permissions"]), "instance.manage") {
		t.Fatalf("creator cannot manage own server: %v", got["permissions"])
	}
	if l := maker.mustDo(200, "GET", "/api/v1/instances", nil)["instances"].([]any); len(l) != 1 {
		t.Fatalf("creator sees: %v", l)
	}
	maker.mustDo(404, "GET", "/api/v1/instances/"+other, nil)
	// Granting a create-only role on one server makes no sense.
	admin.mustDo(422, "POST", "/api/v1/invites", map[string]any{"roleId": admin.roleID("Server creator"), "instanceId": other})
}

func TestAdminSafetyAndRoles(t *testing.T) {
	admin := adminPanel(t)
	me := admin.mustDo(200, "GET", "/api/v1/auth/session", nil)["user"].(map[string]any)["id"].(float64)
	self := fmt.Sprintf("/api/v1/users/%d", int64(me))
	admin.mustDo(409, "PATCH", self, map[string]any{"disabled": true})
	admin.mustDo(409, "PATCH", self, map[string]any{"isAdmin": false})
	admin.mustDo(409, "DELETE", self, nil)

	// Built-in roles are fixed; custom roles check their permissions.
	op := int64(admin.roleID("Operator"))
	admin.mustDo(409, "PUT", fmt.Sprintf("/api/v1/roles/%d", op), map[string]any{"name": "Op", "permissions": []string{}})
	admin.mustDo(422, "POST", "/api/v1/roles", map[string]any{"name": "Bad", "permissions": []string{"root"}})
	r := admin.mustDo(201, "POST", "/api/v1/roles", map[string]any{"name": "Watcher", "permissions": []string{"instance.view", "console.read"}})
	admin.mustDo(409, "POST", "/api/v1/roles", map[string]any{"name": "watcher", "permissions": []string{}})
	rid := int64(r["id"].(float64))

	id := admin.newInstance("S")
	w := admin.invite(map[string]any{"roleId": rid, "instanceId": id}, "watch")
	admin.mustDo(409, "DELETE", fmt.Sprintf("/api/v1/roles/%d", rid), nil)
	// Changing the role changes what its holders may do at once.
	admin.mustDo(200, "PUT", fmt.Sprintf("/api/v1/roles/%d", rid), map[string]any{"name": "Watcher", "permissions": []string{"instance.view", "settings"}})
	w.mustDo(200, "GET", "/api/v1/instances/"+id+"/settings", nil)

	// Own password: the wrong current one is refused, the new one works,
	// and other sessions end.
	other := w.guest()
	s := other.mustDo(200, "POST", "/api/v1/auth/login", map[string]any{"username": "watch", "password": "friend-password"})
	other.csrf = s["csrfToken"].(string)
	w.mustDo(422, "PUT", "/api/v1/auth/password", map[string]any{"currentPassword": "nope", "newPassword": "another-long-one"})
	w.mustDo(204, "PUT", "/api/v1/auth/password", map[string]any{"currentPassword": "friend-password", "newPassword": "another-long-one"})
	w.mustDo(200, "GET", "/api/v1/auth/session", nil)
	other.mustDo(401, "GET", "/api/v1/auth/session", nil)
	w.guest().mustDo(200, "POST", "/api/v1/auth/login", map[string]any{"username": "watch", "password": "another-long-one"})
}

func (p *testPanel) dialConsole(ctx context.Context, id string) (*websocket.Conn, *http.Response, error) {
	u := "ws" + strings.TrimPrefix(p.srv.URL, "http") + "/api/v1/instances/" + id + "/console"
	hdr := http.Header{"Origin": {p.srv.URL}}
	for _, ck := range p.c.Jar.Cookies(mustURL(p.t, p.srv.URL)) {
		hdr.Add("Cookie", ck.String())
	}
	c, res, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: hdr})
	if err == nil {
		c.SetReadLimit(-1) // like a browser; the start of a modded server's log is one long message
	}
	return c, res, err
}

func readUntil(ctx context.Context, t *testing.T, c *websocket.Conn, want ...string) string {
	t.Helper()
	for {
		_, msg, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("waiting for %v: %v", want, err)
		}
		ok := true
		for _, w := range want {
			ok = ok && strings.Contains(string(msg), w)
		}
		if ok {
			return string(msg)
		}
	}
}

func TestConsolePermissions(t *testing.T) {
	admin := adminPanel(t)
	id := admin.newInstance("S")
	hidden := admin.newInstance("Hidden")
	viewer := admin.invite(map[string]any{"roleId": admin.roleID("Viewer"), "instanceId": id}, "viewer")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if _, res, err := viewer.dialConsole(ctx, hidden); err == nil || res == nil || res.StatusCode != 404 {
		t.Fatalf("console of a hidden server: %v %v", err, res)
	}
	c, _, err := viewer.dialConsole(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	readUntil(ctx, t, c, `"type":"instance"`)
	// A viewer reads but cannot type.
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"command","line":"op viewer"}`)); err != nil {
		t.Fatal(err)
	}
	readUntil(ctx, t, c, `"type":"error"`, "console.write")

	// Taking the grant away closes the open console.
	gid := admin.mustDo(200, "GET", "/api/v1/instances/"+id+"/grants", nil)["grants"].([]any)[0].(map[string]any)["id"].(float64)
	admin.mustDo(204, "DELETE", fmt.Sprintf("/api/v1/grants/%d", int64(gid)), nil)
	readUntil(ctx, t, c, "no longer have access")
	for {
		if _, _, err := c.Read(ctx); err != nil {
			if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
				t.Fatalf("close: %v", err)
			}
			break
		}
	}
}
