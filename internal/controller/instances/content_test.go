// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

func (h *harness) versions(t *testing.T, id, p string) []store.FileVersion {
	t.Helper()
	vs, err := h.m.FileVersions(context.Background(), id, p)
	if err != nil {
		t.Fatal(err)
	}
	return vs
}

func (h *harness) diff(t *testing.T, id string, v int64) string {
	t.Helper()
	ls, err := h.m.VersionDiff(context.Background(), id, v)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, l := range ls {
		if l.Kind == "added" || l.Kind == "removed" {
			b.WriteString(map[string]string{"added": "+", "removed": "-"}[l.Kind] + l.Text + "\n")
		}
	}
	return b.String()
}

func TestSettingsHistory(t *testing.T) {
	h := newHarness(t)
	in := h.create(t, nil)
	ctx := WithEditor(context.Background(), "alex")
	const file = "server.properties"

	if _, err := h.m.SaveSettings(ctx, in.ID, map[string]any{"max_players": 7}); err != nil {
		t.Fatal(err)
	}
	vs := h.versions(t, in.ID, file)
	if vs[0].Source != store.VersionForm || vs[0].CreatedBy != "alex" {
		t.Fatalf("%+v", vs[0])
	}
	if d := h.diff(t, in.ID, vs[0].ID); d != "-max-players=12\n+max-players=7\n" {
		t.Fatalf("diff %q", d)
	}
	n := len(vs)

	// Minecraft writes the file again in its own order: not a change.
	lines := strings.Split(strings.TrimSpace(h.agent.file(in.ID, file)), "\n")
	h.writeFile(t, in.ID, file, "#Minecraft server properties\n#Tue Dec 22\n"+lines[len(lines)-1]+"\n"+strings.Join(lines[:len(lines)-1], "\n")+"\n")
	start := func() {
		t.Helper()
		n := h.starts(in.ID)
		if err := h.m.Start(ctx, in.ID); err != nil {
			t.Fatal(err)
		}
		eventually(t, "started", func() bool { return h.starts(in.ID) > n && h.state(t, in.ID).Busy == "" })
		if err := h.m.Kill(ctx, in.ID); err != nil {
			t.Fatal(err)
		}
		eventually(t, "stopped", func() bool { s := h.state(t, in.ID); return s.Busy == "" && !running(h.m.get(in.ID).rt) })
	}
	start()
	if vs = h.versions(t, in.ID, file); len(vs) != n {
		t.Fatalf("a reordered file made a version: %+v", vs[0])
	}

	// A change made elsewhere is noticed at the next start.
	h.writeFile(t, in.ID, file, h.agent.file(in.ID, file)+"allow-nether=false\n")
	start()
	vs = h.versions(t, in.ID, file)
	if len(vs) != n+1 || vs[0].Source != store.VersionOutside || h.diff(t, in.ID, vs[0].ID) != "+allow-nether=false\n" {
		t.Fatalf("%d %+v %q", len(vs), vs[0], h.diff(t, in.ID, vs[0].ID))
	}

	// The panel's own password never shows, and content is encrypted.
	pw := ""
	for _, l := range strings.Split(h.agent.file(in.ID, file), "\n") {
		if v, ok := strings.CutPrefix(l, "rcon.password="); ok {
			pw = v
		}
	}
	first := h.diff(t, in.ID, vs[len(vs)-1].ID)
	if pw == "" || strings.Contains(first, pw) || !strings.Contains(first, "rcon.password="+hidden) {
		t.Fatalf("password %q in %q", pw, first)
	}
	raw, err := h.store.FileVersion(ctx, in.ID, vs[0].ID)
	if err != nil || bytes.Contains(raw.ContentEnc, []byte("max-players")) {
		t.Fatal("the stored version is readable", err)
	}

	// Undo, and undo the undo.
	before := vs[len(vs)-1]
	if _, err := h.m.RestoreVersion(ctx, in.ID, before.ID); err != nil {
		t.Fatal(err)
	}
	if v, _ := h.m.Settings(ctx, in.ID); v.Values["max_players"] != int64(12) {
		t.Fatalf("max_players %v", v.Values["max_players"])
	}
	if vs = h.versions(t, in.ID, file); vs[0].Source != store.VersionUndo || vs[0].CreatedBy != "alex" {
		t.Fatalf("%+v", vs[0])
	}
	if _, err := h.m.RestoreVersion(ctx, in.ID, vs[1].ID); err != nil {
		t.Fatal(err)
	}
	if v, _ := h.m.Settings(ctx, in.ID); v.Values["max_players"] != int64(7) {
		t.Fatalf("max_players %v", v.Values["max_players"])
	}
	other := h.create(t, map[string]int{"game": freePort(t), "rcon": freePort(t)})
	if _, err := h.m.RestoreVersion(ctx, other.ID, vs[1].ID); !errors.Is(err, ErrVersionNotFound) {
		t.Fatalf("another server's version: %v", err)
	}
}

func TestEditorHistoryKeepsFifty(t *testing.T) {
	h := newHarness(t)
	in := h.create(t, nil)
	ctx := WithEditor(context.Background(), "alex")
	for i := range 60 {
		if _, err := h.m.WriteText(ctx, in.ID, "/plugins/a.yml", strings.Repeat("x", i+1), ""); err != nil {
			t.Fatal(err)
		}
	}
	vs := h.versions(t, in.ID, "plugins/a.yml")
	if len(vs) != keepVersions || vs[0].Source != store.VersionEditor {
		t.Fatalf("%d versions", len(vs))
	}
	// Saving the same text again is not a change.
	if _, err := h.m.WriteText(ctx, in.ID, "plugins/a.yml", strings.Repeat("x", 60), ""); err != nil {
		t.Fatal(err)
	}
	if again := h.versions(t, in.ID, "plugins/a.yml"); again[0].ID != vs[0].ID {
		t.Fatal("an unchanged save made a version")
	}
}

func TestHideSecrets(t *testing.T) {
	sec := map[string]string{"rcon": "Zq9"}
	for in, want := range map[string]string{
		"PASSWORD=abc":           "PASSWORD=" + hidden,
		`  "password": "abc",`:   `  "password": ` + hidden,
		`"adminPassword": "",`:   `"adminPassword": "",`,
		"api-key: abc":           "api-key: " + hidden,
		"ServerPassword = a = b": "ServerPassword = " + hidden,
		"cmd=x Zq9 y":            "cmd=x " + hidden + " y",
		"motd=hello":             "motd=hello",
	} {
		if got := hideSecrets(in, sec); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestPresets(t *testing.T) {
	h := newHarness(t)
	in := h.create(t, nil)
	ctx := context.Background()
	p, err := h.m.SavePreset(ctx, in.ID, " Ours ", "alex", false)
	if err != nil || p.Name != "Ours" || p.Settings["max_players"] != int64(12) || p.Settings["flavor"] != "vanilla" {
		t.Fatalf("%v %+v", err, p)
	}
	for _, k := range []string{"motd", "level_name", "level_seed", "version", "jvm_args"} {
		if _, ok := p.Settings[k]; ok {
			t.Errorf("%s is in the preset", k)
		}
	}
	if _, err := h.m.SavePreset(ctx, in.ID, "ours", "alex", false); !errors.Is(err, ErrPresetExists) {
		t.Fatalf("same name: %v", err)
	}
	if _, err := h.m.SaveSettings(ctx, in.ID, map[string]any{"max_players": 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.SavePreset(ctx, in.ID, "ours", "alex", true); err != nil {
		t.Fatal(err)
	}
	list, err := h.m.Presets(ctx)
	if err != nil || len(list) != 1 || list[0].ID != p.ID || list[0].Settings["max_players"] != int64(5) {
		t.Fatalf("%v %+v", err, list)
	}
	if _, err := h.m.SavePreset(ctx, in.ID, "  ", "alex", false); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no name: %v", err)
	}
	if err := h.m.DeletePreset(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.m.DeletePreset(ctx, p.ID); !errors.Is(err, ErrPresetNotFound) {
		t.Fatalf("twice: %v", err)
	}
}

func javaLevel(name, version string) string {
	var b bytes.Buffer
	str := func(s string) { b.Write(binary.BigEndian.AppendUint16(nil, uint16(len(s)))); b.WriteString(s) }
	tag := func(kind byte, n string) { b.WriteByte(kind); str(n) }
	tag(10, "")
	tag(10, "Data")
	tag(8, "LevelName")
	str(name)
	tag(10, "Version")
	tag(8, "Name")
	str(version)
	b.Write([]byte{0, 0, 0})
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	_, _ = zw.Write(b.Bytes())
	_ = zw.Close()
	return out.String()
}

func (h *harness) sendWorld(t *testing.T, id string, files map[string]string) ([]World, error) {
	t.Helper()
	ctx := context.Background()
	raw := map[string][]byte{}
	for n, c := range files {
		raw[n] = []byte(c)
	}
	if _, err := h.m.UploadWorld(ctx, id, "My World.ZIP", 0, zipOf(t, raw), true); err != nil {
		t.Fatal(err)
	}
	return h.m.CheckWorld(ctx, id, "My World.ZIP")
}

func TestWorldImport(t *testing.T) {
	h := newHarness(t)
	in := h.create(t, nil)
	ctx := context.Background()
	h.writeFile(t, in.ID, "world/level.dat", javaLevel("world", "1.21.4"))
	h.writeFile(t, in.ID, "world/region/r.0.0.mca", "old")

	// A world from Paper, with its Nether beside it, inside a folder.
	ws, err := h.sendWorld(t, in.ID, map[string]string{
		"saves/Été/level.dat":               javaLevel("§aÉté: base!", "1.21.1"),
		"saves/Été/region/r.0.0.mca":        "new",
		"saves/Été_nether/level.dat":        javaLevel("x", "1.21.1"),
		"saves/Été_nether/DIM-1/region/a":   "nether",
		"__MACOSX/saves/Été/level.dat":      "junk",
		"saves/Été_the_end/DIM1/region/end": "end",
	})
	if err != nil || len(ws) != 1 || ws[0].Folder != "saves/Été" || ws[0].Name != "Été: base!" || ws[0].Version != "1.21.1" || ws[0].Newer {
		t.Fatalf("%v %+v", err, ws)
	}
	w, err := h.m.ImportWorld(WithEditor(ctx, "alex"), in.ID, ImportRequest{Folder: ws[0].Folder})
	if err != nil || w.Folder != "t base" {
		t.Fatalf("%v %+v", err, w)
	}
	for p, want := range map[string]string{
		"t base/region/r.0.0.mca": "new", "t base/DIM-1/region/a": "nether", "t base/DIM1/region/end": "end", "world/region/r.0.0.mca": "old",
	} {
		if got := h.agent.file(in.ID, p); got != want {
			t.Errorf("%s = %q", p, got)
		}
	}
	if !strings.Contains(h.agent.file(in.ID, "server.properties"), "level-name=t base\n") {
		t.Error("the world is not chosen")
	}
	if ok, _ := h.m.exists(ctx, in.ID, worldsWork); ok {
		t.Error("the unpacked files were left behind")
	}
	list, err := h.m.Worlds(ctx, in.ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %+v", err, list)
	}
	for _, w := range list {
		if w.Active != (w.Folder == "t base") {
			t.Errorf("%+v", w)
		}
	}

	// Newer worlds need a confirmation; a taken name gets a number.
	ws, err = h.sendWorld(t, in.ID, map[string]string{"level.dat": javaLevel("World", "26.1")})
	if err != nil || len(ws) != 1 || !ws[0].Newer || ws[0].Folder != "" {
		t.Fatalf("%v %+v", err, ws)
	}
	if _, err := h.m.ImportWorld(ctx, in.ID, ImportRequest{}); !errors.Is(err, ErrNewerWorld) {
		t.Fatalf("newer: %v", err)
	}
	if w, err := h.m.ImportWorld(ctx, in.ID, ImportRequest{AcceptNewer: true}); err != nil || w.Folder != "World 2" {
		t.Fatalf("%v %+v", err, w)
	}
	if _, err := h.m.ImportWorld(ctx, in.ID, ImportRequest{AcceptNewer: true}); !errors.Is(err, ErrState) {
		t.Fatalf("nothing uploaded: %v", err)
	}

	// Names the server uses itself.
	if _, err = h.sendWorld(t, in.ID, map[string]string{"a/level.dat": javaLevel("Plugins", "1.21.4")}); err != nil {
		t.Fatal(err)
	}
	if w, err := h.m.ImportWorld(ctx, in.ID, ImportRequest{Folder: "a"}); err != nil || w.Folder != "Plugins 2" {
		t.Fatalf("%v %+v", err, w)
	}
	// Paths cannot leave the unpacked upload.
	if _, err := h.m.ImportWorld(ctx, in.ID, ImportRequest{Folder: "../../../world"}); !errors.Is(err, ErrState) {
		t.Fatalf("escaping: %v", err)
	}
}

func TestWorldImportRefusals(t *testing.T) {
	h := newHarness(t)
	in := h.create(t, nil)
	ctx := context.Background()
	if _, err := h.sendWorld(t, in.ID, map[string]string{"readme.txt": "x"}); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "level.dat") {
		t.Fatalf("no world: %v", err)
	}
	bedrock := string([]byte{10, 0, 0, 0, 4, 0, 0, 0, 10, 0, 0, 0})
	if _, err := h.sendWorld(t, in.ID, map[string]string{"level.dat": bedrock}); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "Bedrock") {
		t.Fatalf("bedrock world: %v", err)
	}
	if _, err := h.m.UploadWorld(ctx, in.ID, "world.rar", 0, nil, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("rar: %v", err)
	}
	ws, err := h.sendWorld(t, in.ID, map[string]string{"a/level.dat": javaLevel("A", "1.21.4"), "b/level.dat": javaLevel("B", "1.21.4")})
	if err != nil || len(ws) != 2 {
		t.Fatalf("two worlds: %v %+v", err, ws)
	}
	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "started", func() bool { return h.starts(in.ID) > 0 && h.state(t, in.ID).Busy == "" })
	if _, err := h.m.ImportWorld(ctx, in.ID, ImportRequest{Folder: "a"}); !errors.Is(err, ErrState) || !strings.Contains(err.Error(), "stop") {
		t.Fatalf("running: %v", err)
	}
}

func TestWorldDownload(t *testing.T) {
	h := newHarness(t)
	in := h.create(t, nil)
	ctx := context.Background()
	h.writeFile(t, in.ID, "world/level.dat", javaLevel("world", "1.21.4"))
	h.writeFile(t, in.ID, "world_nether/DIM-1/region/a", "nether")
	name, fetch, err := h.m.PackWorld(ctx, in.ID, "world")
	if err != nil || name != "world.zip" {
		t.Fatal(name, err)
	}
	var b bytes.Buffer
	if err := fetch(ctx, &b); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	if all := strings.Join(names, ","); !strings.Contains(all, "world/level.dat") || !strings.Contains(all, "world_nether/DIM-1/region/a") {
		t.Fatal(all)
	}
	if left, _ := h.m.ListFiles(ctx, in.ID, worldsWork); len(left) != 0 {
		t.Fatalf("left %+v", left)
	}
	if _, _, err := h.m.PackWorld(ctx, in.ID, "logs"); !errors.Is(err, ErrFileMissing) {
		t.Fatalf("not a world: %v", err)
	}
}

func TestUpdateAllMods(t *testing.T) {
	h, src, id := modHarness(t)
	ctx := context.Background()
	src.versions["off"] = []mods.Version{ver("off", "O1", "off.jar", 1)}
	src.versions["bad"] = []mods.Version{ver("bad", "B1", "bad-1.jar", 1)}
	for p, v := range map[string]string{"lith": "L1", "off": "O1", "bad": "B1"} {
		if _, err := h.m.InstallMod(ctx, id, mods.Modrinth, p, v, "admin"); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.m.SetModEnabled(ctx, id, "off.jar", false); err != nil {
		t.Fatal(err)
	}
	if l, err := h.m.ModUpdates(ctx, id, false); err != nil || len(l.Updates) != 1 {
		t.Fatalf("%v %+v", err, l)
	}
	src.versions["off"] = append([]mods.Version{ver("off", "O2", "off.jar", 3)}, src.versions["off"]...)
	bad := ver("bad", "B2", "bad-2.jar", 3)
	bad.File.URL = "https://example.org/bad.jar"
	src.versions["bad"] = append([]mods.Version{bad}, src.versions["bad"]...)
	// Remembered until asked again.
	if l, _ := h.m.ModUpdates(ctx, id, false); len(l.Updates) != 1 {
		t.Fatalf("asked again: %+v", l)
	}
	done, failed, err := h.m.UpdateAllMods(ctx, id, "admin")
	if err != nil || len(done) != 3 || len(failed) != 1 || failed["bad-1.jar"] == "" {
		t.Fatalf("%v %+v %v", err, done, failed)
	}
	_, list, err := h.m.Mods(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range list {
		want := map[string]string{"lith": "L2", "off": "O2", "bad": "B1", "fapi": "F1"}[m.ProjectID]
		if m.VersionID != want || m.Enabled != (m.ProjectID != "off") {
			t.Errorf("%+v", m)
		}
	}
	if h.agent.file(id, "mods/off.jar") != "" {
		t.Error("an update turned a mod on")
	}
}
