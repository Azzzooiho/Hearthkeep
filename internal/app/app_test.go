// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/azzzooiho/hearthkeep/internal/config"
	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
	"github.com/azzzooiho/hearthkeep/internal/controller/discord"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/network"
	"github.com/azzzooiho/hearthkeep/internal/controller/players"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/netinfo"
	"github.com/azzzooiho/hearthkeep/internal/portmap"
)

type testPanel struct {
	t    *testing.T
	app  *App
	srv  *httptest.Server
	c    *http.Client
	csrf string
}

// noFirewall is a machine without the helper service.
type noFirewall struct{}

func (noFirewall) Firewall(context.Context, helper.FirewallRequest) (helper.FirewallResult, error) {
	return helper.FirewallResult{}, helper.ErrUnavailable
}

func newPanel(t *testing.T, ui fs.FS, opts ...func(*Options)) *testPanel {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = filepath.Join(dir, "data")
	cfg.SecretKeyFile = filepath.Join(dir, "etc", "secret.key")
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cheap := auth.NewHasher(auth.Argon2Params{MemoryKiB: 1024, Iterations: 1, Parallelism: 1, SaltLen: 16, KeyLen: 32}, 4)
	// Version lookups go nowhere: tests must not reach the real services.
	nowhere := "http://127.0.0.1:1"
	mc := &minecraft.Resolver{Client: http.DefaultClient, EP: minecraft.Endpoints{
		MojangManifest: nowhere + "/manifest", Paper: nowhere, Purpur: nowhere, Fabric: nowhere,
		ForgePromos: nowhere, ForgeMaven: nowhere, NeoForgeMaven: nowhere,
	}}
	o := Options{UI: ui, Hasher: cheap, NoDocker: true, Minecraft: mc, ModBases: map[string]string{
		"modrinth": nowhere, "hangar": nowhere, "curseforge": nowhere, "geysermc": nowhere,
	}, Accounts: &players.Lookup{Java: nowhere, Xbox: nowhere, HTTP: http.DefaultClient}, Network: func(d *network.Deps) {
		d.Lookups, d.DuckDNS = []string{nowhere}, nowhere
		d.FindRouter = func(context.Context, netinfo.Info) (network.Router, error) { return nil, portmap.ErrNoRouter }
		d.Firewall = noFirewall{}
	}, CopiesDir: filepath.Join(dir, "no-disk", "copies"), Discord: func(d *discord.Deps) { d.Base = nowhere }}
	for _, f := range opts {
		f(&o)
	}
	a, err := New(context.Background(), cfg, log, o)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler())
	jar, _ := cookiejar.New(nil)
	t.Cleanup(func() { srv.Close(); a.Close() })
	return &testPanel{t: t, app: a, srv: srv, c: &http.Client{Jar: jar}}
}

func (p *testPanel) do(method, path string, body any, hdr map[string]string) (int, map[string]any, http.Header) {
	p.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, p.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if p.csrf != "" {
		req.Header.Set(auth.CSRFHeader, p.csrf)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := p.c.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out, res.Header
}

func (p *testPanel) token() string {
	b, err := os.ReadFile(p.app.Cfg.SetupTokenPath())
	if err != nil {
		p.t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func TestSetupLoginLogoutFlow(t *testing.T) {
	p := newPanel(t, nil)

	code, body, _ := p.do("GET", "/api/v1/status", nil, nil)
	if code != 200 || body["setupRequired"] != true {
		t.Fatalf("status: %d %v", code, body)
	}
	code, _, _ = p.do("GET", "/api/v1/auth/session", nil, nil)
	if code != 401 {
		t.Fatalf("session before login: %d", code)
	}

	// Wrong token.
	code, _, _ = p.do("POST", "/api/v1/setup", map[string]any{"token": "WRONG", "username": "admin", "password": "a-long-password"}, nil)
	if code != 401 {
		t.Fatalf("wrong token: %d", code)
	}
	// Weak password.
	code, _, _ = p.do("POST", "/api/v1/setup", map[string]any{"token": p.token(), "username": "admin", "password": "short"}, nil)
	if code != 422 {
		t.Fatalf("weak password: %d", code)
	}
	// Bad username.
	code, _, _ = p.do("POST", "/api/v1/setup", map[string]any{"token": p.token(), "username": "a b", "password": "a-long-password"}, nil)
	if code != 422 {
		t.Fatalf("bad username: %d", code)
	}
	tok := p.token()
	code, body, hdr := p.do("POST", "/api/v1/setup", map[string]any{"token": tok, "username": "Admin", "password": "a-long-password"}, nil)
	if code != 200 {
		t.Fatalf("setup: %d %v", code, body)
	}
	if ck := hdr.Get("Set-Cookie"); !strings.Contains(ck, "HttpOnly") || !strings.Contains(ck, "SameSite=Lax") {
		t.Fatalf("cookie flags: %q", ck)
	}
	p.csrf, _ = body["csrfToken"].(string)
	if _, err := os.Stat(p.app.Cfg.SetupTokenPath()); !os.IsNotExist(err) {
		t.Fatal("setup token file should be removed after setup")
	}
	// Setup cannot run twice.
	code, _, _ = p.do("POST", "/api/v1/setup", map[string]any{"token": tok, "username": "evil", "password": "a-long-password"}, nil)
	if code != 409 {
		t.Fatalf("second setup: %d", code)
	}

	code, body, _ = p.do("GET", "/api/v1/auth/session", nil, nil)
	if code != 200 || body["user"].(map[string]any)["isAdmin"] != true {
		t.Fatalf("session: %d %v", code, body)
	}

	// CSRF: missing header on a mutating request with a session is refused.
	saved := p.csrf
	p.csrf = ""
	code, _, _ = p.do("POST", "/api/v1/auth/logout", nil, nil)
	if code != 403 {
		t.Fatalf("logout without csrf: %d", code)
	}
	p.csrf = saved
	// Cross-origin request refused even with the token.
	code, _, _ = p.do("POST", "/api/v1/auth/logout", nil, map[string]string{"Origin": "http://evil.example"})
	if code != 403 {
		t.Fatalf("cross-origin logout: %d", code)
	}

	// Host info works without Docker and reports it.
	code, body, _ = p.do("GET", "/api/v1/host", nil, nil)
	if code != 200 {
		t.Fatalf("host: %d %v", code, body)
	}
	if body["docker"].(map[string]any)["reachable"] != false {
		t.Fatalf("docker should be unreachable: %v", body["docker"])
	}

	code, _, _ = p.do("POST", "/api/v1/auth/logout", nil, nil)
	if code != 204 {
		t.Fatalf("logout: %d", code)
	}
	p.csrf = ""
	code, _, _ = p.do("GET", "/api/v1/auth/session", nil, nil)
	if code != 401 {
		t.Fatalf("session after logout: %d", code)
	}

	// Log in again, case-insensitive username.
	code, body, _ = p.do("POST", "/api/v1/auth/login", map[string]any{"username": "admin", "password": "a-long-password"}, nil)
	if code != 200 || body["user"].(map[string]any)["username"] != "Admin" {
		t.Fatalf("login: %d %v", code, body)
	}
}

func TestLoginLockout(t *testing.T) {
	p := newPanel(t, nil)
	code, _, _ := p.do("POST", "/api/v1/setup", map[string]any{"token": p.token(), "username": "admin", "password": "a-long-password"}, nil)
	if code != 200 {
		t.Fatal(code)
	}
	p.c.Jar, _ = cookiejar.New(nil)
	for i := range 5 {
		code, _, _ = p.do("POST", "/api/v1/auth/login", map[string]any{"username": "admin", "password": "wrong password"}, nil)
		if code != 401 {
			t.Fatalf("attempt %d: %d", i, code)
		}
	}
	code, _, hdr := p.do("POST", "/api/v1/auth/login", map[string]any{"username": "admin", "password": "a-long-password"}, nil)
	if code != 429 || hdr.Get("Retry-After") == "" {
		t.Fatalf("expected lockout with Retry-After, got %d %v", code, hdr)
	}
	// Unknown users get the same answer as wrong passwords.
	code, body, _ := p.do("POST", "/api/v1/auth/login", map[string]any{"username": "nobody", "password": "whatever-pw"}, nil)
	if code != 401 || !strings.Contains(body["detail"].(string), "invalid username or password") {
		t.Fatalf("unknown user: %d %v", code, body)
	}
}

func TestNonAdminCannotReadHost(t *testing.T) {
	p := newPanel(t, nil)
	p.do("POST", "/api/v1/setup", map[string]any{"token": p.token(), "username": "admin", "password": "a-long-password"}, nil)
	h := auth.NewHasher(auth.Argon2Params{MemoryKiB: 1024, Iterations: 1, Parallelism: 1, SaltLen: 16, KeyLen: 32}, 1)
	hash, _ := h.Hash(context.Background(), "friend-password")
	if _, err := p.app.Store.CreateUser(context.Background(), "friend", hash, false); err != nil {
		t.Fatal(err)
	}
	p.c.Jar, _ = cookiejar.New(nil)
	p.csrf = ""
	code, body, _ := p.do("POST", "/api/v1/auth/login", map[string]any{"username": "friend", "password": "friend-password"}, nil)
	if code != 200 {
		t.Fatalf("login: %d %v", code, body)
	}
	p.csrf = body["csrfToken"].(string)
	if code, _, _ := p.do("GET", "/api/v1/host", nil, nil); code != 403 {
		t.Fatalf("host as non-admin: %d", code)
	}
}

func TestNonJSONBodyRefused(t *testing.T) {
	p := newPanel(t, nil)
	req, _ := http.NewRequest("POST", p.srv.URL+"/api/v1/auth/login", strings.NewReader("username=a&password=b"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := p.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("form post: %d", res.StatusCode)
	}
}

func TestHealthOpenAPIAndSPA(t *testing.T) {
	ui := fstest.MapFS{
		"index.html":      {Data: []byte("<html>app</html>")},
		"assets/app-1.js": {Data: []byte("console.log(1)")},
		"favicon.svg":     {Data: []byte("<svg/>")},
		"sw.js":           {Data: []byte("//")},

		"manifest.webmanifest": {Data: []byte("{}")},
	}
	p := newPanel(t, ui)
	if code, body, _ := p.do("GET", "/healthz", nil, nil); code != 200 || body["status"] != "ok" {
		t.Fatalf("healthz %d %v", code, body)
	}
	if code, body, _ := p.do("GET", "/readyz", nil, nil); code != 200 {
		t.Fatalf("readyz %d %v", code, body)
	}
	code, body, _ := p.do("GET", "/api/v1/openapi.json", nil, nil)
	if code != 200 || body["openapi"] != "3.1.0" {
		t.Fatalf("openapi %d", code)
	}
	paths := body["paths"].(map[string]any)
	for _, want := range []string{"/status", "/setup", "/auth/login", "/auth/logout", "/auth/session", "/host"} {
		if _, ok := paths[want]; !ok {
			t.Errorf("openapi missing %s", want)
		}
	}

	get := func(path string) (int, string, http.Header) {
		res, err := p.c.Get(p.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), res.Header
	}
	if code, b, h := get("/instances/abc"); code != 200 || b != "<html>app</html>" || h.Get("Cache-Control") != "no-cache" {
		t.Fatalf("deep link: %d %q %v", code, b, h)
	}
	if code, _, h := get("/assets/app-1.js"); code != 200 || !strings.Contains(h.Get("Cache-Control"), "immutable") {
		t.Fatalf("asset: %d %v", code, h)
	}
	if code, _, h := get("/sw.js"); code != 200 || h.Get("Cache-Control") != "no-cache" || !strings.Contains(h.Get("Content-Type"), "javascript") {
		t.Fatalf("service worker: %d %v", code, h)
	}
	if code, _, h := get("/manifest.webmanifest"); code != 200 || h.Get("Content-Type") != "application/manifest+json" {
		t.Fatalf("manifest: %d %v", code, h)
	}
	if code, _, _ := get("/missing.js"); code != 404 {
		t.Fatalf("missing asset: %d", code)
	}
	if _, _, h := get("/"); !strings.Contains(h.Get("Content-Security-Policy"), "default-src 'self'") || h.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("security headers missing: %v", h)
	}
	if code, _, _ := get("/api/v1/nope"); code != 404 {
		t.Fatalf("unknown api path: %d", code)
	}
}
