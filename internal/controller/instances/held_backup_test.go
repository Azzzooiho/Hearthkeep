// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/azzzooiho/free-amp/internal/controller/store"
	"github.com/azzzooiho/free-amp/internal/controller/templates"
	agentv1 "github.com/azzzooiho/free-amp/internal/gen/hearthkeep/agent/v1"
	builtin "github.com/azzzooiho/free-amp/templates"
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
