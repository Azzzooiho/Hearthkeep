// SPDX-License-Identifier: AGPL-3.0-or-later

package templates

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	builtin "github.com/azzzooiho/hearthkeep/templates"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func loadBuiltin(t *testing.T) *Registry {
	t.Helper()
	r, err := Load(builtin.FS(), "", quiet)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestBuiltinTemplatesLoad(t *testing.T) {
	r := loadBuiltin(t)
	mc, ok := r.Get("minecraft-java")
	if !ok {
		t.Fatal("minecraft-java missing")
	}
	if mc.EULA == nil || mc.RCON == nil || mc.Players == nil {
		t.Fatal("sections missing")
	}
	if len(r.All()) == 0 {
		t.Fatal("All is empty")
	}
	be, ok := r.Get("minecraft-bedrock")
	if !ok {
		t.Fatal("minecraft-bedrock missing")
	}
	if be.Runtime.Network != NetworkHost || be.Lifecycle.Save == nil || be.Lifecycle.Save.Query == nil || be.Players == nil || be.Players.Log == nil || be.RCON != nil {
		t.Fatal("bedrock sections wrong")
	}
}

func TestMinecraftRendering(t *testing.T) {
	mc, _ := loadBuiltin(t).Get("minecraft-java")
	vals := mc.WithDefaults(Values{"memory": 2048, "jvm_args": "-XX:+UseG1GC -Dfoo='a b'"})
	ctx := &Context{
		Settings: vals,
		Ports:    map[string]int{"game": 25565, "rcon": 25575},
		Secrets:  map[string]string{"rcon": "s3cret"},
		Install:  map[string]string{"java": "21", "launch": "-jar server.jar"},
	}
	img, err := Render(mc.Runtime.Image, ctx)
	if err != nil || img != "eclipse-temurin:21-jre" {
		t.Fatalf("image %q %v", img, err)
	}
	cmd, err := Render(mc.Start.Command, ctx)
	if err != nil {
		t.Fatal(err)
	}
	argv, err := SplitWords(cmd)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"java", "-Xms2048M", "-Xmx2048M", "-Duser.home=/data", "-Xlog:gc:stdout:uptime,level,tags", "-XX:+UseG1GC", "-Dfoo=a b", "-jar", "server.jar", "nogui"}
	if !reflect.DeepEqual(argv, want) {
		t.Fatalf("argv\n got %q\nwant %q", argv, want)
	}
	if got := mc.MemoryLimitBytes(vals); got != (2048+512+512)<<20 {
		t.Fatalf("memory limit %d", got)
	}
	cf := mc.ConfigFileByPath("server.properties")
	if v, err := Render(cf.Managed["rcon.password"], ctx); err != nil || v != "s3cret" {
		t.Fatalf("rcon password %q %v", v, err)
	}
	// A missing install key is an error, not an empty string.
	if _, err := Render(mc.Runtime.Image, &Context{Install: map[string]string{}}); err == nil {
		t.Fatal("missing key rendered without error")
	}
}

func TestMinecraftPlayersPattern(t *testing.T) {
	mc, _ := loadBuiltin(t).Get("minecraft-java")
	re := regexp.MustCompile(mc.Players.Pattern)
	cases := map[string][3]string{
		"There are 2 of a max of 20 players online: Alex, Steve": {"2", "20", "Alex, Steve"},
		"There are 0 of a max of 20 players online:":             {"0", "20", ""},
		"There are 1/10 players online:Notch":                    {"1", "10", "Notch"},
	}
	for in, want := range cases {
		m := re.FindStringSubmatch(in)
		if m == nil {
			t.Errorf("no match for %q", in)
			continue
		}
		got := [3]string{m[re.SubexpIndex("online")], m[re.SubexpIndex("max")], m[re.SubexpIndex("names")]}
		if got != want {
			t.Errorf("%q: got %v want %v", in, got, want)
		}
	}
	ready := regexp.MustCompile(mc.Lifecycle.Ready)
	if !ready.MatchString(`[12:00:01] [Server thread/INFO]: Done (3.141s)! For help, type "help"`) {
		t.Error("ready pattern does not match the vanilla line")
	}
}

func TestNormalizeAndApply(t *testing.T) {
	mc, _ := loadBuiltin(t).Get("minecraft-java")
	vals := mc.WithDefaults(Values{"memory": "3072", "pvp": "false", "flavor": "nope", "gone": 1})
	if vals["memory"] != int64(3072) || vals["pvp"] != false {
		t.Fatalf("normalized: %v %v", vals["memory"], vals["pvp"])
	}
	if vals["flavor"] != "paper" {
		t.Fatalf("invalid stored value should fall back to default, got %v", vals["flavor"])
	}
	if _, ok := vals["gone"]; ok {
		t.Fatal("unknown key kept")
	}
	_, err := mc.Apply(vals, map[string]any{"memory": 100, "motd": "a\nb", "nope": 1, "version": "1.21.4; rm -rf /"})
	if err == nil {
		t.Fatal("invalid changes accepted")
	}
	for _, want := range []string{"memory", "motd", "nope", "version"} {
		if !strings.Contains(err.Error(), want+":") {
			t.Errorf("error does not mention %s: %v", want, err)
		}
	}
	out, err := mc.Apply(vals, map[string]any{"memory": float64(8192), "flavor": "fabric"})
	if err != nil || out["memory"] != int64(8192) {
		t.Fatalf("Apply: %v %v", out["memory"], err)
	}
	if !mc.SettingByKey("loader_version").Visible(out) || mc.SettingByKey("loader_version").Visible(vals) {
		t.Fatal("when condition wrong")
	}
}

func TestSplitWords(t *testing.T) {
	cases := map[string][]string{
		`a  b`:             {"a", "b"},
		`'a b' "c d" e\ f`: {"a b", "c d", "e f"},
		`"x\"y" 'it'\''s'`: {`x"y`, "it's"},
		`''`:               {""},
		"line1 \\\n line2": {"line1", "line2"},
		`-Dx="$HOME"`:      {"-Dx=$HOME"},
	}
	for in, want := range cases {
		got, err := SplitWords(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("SplitWords(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{`'a`, `"b`} {
		if _, err := SplitWords(bad); err == nil {
			t.Errorf("SplitWords(%q) should fail", bad)
		}
	}
	for _, s := range []string{"", "plain", "a b", "it's", `"q"`, "$x"} {
		got, err := SplitWords(ShellQuote(s))
		if err != nil || len(got) != 1 || got[0] != s {
			t.Errorf("ShellQuote(%q) round trip = %q, %v", s, got, err)
		}
	}
}

func TestInvalidTemplatesAreRejected(t *testing.T) {
	base := `apiVersion: hearthkeep/v1
id: x
name: X
installer: minecraft-java
runtime: {image: img}
console: {input: stdin}
start: {command: run}
`
	if _, err := Parse([]byte(base), "ok"); err != nil {
		t.Fatalf("minimal template rejected: %v", err)
	}
	bad := map[string]string{
		"unknown field":      base + "colour: red\n",
		"bad port":           base + "ports: [{name: g, protocol: sctp, default: 1}]\n",
		"bad expr":           strings.Replace(base, "command: run", "command: '{{ .Nope'", 1),
		"bad default":        base + "settings: [{key: m, label: M, type: int, default: abc}]\n",
		"unknown target":     base + "settings: [{key: m, label: M, type: string, target: {file: x.properties, key: k}}]\n",
		"unknown when":       base + "settings: [{key: m, label: M, type: string, when: {z: [a]}}]\n",
		"rcon w/o secret":    base + "ports: [{name: r, protocol: tcp, default: 1}]\nrcon: {port: r, secret: s}\n",
		"installer":          strings.Replace(base, "installer: minecraft-java", "installer: curl-bash", 1),
		"unknown editor":     base + "settings: [{key: m, label: M, type: string, editor: map}]\n",
		"editor w/o content": base + "settings: [{key: m, label: M, type: string, editor: track}]\n",
		"editor on int":      base + "settings: [{key: m, label: M, type: int, default: 1, editor: curseforgeMods}]\n",
		"bad suggestion":     base + "settings: [{key: m, label: M, type: string, pattern: '^[a-z]+$', suggestions: [{value: A1, label: A}]}]\n",
		"mods w/o site":      base + "mods: [{dir: mods, label: Mods}]\n",
		"mods bad dir":       base + "mods: [{dir: ../x, label: Mods, hangar: {platform: PAPER}}]\n",
	}
	for name, doc := range bad {
		if _, err := Parse([]byte(doc), name); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestUserTemplatesOverride(t *testing.T) {
	dir := t.TempDir()
	mc, err := os.ReadFile(filepath.Join("..", "..", "..", "templates", "minecraft-java", "template.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	custom := strings.Replace(string(mc), `summary: Vanilla, Paper, Purpur, Fabric, Forge or NeoForge.`, `summary: Custom.`, 1)
	if err := os.WriteFile(filepath.Join(dir, "mc.yaml"), []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.yaml"), []byte("id: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Load(builtin.FS(), dir, quiet)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := r.Get("minecraft-java")
	if got.Summary != "Custom." || got.Source == "built-in" {
		t.Fatalf("override not applied: %q from %s", got.Summary, got.Source)
	}
}

func TestFloatMultiselectAndSteamAccount(t *testing.T) {
	one := int64(1)
	f := &Setting{Key: "rate", Type: "float", Max: ptr(int64(100))}
	if v, err := f.Normalize("1.5"); err != nil || v != 1.5 || Format(v) != "1.5" {
		t.Fatalf("float: %v %v", v, err)
	}
	if _, err := f.Normalize("NaN"); err == nil {
		t.Fatal("accepted NaN")
	}
	if _, err := f.Normalize(101); err == nil {
		t.Fatal("accepted a value over the maximum")
	}
	m := &Setting{Key: "platforms", Type: "multiselect", Min: &one, Options: []Option{{Value: "PC"}, {Value: "XSX"}, {Value: "PS5"}, {Value: "WINGDK"}}}
	v, err := m.Normalize([]any{"WINGDK", "PC", "PC"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &Context{Settings: Values{"platforms": v}}
	if out, err := Render(`{{ join "+" .Settings.platforms }}`, ctx); err != nil || out != "PC+WINGDK" {
		t.Fatalf("join: %q %v", out, err)
	}
	if _, err := m.Normalize([]any{"N64"}); err == nil {
		t.Fatal("accepted an unknown choice")
	}
	if _, err := m.Normalize([]any{}); err == nil {
		t.Fatal("accepted fewer than the minimum")
	}
	if v, err := m.Normalize("PS5, XSX"); err != nil || Format(v) != "XSX,PS5" {
		t.Fatalf("from text: %v %v", v, err)
	}
	s := &Setting{Key: "steam", Type: "steamAccount"}
	for in, want := range map[any]string{"": "", "12": "12", float64(3): "3"} {
		if v, err := s.Normalize(in); err != nil || v != want {
			t.Fatalf("%v: %v %v", in, v, err)
		}
	}
	for _, bad := range []any{"abc", "-1", "0"} {
		if _, err := s.Normalize(bad); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func TestASARendering(t *testing.T) {
	asa, ok := loadBuiltin(t).Get("ark-survival-ascended")
	if !ok {
		t.Fatal("ark-survival-ascended missing")
	}
	render := func(settings Values) []string {
		t.Helper()
		vals := asa.WithDefaults(settings)
		for k, v := range settings {
			n, err := asa.SettingByKey(k).Normalize(v)
			if err != nil {
				t.Fatalf("%s: %v", k, err)
			}
			vals[k] = n
		}
		line, err := Render(asa.Start.Command, &Context{Settings: vals, Ports: map[string]int{"game": 7777, "rcon": 27020}})
		if err != nil {
			t.Fatal(err)
		}
		words, err := SplitWords(line)
		if err != nil {
			t.Fatal(err)
		}
		return words
	}
	got := strings.Join(render(nil), " ")
	if got != "ArkAscendedServer.exe TheIsland_WP?listen?Port=7777?RCONPort=27020?RCONEnabled=True -WinLiveMaxPlayers=20 -ServerPlatform=PC" {
		t.Fatalf("defaults: %s", got)
	}
	got = strings.Join(render(Values{
		"map": "Ragnarok_WP", "platforms": []any{"PS5", "PC", "XSX", "WINGDK"}, "mods": "928708,929420",
		"cluster_id": "myCluster", "max_players": 50,
	}), " ")
	want := "ArkAscendedServer.exe Ragnarok_WP?listen?Port=7777?RCONPort=27020?RCONEnabled=True -WinLiveMaxPlayers=50 " +
		"-ServerPlatform=PC+WINGDK+XSX+PS5 -mods=928708,929420 -clusterid=myCluster -ClusterDirOverride=/cluster"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	cluster, err := Render(asa.Runtime.Cluster, &Context{Settings: Values{"cluster_id": "myCluster"}})
	if err != nil || cluster != "myCluster" {
		t.Fatalf("cluster %q %v", cluster, err)
	}
	if _, err := asa.SettingByKey("mods").Normalize("12,abc"); err == nil {
		t.Fatal("bad mod list accepted")
	}
	re := regexp.MustCompile(asa.Players.Each)
	if m := re.FindStringSubmatch("0. Rex Tamer, 0002a1b2c3d4"); m == nil || m[re.SubexpIndex("name")] != "Rex Tamer" {
		t.Fatalf("player line: %v", m)
	}
	if re.MatchString("No Players Connected") {
		t.Fatal("empty reply counted as a player")
	}
}

func TestARKSurvivalEvolved(t *testing.T) {
	ark, ok := loadBuiltin(t).Get("ark-survival-evolved")
	if !ok {
		t.Fatal("ark-survival-evolved missing")
	}
	vals := ark.WithDefaults(nil)
	vals["map"], vals["max_players"], vals["cluster_id"] = "Fjordur", 12, "friends"
	line, err := Render(ark.Start.Command, &Context{Settings: vals, Ports: map[string]int{"game": 7787, "peer": 7788, "query": 27025, "rcon": 27020}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"./ShooterGameServer Fjordur?listen?Port=7787?QueryPort=27025?MaxPlayers=12 -server", "-clusterid=friends -ClusterDirOverride=/cluster"} {
		words, err := SplitWords(line)
		if err != nil || !strings.Contains(strings.Join(words, " "), want) {
			t.Errorf("%v: no %q in %q", err, want, words)
		}
	}
	// Without it the game throws its settings away.
	ini := ark.ConfigFile("ShooterGame/Saved/Config/LinuxServer/GameUserSettings.ini")
	if ini.Managed["/Script/ShooterGame.ShooterGameUserSettings.Version"] != "5" {
		t.Error("the settings file has no version")
	}
	// Lines of a real start, version 361.7.
	log := []string{
		"[2026.12.26-21.55.31:515][  0]ARK Version: 361.7",
		"[2026.12.26-21.55.51:986][  0]Primal Game Data Took 20.07 seconds",
		`[2026.12.26-21.56.10:800][  0]Server: "Trial" has successfully started!`,
	}
	for i, st := range ark.Lifecycle.Stages {
		if !regexp.MustCompile(st.Pattern).MatchString(log[i]) {
			t.Errorf("stage %q does not match %q", st.Label, log[i])
		}
	}
	if !regexp.MustCompile(ark.Lifecycle.Ready).MatchString("[2026.12.26-21.56.12:777][  0]Full Startup: 41.81 seconds (BP compile: 0.00 seconds)") {
		t.Error("ready line")
	}
	if regexp.MustCompile(ark.Players.Each).MatchString("No Players Connected ") {
		t.Error("empty reply counted as a player")
	}
}

// Every setting explains itself, and passwords never end up in presets.
func TestSettingsHaveHelp(t *testing.T) {
	for _, tpl := range loadBuiltin(t).All() {
		for _, s := range tpl.Settings {
			if strings.Contains(strings.ToLower(s.Key), "password") && !s.PerServer {
				t.Errorf("%s: %s can end up in a preset", tpl.ID, s.Key)
			}
			if len(s.Help) < 10 {
				t.Errorf("%s: %s has no help", tpl.ID, s.Key)
			}
			if s.Recommended == nil && s.Type != "string" && s.Type != "text" && s.Type != "steamAccount" {
				t.Errorf("%s: %s has no recommended value", tpl.ID, s.Key)
			}
		}
	}
}
