// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
)

// siteByVersion is a mod site whose answers depend on the game version.
type siteByVersion struct {
	name string
	// fits maps project -> game version -> versions, newest first.
	fits     map[string]map[string][]mods.Version
	down     atomic.Bool
	searches atomic.Int32
	totals   map[string]int
}

func (f *siteByVersion) Name() string { return f.name }
func (f *siteByVersion) Search(_ context.Context, _ string, t mods.Target, _, _ int) ([]mods.Project, int, error) {
	f.searches.Add(1)
	if f.down.Load() {
		return nil, 0, errors.New("site is down")
	}
	return nil, f.totals[t.GameVersion], nil
}
func (f *siteByVersion) Project(_ context.Context, id string) (mods.Project, error) {
	if _, ok := f.fits[id]; !ok {
		return mods.Project{}, mods.ErrNotFound
	}
	return mods.Project{Source: f.name, ID: id, Name: strings.ToUpper(id[:1]) + id[1:]}, nil
}
func (f *siteByVersion) Versions(_ context.Context, id string, t mods.Target) ([]mods.Version, error) {
	if f.down.Load() {
		return nil, errors.New("site is down")
	}
	p, ok := f.fits[id]
	if !ok {
		return nil, mods.ErrNotFound
	}
	return p[t.GameVersion], nil
}

// fakeJava serves three Minecraft versions for Vanilla, Paper and Fabric.
func fakeJava(t *testing.T) *minecraft.Resolver {
	t.Helper()
	var srv *httptest.Server
	mux := http.NewServeMux()
	j := func(path, body string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, strings.ReplaceAll(body, "{{base}}", srv.URL))
		})
	}
	j("/manifest", `{"latest":{"release":"26.1"},"versions":[
		{"id":"26.1","type":"release","url":"{{base}}/v/26.1"},
		{"id":"1.21.4","type":"release","url":"{{base}}/v/1.21.4"},
		{"id":"1.21.3","type":"release","url":"{{base}}/v/1.21.3"}]}`)
	for v, java := range map[string]int{"26.1": 25, "1.21.4": 21, "1.21.3": 21} {
		j("/v/"+v, fmt.Sprintf(`{"downloads":{"server":{"url":"https://example.invalid/%s.jar","sha1":"abc"}},"javaVersion":{"majorVersion":%d}}`, v, java))
	}
	j("/v3/projects/paper/versions", `{"versions":[
		{"version":{"id":"26.1","java":{"version":{"minimum":25}}},"builds":[7]},
		{"version":{"id":"1.21.4","java":{"version":{"minimum":21}}},"builds":[233,232]},
		{"version":{"id":"1.21.3","java":{"version":{"minimum":21}}},"builds":[80]}]}`)
	for v, b := range map[string]int{"26.1": 7, "1.21.4": 233, "1.21.3": 80} {
		j("/v3/projects/paper/versions/"+v+"/builds/latest", fmt.Sprintf(`{"id":%d,"channel":"STABLE","downloads":{"server:default":{"url":"https://example.invalid/paper-%s.jar","checksums":{"sha256":"aa"}}}}`, b, v))
	}
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &minecraft.Resolver{Client: srv.Client(), EP: minecraft.Endpoints{MojangManifest: srv.URL + "/manifest", Paper: srv.URL}}
}

type compatHarness struct {
	*harness
	site *siteByVersion
	id   string
}

// newCompatHarness is a Paper 1.21.4 server with plugins in every state.
func newCompatHarness(t *testing.T) *compatHarness {
	t.Helper()
	both := func(v ...mods.Version) map[string][]mods.Version {
		return map[string][]mods.Version{"1.21.4": v, "26.1": v}
	}
	site := &siteByVersion{name: mods.Modrinth, totals: map[string]int{"26.1": 50, "1.21.4": 90, "1.21.3": 100}, fits: map[string]map[string][]mods.Version{
		"works": both(ver("works", "W1", "works.jar", 1)),
		"moves": {
			"1.21.4": {ver("moves", "M1", "moves-1.jar", 1)},
			"26.1":   {ver("moves", "M2", "moves-2.jar", 2, "helper")},
		},
		"helper": {"26.1": {ver("helper", "H1", "helper.jar", 2)}},
		"same": { // the file keeps its name between versions
			"1.21.4": {ver("same", "S1", "same.jar", 1)},
			"26.1":   {ver("same", "S2", "same.jar", 2)},
		},
		"stuck": {"1.21.4": {ver("stuck", "X1", "stuck.jar", 1)}},
		"needs": both(ver("needs", "N1", "needs.jar", 1, "stuck")),
	}}
	h := newHarness(t, func(d *Deps) {
		d.Mods = map[string]mods.Source{mods.Modrinth: site}
		d.Minecraft = fakeJava(t)
	})
	ctx := context.Background()
	in, err := h.m.Create(ctx, CreateInput{
		Name: "Survival", TemplateID: "minecraft-java", AcceptEULA: true, By: "admin",
		Settings: map[string]any{"flavor": "paper", "version": "1.21.4"},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateStopped)
	for _, p := range []string{"works", "moves", "same", "stuck", "needs"} {
		if _, err := h.m.InstallMod(ctx, in.ID, mods.Modrinth, p, "", "admin"); err != nil {
			t.Fatal(p, err)
		}
	}
	if err := h.m.SetModEnabled(ctx, in.ID, "same.jar", false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.agent.dir, in.ID, "plugins", "own.jar"), []byte("own"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &compatHarness{harness: h, site: site, id: in.ID}
}

func (h *compatHarness) check(t *testing.T, flavor, version string) *VersionCheck {
	t.Helper()
	c, err := h.m.CheckVersion(context.Background(), h.id, flavor, version)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// tree is the server's files, without console noise.
func (h *compatHarness) tree(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	root := filepath.Join(h.agent.dir, h.id)
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p) //nolint:gosec // a test directory
		rel, _ := filepath.Rel(root, p)
		out[rel] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func diffTree(a, b map[string]string) []string {
	var out []string
	for k, v := range a {
		if w, ok := b[k]; !ok || v != w {
			out = append(out, "- "+k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			out = append(out, "+ "+k)
		}
	}
	slices.Sort(out)
	return out
}

func statuses(c *VersionCheck) map[string]ModStatus {
	out := map[string]ModStatus{}
	for _, m := range c.Mods {
		out[m.Name] = m.Status
	}
	return out
}

func TestCheckVersion(t *testing.T) {
	h := newCompatHarness(t)
	ctx := context.Background()
	c := h.check(t, "", "latest")
	if !c.Changes || c.Downgrade || c.From.Version != "1.21.4" || c.To.Version != "26.1" || c.Java != "25" || c.ModsLabel != "Plugins" || c.Confirm == "" {
		t.Fatalf("%+v", c)
	}
	want := map[string]ModStatus{
		"Works": ModWorks, "Moves": ModUpdateAvailable, "Helper": ModNew, "Same": ModUpdateAvailable,
		"Stuck": ModMissing, "Needs": ModMissing, "own.jar": ModUnknown,
	}
	if got := statuses(c); len(got) != len(want) {
		t.Fatalf("got %v", got)
	} else {
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: %s, want %s", k, got[k], v)
			}
		}
	}

	// The same version only gets a newer build.
	if c := h.check(t, "", "1.21.4"); c.Changes || len(c.Mods) != 0 {
		t.Fatalf("same version: %+v", c)
	}
	c = h.check(t, "", "1.21.3")
	if !c.Downgrade {
		t.Fatalf("older version: %+v", c)
	}
	for _, mod := range c.Mods {
		if strings.Contains(mod.Reason, " yet") {
			t.Errorf("%s: %q", mod.Name, mod.Reason)
		}
	}
	// Vanilla loads no plugins, and may not see Paper's Nether folder.
	c = h.check(t, "vanilla", "1.21.4")
	for n, s := range statuses(c) {
		if s != ModUnused {
			t.Errorf("vanilla: %s is %s", n, s)
		}
	}
	if len(c.Notes) != 1 || !strings.Contains(c.Notes[0], "Nether") {
		t.Fatalf("notes %q", c.Notes)
	}
	if _, err := h.m.CheckVersion(ctx, h.id, "", "9.9.9"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown version: %v", err)
	}
	if _, err := h.m.CheckVersion(ctx, h.id, "spigot", "latest"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown type: %v", err)
	}
	// A site that is down makes plugins unknown, not broken.
	h.site.down.Store(true)
	if s := statuses(h.check(t, "", "26.1")); s["Works"] != ModUnknown || s["Stuck"] != ModUnknown {
		t.Fatalf("site down: %v", s)
	}
}

func TestChangeVersionTogether(t *testing.T) {
	h := newCompatHarness(t)
	ctx := context.Background()
	c := h.check(t, "", "latest")
	if _, err := h.m.ChangeVersion(ctx, h.id, ChangeRequest{Version: "latest", Confirm: c.Confirm, By: "kim"}); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, h.id, StateStopped)
	in, err := h.m.Get(ctx, h.id)
	if err != nil {
		t.Fatal(err)
	}
	if in.Install["version"] != "26.1" || in.Install["java"] != "25" || in.Settings["version"] != "latest" || in.InstallError != "" {
		t.Fatalf("%+v", in)
	}
	files := h.tree(t)
	for f, want := range map[string]string{
		"server.jar":                 "jar from https://example.invalid/paper-26.1.jar",
		"plugins/works.jar":          "jar from https://cdn.modrinth.com/data/works.jar",
		"plugins/moves-2.jar":        "jar from https://cdn.modrinth.com/data/moves-2.jar",
		"plugins/helper.jar":         "jar from https://cdn.modrinth.com/data/helper.jar",
		"plugins/same.jar.disabled":  "jar from https://cdn.modrinth.com/data/same.jar",
		"plugins/stuck.jar.disabled": "jar from https://cdn.modrinth.com/data/stuck.jar",
		"plugins/needs.jar.disabled": "jar from https://cdn.modrinth.com/data/needs.jar",
		"plugins/own.jar":            "own",
	} {
		if files[f] != want {
			t.Errorf("%s = %q", f, files[f])
		}
	}
	for f := range files {
		if strings.HasPrefix(f, ".hearthkeep/") || slices.Contains([]string{"plugins/moves-1.jar", "plugins/same.jar", "plugins/stuck.jar"}, f) {
			t.Errorf("%s left behind", f)
		}
	}
	_, list, err := h.m.Mods(ctx, h.id)
	if err != nil {
		t.Fatal(err)
	}
	for _, mod := range list {
		if mod.Missing || (mod.Name == "Moves" && (mod.VersionID != "M2" || mod.InstalledBy != "kim")) || (mod.Name == "Helper" && !mod.Dependency) {
			t.Errorf("%+v", mod)
		}
	}
	// Nothing is left to confirm.
	if err := h.m.Install(ctx, h.id); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, h.id, StateStopped)
}

func TestChangeVersionNeedsConfirmation(t *testing.T) {
	h := newCompatHarness(t)
	ctx := context.Background()
	before := h.tree(t)
	if _, err := h.m.ChangeVersion(ctx, h.id, ChangeRequest{Version: "26.1"}); !errors.Is(err, ErrCheckOutdated) {
		t.Fatalf("no confirmation: %v", err)
	}
	old := h.check(t, "", "26.1").Confirm
	if _, err := h.m.ChangeVersion(ctx, h.id, ChangeRequest{Version: "1.21.3", Confirm: old}); !errors.Is(err, ErrCheckOutdated) {
		t.Fatalf("another version's confirmation: %v", err)
	}
	// Something about a plugin changed since the check.
	h.site.fits["stuck"]["26.1"] = []mods.Version{ver("stuck", "X2", "stuck-2.jar", 3)}
	if _, err := h.m.ChangeVersion(ctx, h.id, ChangeRequest{Version: "26.1", Confirm: old}); !errors.Is(err, ErrCheckOutdated) {
		t.Fatalf("outdated confirmation: %v", err)
	}
	down := h.check(t, "", "1.21.3").Confirm
	if _, err := h.m.ChangeVersion(ctx, h.id, ChangeRequest{Version: "1.21.3", Confirm: down}); !errors.Is(err, ErrDowngrade) {
		t.Fatalf("downgrade: %v", err)
	}
	// The settings and install route cannot be used to skip the check.
	if _, err := h.m.SaveSettings(ctx, h.id, map[string]any{"version": "latest"}); err != nil {
		t.Fatal(err)
	}
	if err := h.m.Install(ctx, h.id); !errors.Is(err, ErrNeedsConfirm) {
		t.Fatalf("install: %v", err)
	}
	// Without a version, the check is about what the settings ask for.
	if c := h.check(t, "", ""); c.Asked != "latest" || c.To.Version != "26.1" || c.To.Flavor != "paper" {
		t.Fatalf("%+v", c)
	}
	if d := diffTree(before, h.tree(t)); len(d) != 0 {
		t.Fatalf("files changed: %v", d)
	}

	// A scheduled update stays on 1.21.4 and says 26.1 is waiting.
	if err := h.store.SetInstalled(ctx, h.id, map[string]string{"flavor": "paper", "version": "1.21.4", "build": "232"}); err != nil {
		t.Fatal(err)
	}
	info, err := h.m.CheckUpdate(ctx, h.id)
	if err != nil || !info.Available || info.Latest != "1.21.4 (233)" || info.Held != "26.1" {
		t.Fatalf("%+v %v", info, err)
	}
	if err := h.m.UpdateBuild(ctx, h.id); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, h.id, StateStopped)
	in, _ := h.m.Get(ctx, h.id)
	if in.Install["version"] != "1.21.4" || in.Install["build"] != "233" || in.Settings["version"] != "latest" {
		t.Fatalf("%+v", in)
	}
}

func TestChangeVersionUndoesFailures(t *testing.T) {
	for name, failOn := range map[string]string{
		"a plugin download fails": "helper.jar",
		"the server fails":        "paper-26.1.jar",
	} {
		t.Run(name, func(t *testing.T) {
			h := newCompatHarness(t)
			ctx := context.Background()
			before := h.tree(t)
			c := h.check(t, "", "26.1")
			h.agent.mu.Lock()
			h.agent.failDownload = failOn
			h.agent.mu.Unlock()
			if _, err := h.m.ChangeVersion(ctx, h.id, ChangeRequest{Version: "26.1", Confirm: c.Confirm}); err != nil {
				t.Fatal(err)
			}
			h.waitState(t, h.id, StateStopped)
			in, _ := h.m.Get(ctx, h.id)
			if in.Install["version"] != "1.21.4" || in.Settings["version"] != "1.21.4" || !strings.Contains(in.InstallError, "The update failed") {
				t.Fatalf("%+v", in)
			}
			if d := diffTree(before, h.tree(t)); len(d) != 0 {
				t.Fatalf("not put back: %v", d)
			}
		})
	}
}

// TestInterruptedChange stops a version change after every single step, as
// if the panel died there, and checks that starting again recovers.
func TestInterruptedChange(t *testing.T) {
	h := newCompatHarness(t)
	ctx := context.Background()
	before := h.tree(t)
	c := h.check(t, "", "26.1")
	ch := &versionChange{check: c, by: "admin"}
	in, _ := h.m.Get(ctx, h.id)

	moves, _, err := h.m.stageMods(ctx, h.id, ch)
	if err != nil {
		t.Fatal(err)
	}
	steps := len(moves)
	if steps < 6 {
		t.Fatalf("only %d moves", steps)
	}
	for stop := 0; stop <= steps; stop++ {
		moves, _, err := h.m.stageMods(ctx, h.id, ch)
		if err != nil {
			t.Fatal(err)
		}
		// The journal lists every move, but only some were made.
		if err := h.m.applyMoves(ctx, h.id, c, moves[:stop]); err != nil {
			t.Fatal(err)
		}
		writeJournal(t, h, c, moves)
		if err := h.m.undoUnfinished(ctx, in); err != nil {
			t.Fatalf("stopped after %d: %v", stop, err)
		}
		if d := diffTree(before, h.tree(t)); len(d) != 0 {
			t.Fatalf("stopped after %d: %v", stop, d)
		}
	}

	// When the new version was already recorded, the change is kept.
	if moves, _, err = h.m.stageMods(ctx, h.id, ch); err != nil {
		t.Fatal(err)
	}
	if err := h.m.applyMoves(ctx, h.id, c, moves); err != nil {
		t.Fatal(err)
	}
	in.Install = map[string]string{"flavor": "paper", "version": "26.1"}
	if err := h.m.undoUnfinished(ctx, in); err != nil {
		t.Fatal(err)
	}
	if files := h.tree(t); files["plugins/moves-2.jar"] == "" || files[changeJournal] != "" {
		t.Fatal("a finished change was undone or not cleaned up")
	}
}

func writeJournal(t *testing.T, h *compatHarness, c *VersionCheck, moves []fileMove) {
	t.Helper()
	var b strings.Builder
	for i, mv := range moves {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"from":%q,"to":%q,"aside":%t}`, mv.From, mv.To, mv.Aside)
	}
	data := fmt.Sprintf(`{"flavor":%q,"version":%q,"moves":[%s]}`, c.To.Flavor, c.To.Version, b.String())
	if err := h.m.writeFile(context.Background(), h.id, changeJournal, []byte(data)); err != nil {
		t.Fatal(err)
	}
}

func TestPopularVersion(t *testing.T) {
	h := newCompatHarness(t)
	ctx := context.Background()
	tpl, _ := h.m.Templates().Get("minecraft-java")
	popular := func(flavor string) string {
		l, err := h.m.Versions(ctx, tpl, flavor)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range l.Versions {
			if v.Popular {
				return v.ID
			}
		}
		return ""
	}
	// 1.21.3 has the most plugins, but 1.21.4 is close and newer.
	if got := popular("paper"); got != "1.21.4" {
		t.Fatalf("popular = %q", got)
	}
	n := h.site.searches.Load()
	h.site.down.Store(true)
	if got := popular("paper"); got != "1.21.4" || h.site.searches.Load() != n {
		t.Fatal("the answer was not remembered")
	}
	if got := popular("vanilla"); got != "" {
		t.Fatalf("vanilla has no plugins, got %q", got)
	}
	d, err := h.m.VersionDetails(ctx, tpl, "paper", "latest")
	if err != nil || d.Version != "26.1" || d.Build != "7" || d.Java != "25" {
		t.Fatalf("%+v %v", d, err)
	}
}

// Every server type card needs its one-line description.
func TestFlavorDescriptions(t *testing.T) {
	h := newHarness(t)
	tpl, _ := h.m.Templates().Get("minecraft-java")
	s := tpl.SettingByKey("flavor")
	if len(s.Options) != len(minecraft.Flavors) {
		t.Fatalf("%d options for %d server types", len(s.Options), len(minecraft.Flavors))
	}
	for _, o := range s.Options {
		if o.Description == "" || !slices.Contains(minecraft.Flavors, o.Value) {
			t.Errorf("%+v", o)
		}
	}
}
