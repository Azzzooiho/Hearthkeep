// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

// TestMinecraftEndToEnd installs and runs a real vanilla Minecraft server.
// It needs Docker, internet access to Mojang's servers and Docker Hub, about
// 2 GiB of RAM, and must run as a non-root user in the docker group:
//
//	HEARTHKEEP_E2E_MINECRAFT=1 go test -tags integration -run Minecraft -v ./internal/app/
//
// HEARTHKEEP_E2E_FLAVORS lists the server types to test (default
// "vanilla"); Paper, Fabric, Forge and NeoForge also need the game
// container to reach the internet on first start.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/config"
	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
)

func TestMinecraftEndToEnd(t *testing.T) {
	p := newE2EPanel(t, "HEARTHKEEP_E2E_MINECRAFT")
	flavors := strings.Fields(os.Getenv("HEARTHKEEP_E2E_FLAVORS"))
	if len(flavors) == 0 {
		flavors = []string{"vanilla"}
	}
	for _, flavor := range flavors {
		t.Run(flavor, func(t *testing.T) { runMinecraft(t, p, flavor) })
	}
}

// newE2EPanel starts a real panel with real Docker, set up with an admin,
// when the environment variable gate is set.
func newE2EPanel(t *testing.T, gate string) *testPanel {
	t.Helper()
	return newE2EPanelWith(t, gate, nil)
}

// newE2EPanelWith is newE2EPanel with a hook that can change the
// configuration or write files before the panel starts.
func newE2EPanelWith(t *testing.T, gate string, prepare func(cfg *config.Config), opts ...func(*Options)) *testPanel {
	t.Helper()
	if os.Getenv(gate) == "" {
		t.Skip("set " + gate + "=1 to run")
	}
	if os.Getuid() == 0 {
		t.Skip("run as a non-root user in the docker group")
	}
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = filepath.Join(dir, "data")
	cfg.SecretKeyFile = filepath.Join(dir, "secret.key")
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if prepare != nil {
		prepare(&cfg)
	}
	logOut := io.Discard
	if testing.Verbose() {
		logOut = os.Stderr
	}
	log := slog.New(slog.NewTextHandler(logOut, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cheap := auth.NewHasher(auth.Argon2Params{MemoryKiB: 1024, Iterations: 1, Parallelism: 1, SaltLen: 16, KeyLen: 32}, 4)
	ctx, cancel := context.WithCancel(context.Background())
	o := Options{Hasher: cheap}
	for _, f := range opts {
		f(&o)
	}
	a, err := New(ctx, cfg, log, o)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler())
	jar, _ := cookiejar.New(nil)
	p := &testPanel{t: t, app: a, srv: srv, c: &http.Client{Jar: jar}}
	t.Cleanup(func() { srv.Close(); a.Close(); cancel() })
	a.StartBackground(ctx)

	code, body, _ := p.do("POST", "/api/v1/setup", map[string]any{"token": p.token(), "username": "admin", "password": "a-long-password"}, nil)
	if code != 200 {
		t.Fatalf("setup: %d %v", code, body)
	}
	p.csrf = body["csrfToken"].(string)
	return p
}

// waitFor polls an instance until ok, failing on install or crash errors.
func waitFor(t *testing.T, p *testPanel, base, what string, timeout time.Duration, ok func(map[string]any) bool) map[string]any {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		_, b, _ := p.do("GET", base, nil, nil)
		if ok(b) {
			return b
		}
		if s := b["state"]; s == "install_failed" || s == "crashed" {
			logTail(t, p, base)
			t.Fatalf("%s: instance is %s: %v", what, s, b["message"])
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s: %v", what, b)
		}
		time.Sleep(time.Second)
	}
}

// consoleText returns the console's recent output.
func consoleText(t *testing.T, p *testPanel, base string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, _, err := p.dialConsole(ctx, path.Base(base))
	if err != nil {
		t.Logf("console: %v", err)
		return ""
	}
	defer func() { _ = c.CloseNow() }()
	var out []string
	for {
		_, msg, err := c.Read(ctx)
		if err != nil {
			if ctx.Err() == nil {
				t.Logf("console ended early: %v", err)
			}
			break
		}
		out = append(out, string(msg))
	}
	return strings.Join(out, "\n")
}

// logTail logs the console's recent output, to show why a server failed.
func logTail(t *testing.T, p *testPanel, base string) {
	t.Helper()
	out := strings.Split(consoleText(t, p, base), "\n")
	t.Logf("console:\n%s", strings.Join(out[max(0, len(out)-60):], "\n"))
	if b, err := exec.Command("docker", "logs", "--tail", "60", "hearthkeep-"+path.Base(base)).CombinedOutput(); err == nil {
		t.Logf("container output:\n%s", b)
	}
}

// waitBackup waits for the newest backup to finish and returns it.
func waitBackup(t *testing.T, p *testPanel, base string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Minute)
	for {
		_, body, _ := p.do("GET", base+"/backups", nil, nil)
		bs := body["backups"].([]any)
		b := bs[0].(map[string]any)
		if b["status"] == "ok" {
			return b
		}
		if b["status"] == "failed" || time.Now().After(deadline) {
			t.Fatalf("backup did not finish: %v", b)
		}
		time.Sleep(time.Second)
	}
}

// checkLiveUsage checks that memory use is known while the server starts, and
// that new numbers come about every second.
func checkLiveUsage(t *testing.T, p *testPanel, id string) {
	t.Helper()
	seen := map[float64]bool{}
	var last map[string]any
	deadline := time.Now().Add(20 * time.Second)
	var first time.Time
	for ; time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		_, b, _ := p.do("GET", "/api/v1/usage", nil, nil)
		u, ok := b["servers"].(map[string]any)[id].(map[string]any)
		if !ok {
			continue
		}
		last = u
		seen[u["memoryBytes"].(float64)] = true
		if first.IsZero() {
			first = time.Now()
		}
		// A starting server needs more memory all the time.
		if time.Since(first) > 6*time.Second {
			if len(seen) < 4 {
				t.Fatalf("only %d different numbers in 6 seconds", len(seen))
			}
			t.Logf("live usage: %d different numbers in 6 seconds, last %v", len(seen), u)
			return
		}
	}
	t.Fatalf("no live usage while starting: %v", last)
}

// checkMemoryUse checks what was recorded of a server that ran: what it
// really used, and what Java said, without a trace in the console.
func checkMemoryUse(t *testing.T, p *testPanel, id string) {
	t.Helper()
	rows, err := p.app.Store.MemoryUse(context.Background(), id, time.Unix(0, 0))
	if err != nil || len(rows) == 0 {
		t.Fatalf("no memory use recorded: %v", err)
	}
	const mib = 1 << 20
	// A new record starts every ten minutes, so a run can have a short one
	// that Java said nothing in, but never an empty one.
	whole := 0
	for _, u := range rows {
		if u.OwnMax > u.Limit || u.Setup == "" || u.Seconds == 0 && u.GCCount == nil {
			t.Errorf("memory use %+v", u)
		}
		if u.OwnMax < 200*mib || u.HeapLow == nil || u.HeapHigh == nil {
			t.Logf("a short record: %+v", u)
			continue
		}
		if *u.HeapLow < 5*mib || *u.HeapHigh > u.OwnMax {
			t.Fatalf("Java did not say what it needs: %+v", u)
		}
		whole++
		t.Logf("memory: own %d MiB of %d, heap %d to %d MiB after %d clean-ups, longest %d ms", u.OwnMax/mib, u.Limit/mib, *u.HeapLow/mib, *u.HeapHigh/mib, *u.GCCount, *u.GCWorst)
	}
	if whole == 0 {
		t.Fatalf("Java never said what it needs: %+v", rows)
	}
	text := consoleText(t, p, "/"+id)
	if !strings.Contains(text, "Done (") || strings.Contains(text, "[gc") || strings.Contains(text, "[GC (") {
		t.Errorf("console:\n%s", text)
	}
}

// runMinecraft runs a server type, or "type@version".
func runMinecraft(t *testing.T, p *testPanel, flavor string) {
	p.t = t
	flavor, version, ok := strings.Cut(flavor, "@")
	if !ok {
		version = "latest"
	}
	code, body, _ := p.do("POST", "/api/v1/instances", map[string]any{
		"name": "E2E " + flavor, "templateId": "minecraft-java", "acceptEula": true,
		"settings": map[string]any{"flavor": flavor, "version": version, "memory": 1536, "level_seed": "hearthkeep", "view_distance": 4},
		"ports":    map[string]any{"game": freeTCPPort(t)},
	}, nil)
	if code != 201 {
		t.Fatalf("create: %d %v", code, body)
	}
	id := body["id"].(string)
	base := "/api/v1/instances/" + id
	t.Cleanup(func() {
		_, _, _ = p.do("POST", base+"/actions/kill", nil, nil)
		time.Sleep(time.Second)
		_, _, _ = p.do("DELETE", base, nil, nil)
	})

	wait := func(what string, timeout time.Duration, ok func(map[string]any) bool) map[string]any {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for {
			_, b, _ := p.do("GET", base, nil, nil)
			if ok(b) {
				return b
			}
			if s := b["state"]; s == "install_failed" || s == "crashed" {
				logTail(t, p, base)
				t.Fatalf("%s: instance is %s: %v", what, s, b["message"])
			}
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s: %v", what, b)
			}
			time.Sleep(time.Second)
		}
	}
	b := wait("install", 10*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
	t.Logf("installed %v", b["installed"])

	// Fabric and Paper get the most downloaded mod or plugin from
	// Modrinth that fits, so the start below also checks it loads.
	if flavor == "fabric" || flavor == "paper" {
		installModE2E(t, p, base)
	}

	if code, body, _ = p.do("POST", base+"/actions/start", nil, nil); code != 202 {
		t.Fatalf("start: %d %v", code, body)
	}
	checkLiveUsage(t, p, id)
	wait("ready", 10*time.Minute, func(b map[string]any) bool { return b["state"] == "running" })

	// The player list comes over RCON once the server is ready.
	deadline := time.Now().Add(2 * time.Minute)
	for {
		_, body, _ = p.do("GET", base+"/players", nil, nil)
		if pl, ok := body["players"].(map[string]any); ok {
			if pl["online"].(float64) != 0 || pl["max"].(float64) != 20 {
				t.Fatalf("players: %v", pl)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no player list over RCON")
		}
		time.Sleep(2 * time.Second)
	}

	// A console command reaches the server.
	if code, body, _ = p.do("POST", base+"/command", map[string]any{"line": "say hello from the test"}, nil); code != 204 {
		t.Fatalf("command: %d %v", code, body)
	}

	// A backup of the running server: save-off, save-all flush, copy, save-on.
	if code, body, _ = p.do("POST", base+"/backups", map[string]any{"note": "e2e"}, nil); code != 202 {
		t.Fatalf("backup: %d %v", code, body)
	}
	backupID := body["id"].(string)
	deadline = time.Now().Add(5 * time.Minute)
	for {
		_, body, _ = p.do("GET", base+"/backups", nil, nil)
		bs := body["backups"].([]any)
		b := bs[0].(map[string]any)
		if b["status"] == "ok" {
			if b["files"].(float64) < 10 || b["size"].(float64) <= 0 {
				t.Fatalf("backup looks empty: %v", b)
			}
			t.Logf("backup: %v files, %v bytes compressed to %v", b["files"], b["bytes"], b["size"])
			break
		}
		if b["status"] == "failed" || time.Now().After(deadline) {
			t.Fatalf("backup did not finish: %v", b)
		}
		time.Sleep(time.Second)
	}
	// The server keeps running and accepts commands after the backup.
	if code, body, _ = p.do("POST", base+"/command", map[string]any{"line": "say still here"}, nil); code != 204 {
		t.Fatalf("command after backup: %d %v", code, body)
	}

	if code, body, _ = p.do("POST", base+"/actions/stop", nil, nil); code != 202 {
		t.Fatalf("stop: %d %v", code, body)
	}
	b = wait("stop", 3*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
	if ec, ok := b["exitCode"].(float64); !ok || ec != 0 {
		t.Fatalf("the server did not stop cleanly: %v", b)
	}
	checkMemoryUse(t, p, id)
	if r, err := p.app.Store.LastRun(context.Background(), id); err != nil || r.Image == "" || !strings.HasPrefix(r.ImageDigest, "sha256:") {
		t.Errorf("the exact image was not recorded: %+v %v", r, err)
	}
	// The world was saved.
	code, body, _ = p.do("GET", base+"/files?path=world", nil, nil)
	if code != 200 || !strings.Contains(strings.Join(entryNames(body), ","), "level.dat") {
		t.Fatalf("world not saved: %d %v", code, body)
	}

	// Restoring the backup brings the world back.
	if code, body, _ = p.do("POST", base+"/files/delete", map[string]any{"paths": []string{"world"}}, nil); code != 204 {
		t.Fatalf("delete world: %d %v", code, body)
	}
	if code, body, _ = p.do("POST", base+"/backups/"+backupID+"/restore", map[string]any{"safetyBackup": false}, nil); code != 202 {
		t.Fatalf("restore: %d %v", code, body)
	}
	wait("restore", 5*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" && b["busy"] == nil })
	code, body, _ = p.do("GET", base+"/files?path=world", nil, nil)
	if code != 200 || !strings.Contains(strings.Join(entryNames(body), ","), "level.dat") {
		t.Fatalf("world not restored: %d %v", code, body)
	}
}

func entryNames(body map[string]any) []string {
	var out []string
	es, _ := body["entries"].([]any)
	for _, e := range es {
		out = append(out, e.(map[string]any)["name"].(string))
	}
	return out
}

// installModE2E installs the most downloaded Modrinth project that fits
// the server, and checks it is listed and on disk.
func installModE2E(t *testing.T, p *testPanel, base string) {
	t.Helper()
	code, body, _ := p.do("GET", base+"/mods/search?source=modrinth&limit=5", nil, nil)
	if code != 200 {
		t.Fatalf("search: %d %v", code, body)
	}
	projects := body["projects"].([]any)
	if len(projects) == 0 {
		t.Fatal("no mods fit this server")
	}
	first := projects[0].(map[string]any)
	if code, body, _ = p.do("POST", base+"/mods", map[string]any{"source": "modrinth", "projectId": first["id"]}, nil); code != 200 {
		t.Fatalf("install %v: %d %v", first["name"], code, body)
	}
	installed := body["installed"].([]any)
	t.Logf("installed %d file(s), first %v", len(installed), installed[0].(map[string]any)["file"])
	_, body, _ = p.do("GET", base+"/mods", nil, nil)
	list := body["mods"].([]any)
	if len(list) < 1 || list[0].(map[string]any)["enabled"] != true {
		t.Fatalf("mods: %v", body)
	}
	dir := body["dir"].(string)
	_, files, _ := p.do("GET", base+"/files?path="+dir, nil, nil)
	if !strings.Contains(fmt.Sprint(files["entries"]), ".jar") {
		t.Fatalf("no jar in %s: %v", dir, files)
	}
}
