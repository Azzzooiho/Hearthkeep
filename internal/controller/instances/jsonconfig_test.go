// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/configfmt/textenc"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	builtin "github.com/azzzooiho/hearthkeep/templates"
)

// jsonTemplate stores settings in a UTF-16 JSON file that the game owns
// while it runs, like ACC and ARK.
const jsonTemplate = `apiVersion: hearthkeep/v1
id: jsoncfg
name: JSON config
summary: test
category: Test
installer: manual
upload:
  instructions: none needed
runtime:
  image: debian:bookworm-slim
console:
  input: none
ports:
  - {name: game, label: Game, protocol: udp, default: 9231, public: true}
configFiles:
  - path: cfg/settings.json
    format: json
    encoding: utf16le
    lockedWhileRunning: true
    managed:
      udpPort: "{{ .Ports.game }}"
settings:
  - {key: server_name, label: Server name, group: Server, type: string, default: My server, target: {file: cfg/settings.json, key: serverName}}
  - {key: slots, label: Car slots, group: Server, type: int, default: 30, target: {file: cfg/settings.json, key: maxCarSlots}}
  - {key: locked, label: Race locked, group: Server, type: bool, default: true, target: {file: cfg/settings.json, key: isRaceLocked}}
start:
  command: ./server
lifecycle:
  ready: 'Server started'
  stop: {}
`

func TestJSONConfigInUTF16AndLockedWhileRunning(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "jsoncfg"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "jsoncfg", "template.yaml"), []byte(jsonTemplate), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := templates.Load(builtin.FS(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, func(d *Deps) { d.Templates = reg })
	h.agent.readyLine = "Server started"
	ctx := context.Background()
	port := freePort(t)
	in, err := h.m.Create(ctx, CreateInput{Name: "Race", TemplateID: "jsoncfg", By: "admin", Ports: map[string]int{"game": port}})
	if err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateStopped)

	path := filepath.Join(h.agent.dir, in.ID, "cfg", "settings.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	enc, text, err := textenc.Detect(raw)
	if err != nil || enc != textenc.UTF16LE {
		t.Fatalf("encoding %s, %v", enc, err)
	}
	for _, want := range []string{`"serverName": "My server"`, `"maxCarSlots": 30`, `"isRaceLocked": true`, `"udpPort": ` + strconv.Itoa(port)} {
		if !bytes.Contains(text, []byte(want)) {
			t.Fatalf("missing %s in\n%s", want, text)
		}
	}

	// The editor shows UTF-8 text and saves back in UTF-16.
	tf, err := h.m.ReadText(ctx, in.ID, "cfg/settings.json")
	if err != nil || tf.Encoding != "utf16le" || !strings.Contains(tf.Content, "My server") {
		t.Fatalf("read: %+v %v", tf, err)
	}
	edited := strings.Replace(tf.Content, "My server", "Edited", 1)
	if _, err := h.m.WriteText(ctx, in.ID, "cfg/settings.json", edited, tf.Hash); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	if !bytes.HasPrefix(raw, []byte{0xFF, 0xFE}) {
		t.Fatalf("saved without the UTF-16 BOM: % x", raw[:4])
	}
	s, err := h.m.Settings(ctx, in.ID)
	if err != nil || s.Values["server_name"] != "Edited" {
		t.Fatalf("settings: %v %v", s.Values, err)
	}

	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateRunning)
	if _, err := h.m.SaveSettings(ctx, in.ID, map[string]any{"slots": 20}); !errors.Is(err, ErrState) {
		t.Fatalf("changed a locked file while running: %v", err)
	}
	if _, err := h.m.WriteText(ctx, in.ID, "cfg/settings.json", edited, ""); !errors.Is(err, ErrState) {
		t.Fatalf("edited a locked file while running: %v", err)
	}
	if err := h.m.Stop(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateStopped)
	if _, err := h.m.SaveSettings(ctx, in.ID, map[string]any{"slots": 20, "locked": false}); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	_, text, _ = textenc.Detect(raw)
	if !bytes.Contains(text, []byte(`"maxCarSlots": 20`)) || !bytes.Contains(text, []byte(`"isRaceLocked": false`)) {
		t.Fatalf("not saved:\n%s", text)
	}
}
