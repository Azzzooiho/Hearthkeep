// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
)

func adminPanel(t *testing.T, opts ...func(*Options)) *testPanel {
	t.Helper()
	p := newPanel(t, nil, opts...)
	code, body, _ := p.do("POST", "/api/v1/setup", map[string]any{"token": p.token(), "username": "admin", "password": "a-long-password"}, nil)
	if code != 200 {
		t.Fatalf("setup: %d %v", code, body)
	}
	p.csrf, _ = body["csrfToken"].(string)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	p.app.StartBackground(ctx)
	return p
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

func (p *testPanel) raw(method, path, ctype string, body []byte) (int, string) {
	p.t.Helper()
	req, _ := http.NewRequest(method, p.srv.URL+path, bytes.NewReader(body))
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if p.csrf != "" {
		req.Header.Set(auth.CSRFHeader, p.csrf)
	}
	res, err := p.c.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestInstancesAPI(t *testing.T) {
	p := adminPanel(t)

	code, body, _ := p.do("GET", "/api/v1/templates", nil, nil)
	if code != 200 {
		t.Fatalf("templates: %d %v", code, body)
	}
	var mc map[string]any
	for _, x := range body["templates"].([]any) {
		if x.(map[string]any)["id"] == "minecraft-java" {
			mc = x.(map[string]any)
		}
	}
	if mc["id"] != "minecraft-java" || mc["eula"] == nil || mc["hasVersions"] != true {
		t.Fatalf("template view: %v", mc)
	}

	// The licence must be accepted.
	code, _, _ = p.do("POST", "/api/v1/instances", map[string]any{"name": "S", "templateId": "minecraft-java"}, nil)
	if code != 422 {
		t.Fatalf("without EULA: %d", code)
	}
	// Invalid settings are reported per field.
	code, body, _ = p.do("POST", "/api/v1/instances", map[string]any{
		"name": "S", "templateId": "minecraft-java", "acceptEula": true, "settings": map[string]any{"memory": 1, "gamemode": "god"},
	}, nil)
	if code != 422 || len(body["errors"].([]any)) != 2 {
		t.Fatalf("invalid settings: %d %v", code, body)
	}

	game := freeTCPPort(t)
	code, body, hdr := p.do("POST", "/api/v1/instances", map[string]any{
		"name": "Survival", "templateId": "minecraft-java", "acceptEula": true,
		"settings": map[string]any{"flavor": "vanilla", "motd": "Hi"}, "ports": map[string]any{"game": game},
	}, nil)
	if code != 201 || hdr.Get("Location") == "" {
		t.Fatalf("create: %d %v", code, body)
	}
	id := body["id"].(string)
	base := "/api/v1/instances/" + id

	// Same port again: 409 naming the port.
	code, body, _ = p.do("POST", "/api/v1/instances", map[string]any{
		"name": "Other", "templateId": "minecraft-java", "acceptEula": true, "ports": map[string]any{"game": game},
	}, nil)
	if code != 409 || !strings.Contains(fmt.Sprint(body["errors"]), id) {
		t.Fatalf("port conflict: %d %v", code, body)
	}

	// The resolver cannot reach Mojang here, so the install fails and says why.
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, body, _ = p.do("GET", base, nil, nil)
		if body["state"] == "install_failed" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("install did not fail: %v", body)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(body["message"].(string), "manifest") {
		t.Fatalf("install error not shown: %v", body)
	}
	code, body, _ = p.do("POST", base+"/actions/start", nil, nil)
	if code != 409 {
		t.Fatalf("start before install: %d %v", code, body)
	}

	code, body, _ = p.do("PATCH", base, map[string]any{"name": "Renamed", "autostart": true}, nil)
	if code != 200 || body["name"] != "Renamed" || body["autostart"] != true {
		t.Fatalf("patch: %d %v", code, body)
	}
	code, body, _ = p.do("GET", "/api/v1/instances", nil, nil)
	if code != 200 || len(body["instances"].([]any)) != 1 {
		t.Fatalf("list: %d %v", code, body)
	}
	code, body, _ = p.do("GET", base+"/network", nil, nil)
	if code != 200 || len(body["ports"].([]any)) != 2 || len(body["notes"].([]any)) == 0 {
		t.Fatalf("network: %d %v", code, body)
	}

	// ---- files ----
	if code, _, _ = p.do("POST", base+"/files/mkdir", map[string]any{"path": "config"}, nil); code != 204 {
		t.Fatalf("mkdir: %d", code)
	}
	code, body, _ = p.do("PUT", base+"/files/text", map[string]any{"path": "config/test.txt", "content": "hello\n"}, nil)
	if code != 200 {
		t.Fatalf("write text: %d %v", code, body)
	}
	hash := body["hash"].(string)
	code, body, _ = p.do("GET", base+"/files/text?path=config/test.txt", nil, nil)
	if code != 200 || body["content"] != "hello\n" || body["hash"] != hash {
		t.Fatalf("read text: %d %v", code, body)
	}
	code, _, _ = p.do("PUT", base+"/files/text", map[string]any{"path": "config/test.txt", "content": "x", "hash": "stale"}, nil)
	if code != 409 {
		t.Fatalf("stale write: %d", code)
	}
	code, _, _ = p.do("GET", base+"/files/text?path=../../etc/passwd", nil, nil)
	if code != 422 {
		t.Fatalf("path escape: %d", code)
	}

	// Chunked upload; raw bytes are allowed only on this endpoint.
	payload := bytes.Repeat([]byte{0, 1, 2, 3}, 1<<18) // 1 MiB, binary
	code, out := p.raw("PUT", base+"/files/upload?path=world.bin&offset=0", "application/octet-stream", payload[:600_000])
	if code != 200 {
		t.Fatalf("upload chunk 1: %d %s", code, out)
	}
	code, out = p.raw("PUT", base+"/files/upload?path=world.bin&offset=600000&final=true", "application/octet-stream", payload[600_000:])
	if code != 200 || !strings.Contains(out, fmt.Sprint(len(payload))) {
		t.Fatalf("upload chunk 2: %d %s", code, out)
	}
	code, _ = p.raw("POST", base+"/files/mkdir", "application/octet-stream", []byte(`{"path":"x"}`))
	if code != 415 {
		t.Fatalf("raw body on a JSON endpoint: %d", code)
	}
	saved := p.csrf
	p.csrf = ""
	code, _ = p.raw("PUT", base+"/files/upload?path=evil.bin&offset=0&final=true", "application/octet-stream", []byte("x"))
	p.csrf = saved
	if code != 403 {
		t.Fatalf("upload without CSRF token: %d", code)
	}
	code, _ = p.raw("PUT", base+"/files/upload?path=big.bin&offset=0", "application/octet-stream", make([]byte, 9<<20))
	if code != 413 {
		t.Fatalf("oversized chunk: %d", code)
	}

	res, err := p.c.Get(p.srv.URL + base + "/files/download?path=world.bin")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 || !bytes.Equal(got, payload) || !strings.Contains(res.Header.Get("Content-Disposition"), "world.bin") {
		t.Fatalf("download: %d %d bytes %q", res.StatusCode, len(got), res.Header.Get("Content-Disposition"))
	}
	code, _, _ = p.do("GET", base+"/files/text?path=world.bin", nil, nil)
	if code != 422 {
		t.Fatalf("binary in editor: %d", code)
	}

	if code, body, _ = p.do("POST", base+"/files/compress", map[string]any{"paths": []string{"config", "world.bin"}, "destination": "pack.zip"}, nil); code != 200 {
		t.Fatalf("compress: %d %v", code, body)
	}
	if code, _, _ = p.do("POST", base+"/files/move", map[string]any{"from": "config", "to": "config-old"}, nil); code != 204 {
		t.Fatalf("move: %d", code)
	}
	if code, body, _ = p.do("POST", base+"/files/extract", map[string]any{"path": "pack.zip", "destination": ""}, nil); code != 200 || body["files"].(float64) != 2 {
		t.Fatalf("extract: %d %v", code, body)
	}
	code, body, _ = p.do("GET", base+"/files?path=", nil, nil)
	names := []string{}
	for _, e := range body["entries"].([]any) {
		names = append(names, e.(map[string]any)["name"].(string))
	}
	if code != 200 || !strings.Contains(strings.Join(names, ","), "config-old") || !strings.Contains(strings.Join(names, ","), "pack.zip") {
		t.Fatalf("list: %d %v", code, names)
	}
	if code, _, _ = p.do("POST", base+"/files/delete", map[string]any{"paths": []string{"config-old", "pack.zip"}}, nil); code != 204 {
		t.Fatalf("delete files: %d", code)
	}

	// The audit log records file and instance changes.
	audit, err := p.app.Store.ListAudit(context.Background(), 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]bool{}
	for _, e := range audit {
		actions[e.Action] = true
	}
	for _, a := range []string{"instance.create", "instance.update", "file.write", "file.upload", "file.delete"} {
		if !actions[a] {
			t.Errorf("audit log lacks %s", a)
		}
	}

	if code, _, _ = p.do("DELETE", base, nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if code, _, _ = p.do("GET", base, nil, nil); code != 404 {
		t.Fatalf("get deleted: %d", code)
	}
}

func TestConsoleWebSocketChecksOrigin(t *testing.T) {
	p := adminPanel(t)
	game := freeTCPPort(t)
	code, body, _ := p.do("POST", "/api/v1/instances", map[string]any{
		"name": "S", "templateId": "minecraft-java", "acceptEula": true, "ports": map[string]any{"game": game},
	}, nil)
	if code != 201 {
		t.Fatalf("create: %d %v", code, body)
	}
	u := "ws" + strings.TrimPrefix(p.srv.URL, "http") + "/api/v1/instances/" + body["id"].(string) + "/console"
	hdr := http.Header{}
	srvURL := p.srv.URL
	jarCookies := p.c.Jar.Cookies(mustURL(t, srvURL))
	for _, ck := range jarCookies {
		hdr.Add("Cookie", ck.String())
	}

	// Another site cannot open the console with the admin's cookie.
	bad := hdr.Clone()
	bad.Set("Origin", "http://evil.example")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, res, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: bad})
	if err == nil || res == nil || res.StatusCode != 403 {
		t.Fatalf("cross-origin console: %v %v", err, res)
	}

	// Same origin works and sends the instance first.
	good := hdr.Clone()
	good.Set("Origin", srvURL)
	c, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: good})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	for {
		_, msg, err := c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(msg), `"type":"instance"`) {
			break
		}
	}
	// Commands to a server that is not running are refused politely.
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"command","line":"list"}`)); err != nil {
		t.Fatal(err)
	}
	for {
		_, msg, err := c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		// Without Docker the console stream itself reports an error too.
		if strings.Contains(string(msg), `"type":"error"`) && strings.Contains(string(msg), "not running") {
			break
		}
	}

	// Without a session there is no console.
	_, res, err = websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {srvURL}}})
	if err == nil || res == nil || res.StatusCode != 401 {
		t.Fatalf("anonymous console: %v %v", err, res)
	}
}

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
