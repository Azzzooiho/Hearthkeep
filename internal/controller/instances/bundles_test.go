// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
)

func TestBundles(t *testing.T) {
	const husk, grief, core, sit, graves, heads = "J6U9o3JG", "O4o4mKaq", "Lu3KuzdV", "GOHbQGyX", "Cz6msz34", "cRS8VY4i"
	src := &fakeSource{name: mods.Modrinth, versions: map[string][]mods.Version{
		husk:   {ver(husk, "H1", "HuskHomes-1.jar", 1)},
		grief:  {ver(grief, "P1", "GriefPrevention.jar", 1)},
		core:   {ver(core, "C1", "CoreProtect-1.jar", 1, "lib")},
		"lib":  {ver("lib", "X1", "lib-1.jar", 1)},
		sit:    {ver(sit, "S1", "GSit-1.jar", 1)},
		graves: {ver(graves, "G1", "AxGraves-1.jar", 1)},
		heads:  {},
	}}
	h := newHarness(t, func(d *Deps) { d.Mods = map[string]mods.Source{mods.Modrinth: src} })
	ctx := context.Background()
	id := h.create(t, nil).ID
	if _, err := h.m.Bundles(ctx, id); !errors.Is(err, ErrNoMods) {
		t.Fatalf("vanilla: %v", err)
	}
	flavor := func(f string) {
		t.Helper()
		if err := h.store.SetInstalled(ctx, id, map[string]string{"flavor": f, "version": "1.21.4"}); err != nil {
			t.Fatal(err)
		}
	}
	flavor("fabric")
	if l, err := h.m.Bundles(ctx, id); err != nil || len(l) != 0 {
		t.Fatalf("fabric: %v %v", l, err)
	}
	flavor("paper")
	h.writeFile(t, id, "plugins/EssentialsX-2.21.jar", "x")
	h.writeFile(t, id, "plugins/GriefPrevention.jar", "put there by hand")
	h.writeFile(t, id, "plugins/CoreProtect/config.yml", "mine: true\n")

	get := func(bundle, project string) BundlePlugin {
		t.Helper()
		b, err := h.m.bundle(ctx, id, bundle)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range b.Plugins {
			if p.Project == project {
				return p
			}
		}
		t.Fatalf("no %s", project)
		return BundlePlugin{}
	}
	if p := get("survival-essentials", husk); p.State != PluginReady || !strings.HasPrefix(p.SimilarTo, "EssentialsX") || p.Version != "H1" {
		t.Fatalf("%+v", p)
	}
	if p := get("peaceful-neighbours", grief); p.State != PluginInstalled || p.FromBundle {
		t.Fatalf("%+v", p)
	}
	if p := get("cosy-extras", heads); p.State != PluginNotReady {
		t.Fatalf("%+v", p)
	}
	if _, err := h.m.InstallBundle(ctx, id, "cosy-extras", []string{sit, heads}, "alex"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a plugin that is not ready: %v", err)
	}
	if _, err := os.Stat(h.agent.path(id, "plugins/GSit-1.jar")); err == nil {
		t.Fatal("installed a part of a refused bundle")
	}

	// What is there stays: the plugin and the settings.
	names, err := h.m.InstallBundle(ctx, id, "peaceful-neighbours", []string{grief, core}, "alex")
	if err != nil || strings.Join(names, ",") != "CoreProtect" {
		t.Fatalf("%v %v", names, err)
	}
	if got := h.agent.file(id, "plugins/CoreProtect/config.yml"); got != "mine: true\n" {
		t.Fatalf("overwrote the settings: %q", got)
	}
	if p := get("peaceful-neighbours", core); p.State != PluginInstalled || !p.FromBundle || len(p.DataFound) != 1 {
		t.Fatalf("%+v", p)
	}
	if _, err := h.m.InstallBundle(ctx, id, "cosy-extras", []string{graves}, "alex"); err != nil {
		t.Fatal(err)
	}
	if got := h.agent.file(id, "plugins/AxGraves/config.yml"); !strings.Contains(got, "despawn-time-seconds: 3600") {
		t.Fatalf("no starting settings: %q", got)
	}
	// An update keeps the mark.
	if _, err := h.m.InstallMod(ctx, id, mods.Modrinth, graves, "", "alex"); err != nil {
		t.Fatal(err)
	}

	names, err = h.m.RemoveBundle(ctx, id, "cosy-extras", false)
	if err != nil || len(names) != 1 {
		t.Fatalf("%v %v", names, err)
	}
	if h.agent.file(id, "plugins/AxGraves/config.yml") == "" {
		t.Fatal("deleted data without being asked")
	}
	// CoreProtect and its library go, with data; the hand-made file stays.
	if names, err = h.m.RemoveBundle(ctx, id, "peaceful-neighbours", true); err != nil || len(names) != 2 {
		t.Fatalf("%v %v", names, err)
	}
	for p, want := range map[string]bool{
		"GriefPrevention.jar": true, "EssentialsX-2.21.jar": true, "AxGraves": true,
		"CoreProtect-1.jar": false, "lib-1.jar": false, "CoreProtect": false, "AxGraves-1.jar": false,
	} {
		if _, err := os.Stat(h.agent.path(id, "plugins/"+p)); (err == nil) != want {
			t.Errorf("%s: there is %v, want %v", p, err == nil, want)
		}
	}
}
