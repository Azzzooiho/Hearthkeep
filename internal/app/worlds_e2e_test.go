// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestMinecraftWorldImport moves a world made by one real server to newer
// ones, the way a single-player world is brought in: as a zip of its
// folder. HEARTHKEEP_E2E_FLAVORS lists the receiving server types (default
// "vanilla"). It has the same needs as TestMinecraftEndToEnd.
func TestMinecraftWorldImport(t *testing.T) {
	p := newE2EPanel(t, "HEARTHKEEP_E2E_MINECRAFT")
	_, older := e2eVersions(t, p, "vanilla", 5)
	src := e2eServer(t, p, "vanilla", older)
	run := func(base string, commands ...string) string {
		t.Helper()
		p.mustDo(202, "POST", base+"/actions/start", nil)
		waitFor(t, p, base, "ready", 10*time.Minute, func(b map[string]any) bool { return b["state"] == "running" })
		for _, c := range commands {
			p.mustDo(204, "POST", base+"/command", map[string]any{"line": c})
		}
		time.Sleep(3 * time.Second)
		log := p.mustDo(200, "GET", base+"/files/text?path=logs/latest.log", nil)["content"].(string)
		p.mustDo(202, "POST", base+"/actions/stop", nil)
		waitFor(t, p, base, "stop", 3*time.Minute, func(b map[string]any) bool { return b["state"] == "stopped" })
		return log
	}
	history := func(base string) []any {
		t.Helper()
		return p.mustDo(200, "GET", base+"/history?path=server.properties", nil)["versions"].([]any)
	}
	seed := func(log string) string {
		_, s, ok := strings.Cut(log, "Seed: [")
		if !ok {
			t.Fatalf("no seed in the log:\n%s", log)
		}
		s, _, _ = strings.Cut(s, "]")
		return s
	}
	want := seed(run(src, "seed", "scoreboard objectives add hearth dummy"))
	// The first start fills in the game's own settings, once.
	run(src)
	first := len(history(src))
	run(src)
	if h := history(src); len(h) != first {
		t.Errorf("starting without changes made versions: %v", h)
	}
	p.mustDo(200, "PUT", src+"/settings", map[string]any{"values": map[string]any{"max_players": 7}})
	v := history(src)[0].(map[string]any)
	diff := p.mustDo(200, "GET", fmt.Sprintf("%s/history/%.0f", src, v["id"]), nil)["lines"].([]any)
	changed := 0
	for _, x := range diff {
		if k := x.(map[string]any)["kind"]; k == "added" || k == "removed" {
			changed++
		}
	}
	if v["source"] != "form" || changed != 2 {
		t.Errorf("one changed setting shows as %d lines: %v", changed, diff)
	}

	code, body := p.raw("GET", src+"/worlds/download?folder=world", "", nil)
	if code != 200 {
		t.Fatalf("download: %d %.300s", code, body)
	}
	world := rezip(t, body, "world/", "My Base (1)/")
	t.Logf("world from %s: %d bytes, seed %s", older, len(world), want)

	flavors := strings.Fields(os.Getenv("HEARTHKEEP_E2E_FLAVORS"))
	if len(flavors) == 0 {
		flavors = []string{"vanilla"}
	}
	for _, flavor := range flavors {
		if strings.Contains(flavor, "@") {
			continue // one fixed, older version cannot open a world from a newer one
		}
		t.Run(flavor, func(t *testing.T) {
			p.t = t
			latest, _ := e2eVersions(t, p, flavor, 1)
			base := e2eServer(t, p, flavor, latest)
			if flavor == "paper" {
				// Paper patches Mojang's server at its first start. Bring it, so
				// the game container needs no internet access.
				sendE2E(t, p, base+"/files/upload?path=cache/mojang_"+latest+".jar", mojangJar(t, latest))
			}
			sendE2E(t, p, base+"/worlds/upload?name=My%20Base.zip", world)
			ws := p.mustDo(200, "POST", base+"/worlds/check", map[string]any{"name": "My Base.zip"})["worlds"].([]any)
			w := ws[0].(map[string]any)
			t.Logf("found %v", w)
			if len(ws) != 1 || w["version"] != older || w["newer"] != false {
				t.Fatalf("check: %v", ws)
			}
			got := p.mustDo(200, "POST", base+"/worlds/import", map[string]any{"folder": w["folder"]})
			t.Logf("imported %v", got)
			log := run(base, "seed", "scoreboard objectives list")
			if s := seed(log); s != want || !strings.Contains(log, "hearth") {
				t.Errorf("another world was loaded: seed %s, want %s\n%s", s, want, log)
			}
			for _, x := range p.mustDo(200, "GET", base+"/worlds", nil)["worlds"].([]any) {
				w := x.(map[string]any)
				t.Logf("after: %v", w)
				if w["active"] == true && (w["folder"] != got["folder"] || w["version"] != latest) {
					t.Errorf("in use: %v", w)
				}
			}
			if code, body := p.raw("GET", base+"/worlds/download?folder="+strings.ReplaceAll(got["folder"].(string), " ", "%20"), "", nil); code != 200 || len(body) < 10_000 {
				t.Errorf("download again: %d, %d bytes", code, len(body))
			}
		})
	}
}

// sendE2E uploads data in chunks.
func sendE2E(t *testing.T, p *testPanel, to string, data []byte) {
	t.Helper()
	const chunk = 4 << 20
	for off := 0; off < len(data); off += chunk {
		end := min(off+chunk, len(data))
		code, out := p.raw("PUT", fmt.Sprintf("%s&offset=%d&final=%t", to, off, end == len(data)), "application/octet-stream", data[off:end])
		if code != 200 {
			t.Fatalf("upload: %d %s", code, out)
		}
	}
}

func mojangJar(t *testing.T, version string) []byte { return mojangFile(t, version, "server") }

// mojangFile downloads the game's "server" or "client" program.
func mojangFile(t *testing.T, version, kind string) []byte {
	t.Helper()
	get := func(url string) []byte {
		res, err := http.Get(url) //nolint:gosec,noctx // Mojang's own list
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		b, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("%s: %d %v", url, res.StatusCode, err)
		}
		return b
	}
	var list struct{ Versions []struct{ ID, URL string } }
	if err := json.Unmarshal(get("https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"), &list); err != nil {
		t.Fatal(err)
	}
	for _, v := range list.Versions {
		if v.ID != version {
			continue
		}
		var one struct {
			Downloads map[string]struct{ URL string }
		}
		if err := json.Unmarshal(get(v.URL), &one); err != nil {
			t.Fatal(err)
		}
		return get(one.Downloads[kind].URL)
	}
	t.Fatalf("Mojang does not list %s", version)
	return nil
}

// rezip renames the top folder of a zip.
func rezip(t *testing.T, body, from, to string) []byte {
	t.Helper()
	zr, err := zip.NewReader(strings.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		rest, ok := strings.CutPrefix(f.Name, from)
		if !ok || f.FileInfo().IsDir() {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		w, err := zw.Create(to + rest)
		if err == nil {
			_, err = io.Copy(w, r)
		}
		_ = r.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
