// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	builtin "github.com/azzzooiho/hearthkeep/templates"
)

// heldTemplate behaves like Bedrock: no RCON, saving is held and the game
// lists which files to copy.
const heldTemplate = `apiVersion: hearthkeep/v1
id: held
name: Held saves
summary: test
category: Test
installer: manual
upload:
  instructions: none needed
runtime:
  image: debian:bookworm-slim
console:
  input: stdin
ports:
  - {name: game, label: Game, protocol: udp, default: 19132, public: true}
start:
  command: ./server
lifecycle:
  ready: 'Server started\.'
  stop: {command: stop}
  save:
    disable: save hold
    enable: save resume
    query:
      command: save query
      ready: 'Data saved\. Files are now ready to be copied\.'
      dir: worlds
players:
  log:
    join: 'Player connected: (?P<name>.+?), xuid: (?P<id>\d*)'
    leave: 'Player disconnected: (?P<name>.+?), xuid: (?P<id>\d*)'
`

func TestHeldSaveBackupAndLogPlayers(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "held"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "held", "template.yaml"), []byte(heldTemplate), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := templates.Load(builtin.FS(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, func(d *Deps) { d.Templates = reg })
	h.agent.readyLine = "[INFO] Server started."
	queries := 0
	h.agent.onInput = func(id, l string) {
		if l != "save query" {
			return
		}
		// The first answer says to wait, like a real server still saving.
		queries++
		if queries == 1 {
			h.agent.addLines(id, line(agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT, "A previous save has not been completed."))
			return
		}
		h.agent.addLines(id,
			line(agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT, "Data saved. Files are now ready to be copied."),
			line(agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT, "w/db/000005.ldb:4, w/level.dat:3"))
	}
	ctx := context.Background()
	in, err := h.m.Create(ctx, CreateInput{Name: "Bed", TemplateID: "held", By: "admin", Ports: map[string]int{"game": freePort(t)}})
	if err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateStopped)
	h.writeFile(t, in.ID, "worlds/w/db/000005.ldb", "12345678") // still being written: cut to 4
	h.writeFile(t, in.ID, "worlds/w/level.dat", "abc")
	h.writeFile(t, in.ID, "worlds/w/db/000006.log", "not listed") // left out
	h.writeFile(t, in.ID, "allowlist.json", "[]")                 // outside worlds/: copied as usual
	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateRunning)

	// Players come from join and leave lines.
	h.agent.mu.Lock()
	h.agent.addLines(in.ID,
		line(agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT, "[INFO] Player connected: Steve, xuid: 2535"),
		line(agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT, "[INFO] Player connected: Alex, xuid: 2536"),
		line(agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT, "[INFO] Player disconnected: Steve, xuid: 2535, pfid: x"))
	h.agent.mu.Unlock()
	eventually(t, "players", func() bool {
		p := h.m.Players(in.ID)
		return p != nil && p.Online == 1 && slices.Equal(p.Names, []string{"Alex"})
	})
	seen, err := h.store.SeenPlayers(ctx, in.ID, 10)
	if err != nil || len(seen) != 2 {
		t.Fatalf("seen players: %+v, %v", seen, err)
	}

	b, done, err := h.m.Backup(ctx, in.ID, BackupRequest{Kind: store.BackupManual, By: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	h.agent.mu.Lock()
	inputs := slices.Clone(h.agent.inputs[in.ID])
	h.agent.mu.Unlock()
	if inputs[0] != "save hold" || inputs[len(inputs)-1] != "save resume" || queries < 2 {
		t.Fatalf("console input: %v (queries %d)", inputs, queries)
	}

	got := map[string]string{}
	f, err := os.Open(filepath.Join(h.agent.backupsDir, in.ID, b.ID+".tar.zst"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	zr, err := zstd.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	for {
		hd, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(tr)
		got[hd.Name] = string(data)
	}
	if got["worlds/w/db/000005.ldb"] != "1234" || got["worlds/w/level.dat"] != "abc" || got["allowlist.json"] != "[]" {
		t.Fatalf("archive: %v", got)
	}
	if _, ok := got["worlds/w/db/000006.log"]; ok {
		t.Fatal("an unlisted world file was copied")
	}
}

func TestAccessLists(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "held"), 0o750); err != nil {
		t.Fatal(err)
	}
	tpl := heldTemplate + `access:
  allowlist: {path: allowlist.json, reload: allowlist reload}
  permissions: {path: permissions.json, reload: permission reload}
  levels: [visitor, member, operator]
`
	if err := os.WriteFile(filepath.Join(dir, "held", "template.yaml"), []byte(tpl), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := templates.Load(builtin.FS(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, func(d *Deps) { d.Templates = reg })
	h.agent.readyLine = "[INFO] Server started."
	ctx := context.Background()
	in, err := h.m.Create(ctx, CreateInput{Name: "Bed", TemplateID: "held", By: "admin", Ports: map[string]int{"game": freePort(t)}})
	if err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateStopped)

	// Missing files read as empty lists.
	a, err := h.m.Access(ctx, in.ID)
	if err != nil || len(a.Allowlist) != 0 || len(a.Permissions) != 0 {
		t.Fatalf("empty access: %+v, %v", a, err)
	}
	if err := h.m.SetAllowlist(ctx, in.ID, []AllowEntry{{Name: "Steve"}, {Name: "Alex Two#1234", XUID: "2535"}}); err != nil {
		t.Fatal(err)
	}
	if got := h.agent.file(in.ID, "allowlist.json"); !strings.Contains(got, `"name": "Alex Two#1234"`) || !strings.Contains(got, `"xuid": "2535"`) {
		t.Fatalf("allowlist.json:\n%s", got)
	}
	for _, bad := range [][]AllowEntry{{{Name: ""}}, {{Name: "a\"b"}}, {{Name: "x"}, {Name: "X"}}, {{Name: "ok", XUID: "abc"}}} {
		if err := h.m.SetAllowlist(ctx, in.ID, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	for _, bad := range [][]PermissionEntry{{{Permission: "admin", XUID: "1"}}, {{Permission: "member", XUID: ""}}, {{Permission: "member", XUID: "1"}, {Permission: "operator", XUID: "1"}}} {
		if err := h.m.SetPermissions(ctx, in.ID, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}

	// While running, the server is told to reload.
	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateRunning)
	if err := h.m.SetPermissions(ctx, in.ID, []PermissionEntry{{Permission: "operator", XUID: "2535"}}); err != nil {
		t.Fatal(err)
	}
	a, err = h.m.Access(ctx, in.ID)
	if err != nil || len(a.Allowlist) != 2 || len(a.Permissions) != 1 || a.Permissions[0].Permission != "operator" {
		t.Fatalf("access: %+v, %v", a, err)
	}
	h.agent.mu.Lock()
	inputs := slices.Clone(h.agent.inputs[in.ID])
	h.agent.mu.Unlock()
	if !slices.Equal(inputs, []string{"permission reload"}) {
		t.Fatalf("console input: %v", inputs)
	}

	// Games without access files say so.
	java := h.create(t, map[string]int{"game": freePort(t)})
	if _, err := h.m.Access(ctx, java.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("java access: %v", err)
	}
}

func zipOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func manifest(uuid, name, module string) []byte {
	return []byte(`{"format_version":2,"header":{"name":"` + name + `","description":"d","uuid":"` + uuid + `","version":[1,0,0]},"modules":[{"type":"` + module + `","uuid":"00000000-0000-0000-0000-000000000000","version":[1,0,0]}]}`)
}

func TestPacks(t *testing.T) {
	reg, err := templates.Load(builtin.FS(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, func(d *Deps) { d.Templates = reg })
	ctx := context.Background()
	in, err := h.m.Create(ctx, CreateInput{Name: "Bed", TemplateID: "minecraft-bedrock", AcceptEULA: true, By: "admin",
		Ports: map[string]int{"game": freePort(t), "game_udp": freePort(t)}})
	if err != nil {
		t.Fatal(err)
	}
	// The fake agent cannot run the real Bedrock installer; packs only need files.
	const bp, rp = "11111111-2222-3333-4444-555555555555", "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	h.writeFile(t, in.ID, "behavior_packs/vanilla/manifest.json", string(manifest("99999999-2222-3333-4444-555555555555", "Vanilla", "data")))
	addon := zipOf(t, map[string][]byte{
		"Cool BP.mcpack":    zipOf(t, map[string][]byte{"manifest.json": manifest(bp, "Cool Mobs!", "data")}),
		"RP/manifest.json":  manifest(rp, "Cool Textures", "resources"),
		"RP/textures/a.png": []byte("png"),
	})
	h.writeFile(t, in.ID, ".hearthkeep/uploads/cool.mcaddon", string(addon))
	got, err := h.m.InstallPacks(ctx, in.ID, ".hearthkeep/uploads/cool.mcaddon", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("installed: %+v", got)
	}
	if h.agent.file(in.ID, "resource_packs/Cool_Textures-aaaaaaaa/textures/a.png") != "png" {
		t.Fatal("resource pack not in place")
	}
	if h.agent.file(in.ID, ".hearthkeep/uploads/cool.mcaddon") != "" {
		t.Fatal("upload not removed")
	}
	wb := h.agent.file(in.ID, "worlds/Bedrock level/world_behavior_packs.json")
	if !strings.Contains(wb, bp) || !strings.Contains(h.agent.file(in.ID, "worlds/Bedrock level/world_resource_packs.json"), rp) {
		t.Fatalf("world pack lists: %s", wb)
	}

	list, err := h.m.Packs(ctx, in.ID)
	if err != nil || len(list) != 2 || !list[0].Attached {
		t.Fatalf("packs (the game's own must be hidden): %+v, %v", list, err)
	}
	// Installing again replaces, not duplicates.
	h.writeFile(t, in.ID, ".hearthkeep/uploads/again.mcpack", string(zipOf(t, map[string][]byte{"manifest.json": manifest(bp, "Cool Mobs!", "data")})))
	if _, err := h.m.InstallPacks(ctx, in.ID, ".hearthkeep/uploads/again.mcpack", true); err != nil {
		t.Fatal(err)
	}
	if list, _ = h.m.Packs(ctx, in.ID); len(list) != 2 {
		t.Fatalf("after reinstall: %+v", list)
	}
	if strings.Count(h.agent.file(in.ID, "worlds/Bedrock level/world_behavior_packs.json"), bp) != 1 {
		t.Fatal("pack attached twice")
	}

	if _, err := h.m.SetPackAttached(ctx, in.ID, bp, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.agent.file(in.ID, "worlds/Bedrock level/world_behavior_packs.json"), bp) {
		t.Fatal("detach did not work")
	}
	if err := h.m.DeletePack(ctx, in.ID, rp); err != nil {
		t.Fatal(err)
	}
	if list, _ = h.m.Packs(ctx, in.ID); len(list) != 1 || list[0].ID != bp {
		t.Fatalf("after delete: %+v", list)
	}
	if strings.Contains(h.agent.file(in.ID, "worlds/Bedrock level/world_resource_packs.json"), rp) {
		t.Fatal("deleted pack still attached")
	}

	// A skin pack is refused.
	h.writeFile(t, in.ID, ".hearthkeep/uploads/skin.mcpack", string(zipOf(t, map[string][]byte{"manifest.json": manifest("12345678-2222-3333-4444-555555555555", "Skins", "skin_pack")})))
	if _, err := h.m.InstallPacks(ctx, in.ID, ".hearthkeep/uploads/skin.mcpack", true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("skin pack: %v", err)
	}
}
