// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	builtin "github.com/azzzooiho/hearthkeep/templates"
)

// fakeSteam is a pretend SteamCMD task.
type fakeSteam struct {
	req   *agentv1.RunTaskRequest
	input chan string
	sent  []string
}

func (f *fakeAgent) steam() *fakeSteam {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.steamTask == nil {
		f.steamTask = &fakeSteam{input: make(chan string, 20)}
	}
	return f.steamTask
}

func (f *fakeAgent) RunTask(ctx context.Context, req *connect.Request[agentv1.RunTaskRequest], stream *connect.ServerStream[agentv1.RunTaskResponse]) error {
	s := f.steam()
	f.mu.Lock()
	s.req = req.Msg
	f.mu.Unlock()
	out := func(lines ...string) error {
		ls := make([]*agentv1.ConsoleLine, len(lines))
		for i, l := range lines {
			for _, r := range req.Msg.GetRedact() {
				l = strings.ReplaceAll(l, r, "********")
			}
			ls[i] = &agentv1.ConsoleLine{Text: l}
		}
		return stream.Send(&agentv1.RunTaskResponse{Lines: ls})
	}
	if err := out("Loading Steam API...OK", "Steam>"); err != nil {
		return err
	}
	for {
		var cmd string
		select {
		case cmd = <-s.input:
		case <-ctx.Done():
			return ctx.Err()
		}
		f.mu.Lock()
		s.sent = append(s.sent, cmd)
		f.mu.Unlock()
		var err error
		switch {
		case strings.HasPrefix(cmd, "login "):
			err = out("This computer has not been authenticated for your account using Steam Guard.", "Steam Guard code:")
		case cmd == "ABCDE":
			err = out("Waiting for user info...OK", "Steam>")
		case strings.HasPrefix(cmd, "app_update 1430110"):
			if werr := os.MkdirAll(filepath.Join(f.dir, req.Msg.GetInstanceId(), "server"), 0o750); werr != nil {
				return werr
			}
			for _, n := range []string{"server/accServer.exe", "server/steamclient64.dll"} {
				if werr := os.WriteFile(filepath.Join(f.dir, req.Msg.GetInstanceId(), n), []byte("x"), 0o600); werr != nil {
					return werr
				}
			}
			err = out("Success! App '1430110' fully installed.")
		case cmd == "quit":
			return stream.Send(&agentv1.RunTaskResponse{Done: true})
		}
		if err != nil {
			return err
		}
	}
}

func (f *fakeAgent) SendTaskInput(_ context.Context, req *connect.Request[agentv1.SendTaskInputRequest]) (*connect.Response[agentv1.SendTaskInputResponse], error) {
	f.steam().input <- req.Msg.GetData()
	return connect.NewResponse(&agentv1.SendTaskInputResponse{}), nil
}

const steamTemplate = `apiVersion: hearthkeep/v1
id: steamgame
name: Steam game
summary: test
category: Test
installer: steamcmd
steam:
  app: 1430110
  platform: windows
  accountSetting: steam_account
  remove: [server/steamclient64.dll]
upload:
  instructions: Copy the server folder.
  requires: [server/accServer.exe]
runtime:
  image: debian:bookworm-slim
console:
  input: none
settings:
  - {key: steam_account, label: Steam account, group: Install, type: steamAccount}
start:
  command: ./server
lifecycle:
  ready: 'Server started'
  stop: {}
`

func TestSteamInstallWithGuardCode(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "steamgame"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "steamgame", "template.yaml"), []byte(steamTemplate), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := templates.Load(builtin.FS(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, func(d *Deps) { d.Templates = reg })
	ctx := context.Background()

	// No account chosen and nothing uploaded: the install explains what to do.
	in, err := h.m.Create(ctx, CreateInput{Name: "Race", TemplateID: "steamgame", By: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateInstallFailed)
	if msg := h.state(t, in.ID).Message; !strings.Contains(msg, "Choose a Steam account") {
		t.Fatalf("message %q", msg)
	}

	acct, err := h.store.CreateSteamAccount(ctx, "racer", "admin", func(id int64) ([]byte, error) {
		return h.m.d.Box.Seal([]byte("s3cret pw"), store.SteamAAD(id))
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.SaveSettings(ctx, in.ID, map[string]any{"steam_account": "1"}); err != nil {
		t.Fatal(err)
	}
	if err := h.m.Install(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Steam Guard prompt", func() bool { return h.state(t, in.ID).Prompt != nil })
	if p := h.state(t, in.ID).Prompt; p.Kind != PromptSteamGuard {
		t.Fatalf("prompt %+v", p)
	}
	if err := h.m.AnswerPrompt(ctx, in.ID, " ABCDE "); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateStopped)

	s := h.agent.steam()
	h.agent.mu.Lock()
	req, sent := s.req, append([]string(nil), s.sent...)
	h.agent.mu.Unlock()
	if req.GetSteamProfile() != "acct-1" || !req.GetStdin() || len(req.GetRedact()) != 1 || req.GetRedact()[0] != "s3cret pw" {
		t.Fatalf("task %+v", req)
	}
	want := []string{"@sSteamCmdForcePlatformType windows", "force_install_dir /data", `login racer "s3cret pw"`, "ABCDE", "app_update 1430110", "quit"}
	if strings.Join(sent, "|") != strings.Join(want, "|") {
		t.Fatalf("sent %q", sent)
	}
	if _, err := os.Stat(h.agent.path(in.ID, "server/steamclient64.dll")); !os.IsNotExist(err) {
		t.Fatalf("steamclient64.dll was not removed: %v", err)
	}
	got, _ := h.store.SteamAccount(ctx, acct.ID)
	if got.LastUsedAt == nil {
		t.Fatal("account use was not recorded")
	}
	inst, _ := h.m.Get(ctx, in.ID)
	if inst.Install["steamApp"] != "1430110" {
		t.Fatalf("install %v", inst.Install)
	}
	for _, l := range h.agent.console[in.ID] {
		if strings.Contains(l.GetText(), "s3cret") {
			t.Fatalf("password in console: %q", l.GetText())
		}
	}
	if err := h.m.AnswerPrompt(ctx, in.ID, "X"); err == nil {
		t.Fatal("answer accepted with no question")
	}
}

func TestACCTemplateWithUploadedFiles(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	tcp, udp := freePort(t), freePort(t)
	in, err := h.m.Create(ctx, CreateInput{Name: "GT3", TemplateID: "assetto-corsa-competizione", By: "admin",
		Ports: map[string]int{"tcp": tcp, "udp": udp}})
	if err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateInstallFailed)
	if err := os.MkdirAll(h.agent.path(in.ID, "server"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.agent.path(in.ID, "server/accServer.exe"), []byte("MZ"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.m.Install(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateStopped)

	read := func(p string) string {
		raw, err := os.ReadFile(h.agent.path(in.ID, p))
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) < 2 || raw[0] != 0xFF || raw[1] != 0xFE {
			t.Fatalf("%s is not UTF-16 LE with a BOM", p)
		}
		tf, err := h.m.ReadText(ctx, in.ID, p)
		if err != nil {
			t.Fatal(err)
		}
		return tf.Content
	}
	conf := read("server/cfg/configuration.json")
	settings := read("server/cfg/settings.json")
	event := read("server/cfg/event.json")
	for _, want := range []string{`"tcpPort": ` + itoa(tcp), `"udpPort": ` + itoa(udp), `"registerToLobby": 1`} {
		if !strings.Contains(conf, want) {
			t.Fatalf("configuration.json misses %s:\n%s", want, conf)
		}
	}
	for _, want := range []string{`"ignorePrematureDisconnects": 0`, `"isRaceLocked": 1`, `"allowAutoDQ": 0`} {
		if !strings.Contains(settings, want) {
			t.Fatalf("settings.json misses %s:\n%s", want, settings)
		}
	}
	if strings.Contains(settings, `"adminPassword": ""`) {
		t.Fatal("no admin password was set")
	}
	if !strings.Contains(event, `"sessionDurationMinutes": 20`) {
		t.Fatalf("event.json:\n%s", event)
	}
	if _, err := h.m.SaveSettings(ctx, in.ID, map[string]any{"race_minutes": 45, "race_locked": false, "rain": 0.4}); err != nil {
		t.Fatal(err)
	}
	event, settings = read("server/cfg/event.json"), read("server/cfg/settings.json")
	if !strings.Contains(event, `"sessionDurationMinutes": 45`) || !strings.Contains(event, `"rain": 0.4`) || !strings.Contains(settings, `"isRaceLocked": 0`) {
		t.Fatalf("after save:\n%s\n%s", event, settings)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func (f *fakeAgent) path(id, p string) string { return filepath.Join(f.dir, id, p) }
