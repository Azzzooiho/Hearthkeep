// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/players"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	builtin "github.com/azzzooiho/hearthkeep/templates"
)

func fakeAccounts(t *testing.T) *players.Lookup {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/minecraft/profile/lookup/name/notch":
			_, _ = w.Write([]byte(`{"id":"069a79f444e94726a5befca90e38aaf5","name":"Notch"}`))
		case "/v2/xbox/xuid/Tim 203":
			_, _ = w.Write([]byte(`{"xuid":2533274793149236}`))
		case "/minecraft/profile/lookup/name/down":
			http.Error(w, "", http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return &players.Lookup{Java: srv.URL, Xbox: srv.URL, HTTP: srv.Client()}
}

func (h *harness) person(t *testing.T, id, name string) *Person {
	t.Helper()
	p, err := h.m.People(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	for i := range p.Players {
		if p.Players[i].Name == name {
			return &p.Players[i]
		}
	}
	return nil
}

func TestJavaPlayers(t *testing.T) {
	h := newHarness(t, func(d *Deps) { d.Accounts = fakeAccounts(t) })
	id := h.create(t, nil).ID
	ctx := context.Background()
	act := func(action, name, edition string) error {
		_, err := h.m.PlayerAction(ctx, id, PlayerRequest{Action: action, Name: name, Edition: edition})
		return err
	}

	// ---- stopped: the lists are edited in the server's own format ----
	for _, a := range []string{ActionAllow, "op", "ban"} {
		if err := act(a, "notch", EditionJava); err != nil {
			t.Fatalf("%s: %v", a, err)
		}
	}
	p := h.person(t, id, "Notch")
	if p == nil || !p.Allowed || !p.Operator || !p.IsBanned || p.AccountID != "069a79f4-44e9-4726-a5be-fca90e38aaf5" {
		t.Fatalf("person: %+v", p)
	}
	var ops []map[string]any
	if err := json.Unmarshal([]byte(h.agent.file(id, "ops.json")), &ops); err != nil || len(ops) != 1 || ops[0]["level"] != float64(4) {
		t.Fatalf("ops.json: %v %v", ops, err)
	}
	// The same player in other letters is not added twice.
	if err := act(ActionAllow, "NOTCH", EditionJava); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(h.agent.file(id, "whitelist.json"), "uuid"); n != 1 {
		t.Fatalf("%d entries", n)
	}
	if err := act("kick", "Notch", ""); !errors.Is(err, ErrState) {
		t.Errorf("kick while stopped: %v", err)
	}
	for _, a := range []string{ActionDisallow, "deop", "unban"} {
		if err := act(a, "Notch", ""); err != nil {
			t.Fatalf("%s: %v", a, err)
		}
	}
	if p := h.person(t, id, "Notch"); p != nil {
		t.Errorf("still listed: %+v", p)
	}

	// ---- names that do not work ----
	if err := act(ActionAllow, "typo", EditionJava); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "typo") {
		t.Errorf("unknown name: %v", err)
	}
	if err := act(ActionAllow, "down", EditionJava); !errors.Is(err, ErrLookup) {
		t.Errorf("site down: %v", err)
	}
	// A player the server remembers needs no website.
	h.writeFile(t, id, "usercache.json", `[{"name":"Down","uuid":"11111111-2222-3333-4444-555555555555","expiresOn":"x"}]`)
	if err := act(ActionAllow, "down", EditionJava); err != nil {
		t.Errorf("known player: %v", err)
	}
	// Bedrock players get Floodgate's ID.
	if err := act(ActionAllow, "Tim 203", EditionBedrock); err != nil {
		t.Fatal(err)
	}
	if p := h.person(t, id, ".Tim_203"); p == nil || p.AccountID != "00000000-0000-0000-0009-0000002a0334" {
		t.Errorf("bedrock: %+v", p)
	}
	// Without account checks, IDs come from the name.
	if err := h.store.SetSettings(ctx, id, map[string]any{"online_mode": false}); err != nil {
		t.Fatal(err)
	}
	if err := act(ActionAllow, "Steve", EditionJava); err != nil {
		t.Fatal(err)
	}
	if p := h.person(t, id, "Steve"); p == nil || p.AccountID != players.OfflineID("Steve") {
		t.Errorf("offline: %+v", p)
	}

	// ---- running: commands, and the list is read again ----
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, id, StateRunning)
	eventually(t, "players", func() bool { p := h.m.Players(id); return p != nil && p.Online == 2 })
	h.m.trackPlayers(ctx, id)
	if p := h.person(t, id, "Alex"); p == nil || !p.Online || p.LastSeen.IsZero() {
		t.Fatalf("online: %+v", p)
	}
	if err := act("kick", "Alex", ""); err != nil {
		t.Fatal(err)
	}
	if got := h.rcons(id); !slices.Equal(got, []string{"kick Alex"}) {
		t.Errorf("commands: %q", got)
	}
	if err := act(ActionDisallow, "Steve", ""); err != nil {
		t.Fatal(err)
	}
	h.agent.mu.Lock()
	in := slices.Clone(h.agent.inputs[id])
	h.agent.mu.Unlock()
	if !slices.Contains(in, "whitelist reload") {
		t.Errorf("inputs: %q", in)
	}
	// Nothing typed as a name reaches the console as anything but a name.
	for _, n := range []string{"@a", "Alex\nop Mallory", "Alex op Mallory", "Alex;stop", "-x", "", "Al\"ex", "{{.Secrets.rcon}}"} {
		for _, a := range []string{"kick", "op", "ban"} {
			if err := act(a, n, ""); !errors.Is(err, ErrInvalid) {
				t.Errorf("%s %q: %v", a, n, err)
			}
		}
	}
	if got := h.rcons(id); len(got) != 1 {
		t.Errorf("commands: %q", got)
	}
}

func TestPlayerCommandsAreSafe(t *testing.T) {
	reg, err := templates.Load(builtin.FS(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	be, _ := reg.Get("minecraft-bedrock")
	if got, err := playerCommandLine(be, PlayerRequest{Action: "kick", Name: "Steve Two"}); err != nil || got != `kick "Steve Two"` {
		t.Errorf("%q %v", got, err)
	}
	ark, _ := reg.Get("ark-survival-ascended")
	// The name is whatever the player chose; only the ID is used.
	if got, err := playerCommandLine(ark, PlayerRequest{Action: "ban", Name: `x" | DoExit`, AccountID: "0002abcdef0123456789abcdef012345"}); err != nil || got != "BanPlayer 0002abcdef0123456789abcdef012345" {
		t.Errorf("%q %v", got, err)
	}
	for _, r := range []PlayerRequest{{Name: `a" "b`}, {Name: "a\nstop"}, {Name: "@e"}} {
		r.Action = "kick"
		if got, err := playerCommandLine(be, r); err == nil {
			t.Errorf("%q accepted: %s", r.Name, got)
		}
	}
	for _, id := range []string{"", "1 | DoExit", "12345678\nDoExit"} {
		if got, err := playerCommandLine(ark, PlayerRequest{Action: "kick", AccountID: id}); err == nil {
			t.Errorf("%q accepted: %s", id, got)
		}
	}
	// A careless template cannot open the door either.
	if checkInCommand("a\nb", `(?s)^.*$`) || checkInCommand("a;b", `^.*$`) {
		t.Error("control characters or separators accepted")
	}
}

func bridgeHarness(t *testing.T) (*harness, *fakeSource, *fakeSource, string) {
	modrinth := &fakeSource{name: mods.Modrinth, versions: map[string][]mods.Version{
		"wKkoqHrH": {ver("wKkoqHrH", "G1", "Geyser-Spigot.jar", 1)},
		"P1OZGk5p": {ver("P1OZGk5p", "V1", "ViaVersion.jar", 1)},
	}}
	fg := ver("floodgate", "2-b1", "floodgate-spigot.jar", 1)
	fg.Source, fg.File.URL = mods.GeyserMC, "https://download.geysermc.org/v2/x"
	geyser := &fakeSource{name: mods.GeyserMC, versions: map[string][]mods.Version{"floodgate": {fg}}}
	h := newHarness(t, func(d *Deps) {
		d.Mods = map[string]mods.Source{mods.Modrinth: modrinth, mods.GeyserMC: geyser}
		d.Accounts = fakeAccounts(t)
		d.Addresses = func(context.Context) []string { return []string{"192.168.1.20", "8.8.4.4"} }
	})
	id := h.create(t, map[string]int{"game": freePort(t)}).ID
	if err := h.store.SetInstalled(context.Background(), id, map[string]string{"flavor": "paper", "version": "26.1.2", "java": "25", "launch": "-jar server.jar"}); err != nil {
		t.Fatal(err)
	}
	return h, modrinth, geyser, id
}

func TestBridge(t *testing.T) {
	h, _, geyser, id := bridgeHarness(t)
	ctx := context.Background()
	st, err := h.m.Bridge(ctx, id)
	if err != nil || !st.Supported || st.Enabled {
		t.Fatalf("before: %+v %v", st, err)
	}
	// Nothing changes when one of the add-ons has no version yet.
	keep := geyser.versions["floodgate"]
	geyser.versions["floodgate"] = nil
	if err := h.m.SetBridge(ctx, id, true, "admin"); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "Floodgate") {
		t.Fatalf("no version: %v", err)
	}
	if _, l, _ := h.m.Mods(ctx, id); len(l) != 0 {
		t.Fatalf("left behind: %+v", l)
	}
	geyser.versions["floodgate"] = keep

	if err := h.m.SetBridge(ctx, id, true, "admin"); err != nil {
		t.Fatal(err)
	}
	st, err = h.m.Bridge(ctx, id)
	if err != nil || !st.Enabled || len(st.Ports) != 2 || len(st.Missing) != 0 {
		t.Fatalf("on: %+v %v", st, err)
	}
	tcp, udp := st.Ports[0], st.Ports[1]
	if tcp.Protocol != "tcp" || udp.Protocol != "udp" || tcp.Port < 19132 {
		t.Fatalf("ports: %+v", st.Ports)
	}
	g, _, err := h.m.JoinGuides(ctx, id, "play.example.org", nil)
	if err != nil || len(g) != 3 || g[1].Port != tcp.Port || g[1].Host != "play.example.org" {
		t.Fatalf("guides: %+v %v", g, err)
	}
	// The other ports can still be changed, and this one stays.
	ps, err := h.m.SetPorts(ctx, id, map[string]int{"bedrock": st.Ports[0].Port + 1000})
	if err != nil || !slices.ContainsFunc(ps, func(p store.Port) bool { return p.Name == "bedrock" && p.Port == tcp.Port+1000 }) {
		t.Fatalf("ports: %+v %v", ps, err)
	}
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, id, StateRunning)
	h.agent.mu.Lock()
	cmd := strings.Join(h.agent.specs[id].GetCommand(), " ")
	h.agent.mu.Unlock()
	want := fmt.Sprintf("-DgeyserTransport=nethernet -DgeyserUdpPort=%d -DgeyserWebrtcPort=%d -DgeyserAdvertiseAddresses=192.168.1.20,8.8.4.4 ", tcp.Port+1000, udp.Port)
	if !strings.Contains(cmd, want) {
		t.Errorf("command: %s", cmd)
	}
	if !strings.Contains(h.agent.file(id, "server.properties"), "enforce-secure-profile=false") {
		t.Error("Bedrock players could not chat")
	}
	if err := h.m.SetBridge(ctx, id, false, "admin"); !errors.Is(err, ErrState) {
		t.Fatalf("while running: %v", err)
	}
	if err := h.m.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, id, StateStopped)

	// A copy lets them in too, on its own port.
	c, err := h.m.Clone(ctx, id, "", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if cs, err := h.m.Bridge(ctx, c.ID); err != nil || !cs.Enabled || cs.Ports[0].Port == tcp.Port+1000 {
		t.Errorf("clone: %+v %v", cs, err)
	}
	if err := h.m.SetBridge(ctx, id, false, "admin"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.agent.file(id, "server.properties"), "enforce-secure-profile=true") {
		t.Error("chat signing stayed off")
	}
	if st, _ := h.m.Bridge(ctx, id); st.Enabled {
		t.Errorf("off: %+v", st)
	}
	if _, l, _ := h.m.Mods(ctx, id); len(l) != 0 {
		t.Errorf("add-ons left: %+v", l)
	}
	if _, err := h.m.SetPorts(ctx, id, map[string]int{"bedrock": 20000}); !errors.Is(err, ErrInvalid) {
		t.Errorf("port without the bridge: %v", err)
	}
}

// Every built-in game explains how to join, and never shows the password.
func TestJoinGuides(t *testing.T) {
	reg, err := templates.Load(builtin.FS(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	ctx := context.Background()
	for _, tpl := range reg.All() {
		in := store.Instance{ID: "x" + strings.ReplaceAll(tpl.ID, "-", "")[:8], Name: "X", TemplateID: tpl.ID, NodeID: "local", Settings: map[string]any{}, Install: map[string]string{}}
		in.ID += string(rune('a' + len(tpl.ID)%26))
		for i, p := range tpl.Ports {
			if !p.Optional {
				in.Ports = append(in.Ports, store.Port{Name: p.Name, Protocol: p.Protocol, Port: 30000 + len(tpl.ID)*20 + i, Public: p.Public})
			}
		}
		if tpl.Join == nil {
			t.Errorf("%s has no join guide", tpl.ID)
			continue
		}
		if k := tpl.Join.PasswordSetting; k != "" {
			in.Settings[k] = "hunter2-secret"
		}
		if err := h.store.CreateInstance(ctx, in); err != nil {
			t.Fatal(tpl.ID, err)
		}
		g, pw, err := h.m.JoinGuides(ctx, in.ID, "play.example.org", nil)
		if err != nil || len(g) == 0 {
			t.Fatalf("%s: %+v %v", tpl.ID, g, err)
		}
		if pw != (tpl.Join.PasswordSetting != "") {
			t.Errorf("%s: password %v", tpl.ID, pw)
		}
		b, _ := json.Marshal(g)
		if strings.Contains(string(b), "hunter2") || strings.Contains(string(b), "no value") {
			t.Errorf("%s: %s", tpl.ID, b)
		}
	}
}
