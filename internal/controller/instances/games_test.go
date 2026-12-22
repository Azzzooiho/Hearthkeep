// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
)

// placed stores a server as if its files were already there.
func (h *harness) placed(t *testing.T, ci CreateInput) store.Instance {
	t.Helper()
	ctx := context.Background()
	tpl, ok := h.m.d.Templates.Get(ci.TemplateID)
	if !ok {
		t.Fatal("no template", ci.TemplateID)
	}
	vals, err := tpl.Apply(tpl.WithDefaults(nil), ci.Settings)
	if err != nil {
		t.Fatal(err)
	}
	ports, err := h.m.allocatePorts(ctx, tpl, ci.Ports)
	if err != nil {
		t.Fatal(err)
	}
	in := store.Instance{ID: newID(), Name: ci.Name, TemplateID: tpl.ID, NodeID: "local", Settings: vals,
		Install: map[string]string{"version": "1"}, InstallState: store.InstallInstalled, Ports: ports}
	sec := map[string]string{}
	for _, s := range tpl.Secrets {
		sec[s.Name] = randomString(s.Length)
	}
	takeSecrets(tpl, in.Settings, sec)
	if in.SecretsEnc, err = h.m.sealSecrets(in.ID, sec); err != nil {
		t.Fatal(err)
	}
	if err := h.m.d.Store.CreateInstance(ctx, in); err != nil {
		t.Fatal(err)
	}
	return in
}

const testKey = "0123abcd-0123-0123-0123-0123456789ab"

// A key the user types in is encrypted, never comes back, and is replaced
// or removed only when asked.
func TestSecretSetting(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	in := h.placed(t, CreateInput{Name: "Cars", TemplateID: "beammp", Settings: map[string]any{"auth_key": testKey}})
	tpl, _ := h.m.d.Templates.Get("beammp")
	check := func(wantSetting, wantSecret string) {
		t.Helper()
		in, err := h.m.Get(ctx, in.ID)
		if err != nil {
			t.Fatal(err)
		}
		if js, _ := json.Marshal(in.Settings); strings.Contains(string(js), "0123") {
			t.Fatalf("the key is in the settings: %s", js)
		}
		sec, err := h.m.openSecrets(in)
		if err != nil {
			t.Fatal(err)
		}
		if in.Settings["auth_key"] != wantSetting || sec["auth_key"] != wantSecret {
			t.Fatalf("setting %q, secret %q", in.Settings["auth_key"], sec["auth_key"])
		}
		fillSecrets(tpl, sec)
		rc := renderContext(in, in.Settings, sec)
		if got, err := templates.Render(tpl.Runtime.Env["BEAMMP_AUTH_KEY"], rc); err != nil || got != wantSecret {
			t.Fatalf("the game gets %q, %v", got, err)
		}
	}
	set := func(m map[string]any) error {
		_, err := h.m.SaveSettings(ctx, in.ID, m)
		return err
	}
	check(templates.SecretSet, testKey)
	// The form sends the dots back when only something else changed.
	if err := set(map[string]any{"auth_key": templates.SecretSet, "max_cars": 3}); err != nil {
		t.Fatal(err)
	}
	check(templates.SecretSet, testKey)
	if err := set(map[string]any{"auth_key": "too-short-0123"}); err == nil || strings.Contains(err.Error(), "0123") {
		t.Fatalf("bad key: %v", err)
	}
	other := strings.Replace(testKey, "ab", "cd", 1)
	if err := set(map[string]any{"auth_key": other}); err != nil {
		t.Fatal(err)
	}
	check(templates.SecretSet, other)
	if err := set(map[string]any{"auth_key": ""}); err != nil {
		t.Fatal(err)
	}
	check("", "")
	// Dots without a stored key are not a key.
	if err := set(map[string]any{"auth_key": templates.SecretSet}); err != nil {
		t.Fatal(err)
	}
	check("", "")
}

func TestLinkedPorts(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	num := func(ps []store.Port) map[string]int {
		m := map[string]int{}
		for _, p := range ps {
			m[p.Name] = p.Port
		}
		return m
	}
	a := h.placed(t, CreateInput{Name: "A", TemplateID: "valheim"})
	pa := num(a.Ports)
	if pa["query"] != pa["game"]+1 {
		t.Fatalf("ports %v", pa)
	}
	// The next server must skip both of the first one's ports.
	b := h.placed(t, CreateInput{Name: "B", TemplateID: "valheim"})
	if pb := num(b.Ports); pb["game"] < pa["game"]+2 || pb["query"] != pb["game"]+1 {
		t.Fatalf("a %v, b %v", pa, pb)
	}
	// Asking for a port whose partner is taken says which one.
	tpl, _ := h.m.d.Templates.Get("valheim")
	_, err := h.m.allocatePorts(ctx, tpl, map[string]int{"game": pa["game"] - 1})
	var pc *PortConflictError
	if !errors.As(err, &pc) || len(pc.Conflicts) != 1 || pc.Conflicts[0].Name != "query" || pc.Conflicts[0].UsedBy != a.ID {
		t.Fatalf("conflict: %v", err)
	}
	if _, err := h.m.allocatePorts(ctx, tpl, map[string]int{"game": 65535}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no room for the second port: %v", err)
	}
	// Changing the first moves the second, whatever was asked for it.
	ps, err := h.m.SetPorts(ctx, a.ID, map[string]int{"game": 31000, "query": 40000})
	if err != nil || num(ps)["query"] != 31001 {
		t.Fatalf("%v %v", ps, err)
	}
}

// Lines printed by the real servers (see each template's sources).
func TestNewGamesReadTheirLogs(t *testing.T) {
	h := newHarness(t)
	for id, c := range map[string]struct{ ready, join, leave, name, notJoin string }{
		"terraria": {": Server started", "Bob the 2nd has joined.", "Bob the 2nd has left.", "Bob the 2nd", "<Bob> Eve has joined."},
		"beammp": {"[22/12/26 18:48:14] [INFO] ALL SYSTEMS STARTED SUCCESSFULLY, EVERYTHING IS OKAY",
			"[22/12/26 18:48:14] [INFO] Bob : Connected", "[22/12/26 18:48:14] [INFO] Bob Connection Terminated", "Bob",
			"[22/12/26 18:48:14] [CHAT] (0) <Bob> [INFO] Eve : Connected"},
		"valheim": {"12/22/2026 10:00:00: Game server connected", "12/22/2026 10:00:00: Got character ZDOID from Bob B : 12:1", "", "Bob B", "Got connection"},
	} {
		tpl, _ := h.m.d.Templates.Get(id)
		if !regexp.MustCompile(tpl.Lifecycle.Ready).MatchString(c.ready) {
			t.Errorf("%s: ready", id)
		}
		pl := newPlayerLog(tpl, tpl.WithDefaults(nil))
		if ev := pl.line(c.notJoin); ev != nil {
			t.Errorf("%s: %q gave %+v", id, c.notJoin, ev)
		}
		if ev := pl.line(c.join); ev == nil || !ev.joined || ev.name != c.name {
			t.Errorf("%s: join %+v", id, ev)
		}
		if c.leave == "" {
			continue
		}
		if ev := pl.line(c.leave); ev == nil || ev.joined || ev.name != c.name {
			t.Errorf("%s: leave %+v", id, ev)
		}
	}
	tpl, _ := h.m.d.Templates.Get("palworld")
	out := "name,playeruid,steamid\nBob, Jr,0123456789ABCDEF0123456789ABCDEF,steam_76561190000000000\n"
	m := regexp.MustCompile("(?m)" + tpl.Players.Each).FindStringSubmatch(out)
	if m == nil || m[1] != "Bob, Jr" || m[2] != "steam_76561190000000000" {
		t.Errorf("palworld: %q", m)
	}
}

// What the panel writes and runs for the two Steam games, whose servers are
// too big to run in every test.
func TestSteamGameStart(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	words := func(in store.Instance) []string {
		t.Helper()
		tpl, err := h.m.Template(in)
		if err != nil {
			t.Fatal(err)
		}
		sec, err := h.m.openSecrets(in)
		if err != nil {
			t.Fatal(err)
		}
		line, err := templates.Render(tpl.Start.Command, renderContext(in, tpl.WithDefaults(in.Settings), sec))
		if err != nil {
			t.Fatal(err)
		}
		w, err := templates.SplitWords(line)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}

	v := h.placed(t, CreateInput{Name: "V", TemplateID: "valheim", Ports: map[string]int{"game": 32456}, Settings: map[string]any{
		"server_name": "Bob's place; $HOME", "password": "it's-secret", "preset": "hard", "crossplay": true}})
	want := []string{"./valheim_server.x86_64", "-nographics", "-batchmode", "-name", "Bob's place; $HOME", "-port", "32456", "-world", "World",
		"-savedir", "/data/saves", "-public", "0", "-saveinterval", "1200", "-password", "it's-secret", "-crossplay", "-preset", "hard"}
	if got := words(v); !slices.Equal(got, want) {
		t.Errorf("valheim: %q", got)
	}

	p := h.placed(t, CreateInput{Name: "P", TemplateID: "palworld", Ports: map[string]int{"game": 32557, "rcon": 32558}})
	if _, err := h.m.SaveSettings(ctx, p.ID, map[string]any{"server_name": "Pals, (ours)", "password": "pw", "exp_rate": 2.5, "pvp": true, "death_penalty": "None"}); err != nil {
		t.Fatal(err)
	}
	if got := words(p); !slices.Equal(got, []string{"sh", "-c", `X=Pal/Binaries/Linux/PalServer-Linux-Shipping; chmod +x $X; exec ./$X "$@"`,
		"sh", "Pal", "-port=32557", "-players=16"}) {
		t.Errorf("palworld: %q", got)
	}
	const file = "Pal/Saved/Config/LinuxServer/PalWorldSettings.ini"
	data, _, err := h.m.readFile(ctx, p.ID, file)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	t.Log(text)
	for _, s := range []string{`ServerName="Pals, (ours)"`, `ServerPassword="pw"`, "ExpRate=2.5", "bIsPvP=true", "DeathPenalty=None", "RCONEnabled=True",
		"RCONPort=32558", `AdminPassword="`, "ServerPlayerMaxNum=16"} {
		if !strings.Contains(text, s) {
			t.Errorf("%s is missing", s)
		}
	}
	if view, err := h.m.Settings(ctx, p.ID); err != nil || view.Values["server_name"] != "Pals, (ours)" || view.Values["pvp"] != true {
		t.Errorf("read back: %v %v", view.Values, err)
	}
	// The history shows single settings, and no password.
	if _, err := h.m.SaveSettings(ctx, p.ID, map[string]any{"password": "new-word", "exp_rate": 3}); err != nil {
		t.Fatal(err)
	}
	vs := h.versions(t, p.ID, file)
	diff, err := h.m.VersionDiff(ctx, p.ID, vs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, l := range diff {
		all.WriteString(l.Text + "\n")
	}
	if s := all.String(); !strings.Contains(s, "ExpRate=3") || strings.Contains(s, "new-word") || strings.Contains(s, `"pw"`) || !strings.Contains(s, "ServerPassword="+hidden) {
		t.Errorf("history: %s", s)
	}
}
