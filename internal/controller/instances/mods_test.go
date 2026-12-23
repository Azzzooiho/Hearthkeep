// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
)

// fakeSource is a mod site with fixed projects.
type fakeSource struct {
	mu       sync.Mutex
	name     string
	versions map[string][]mods.Version
	lastT    mods.Target
}

func (f *fakeSource) Name() string { return f.name }
func (f *fakeSource) Search(_ context.Context, q string, t mods.Target, _, _ int) ([]mods.Project, int, error) {
	f.lastT = t
	return []mods.Project{{Source: f.name, ID: "lith", Name: "Lithium"}}, 1, nil
}
func (f *fakeSource) Project(_ context.Context, id string) (mods.Project, error) {
	if _, ok := f.versions[id]; !ok {
		return mods.Project{}, mods.ErrNotFound
	}
	return mods.Project{Source: f.name, ID: id, Name: strings.ToUpper(id[:1]) + id[1:], PageURL: "https://modrinth.com/mod/" + id}, nil
}
func (f *fakeSource) Versions(_ context.Context, id string, t mods.Target) ([]mods.Version, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastT = t
	return f.versions[id], nil
}

func ver(project, id, file string, at int, deps ...string) mods.Version {
	v := mods.Version{
		Source: mods.Modrinth, ProjectID: project, ID: id, Name: id, Channel: "release",
		Published: time.Date(2026, 1, at, 0, 0, 0, 0, time.UTC),
		File:      mods.File{URL: "https://cdn.modrinth.com/data/" + file, Name: file, SHA512: "abc"},
	}
	for _, d := range deps {
		v.Deps = append(v.Deps, mods.Dependency{ProjectID: d, Required: true})
	}
	return v
}

func modHarness(t *testing.T) (*harness, *fakeSource, string) {
	t.Helper()
	src := &fakeSource{name: mods.Modrinth, versions: map[string][]mods.Version{
		"lith":   {ver("lith", "L2", "lithium-2.jar", 2, "fapi"), ver("lith", "L1", "lithium-1.jar", 1)},
		"fapi":   {ver("fapi", "F1", "fabric-api-1.jar", 1)},
		"evil":   {{ProjectID: "evil", ID: "E1", Channel: "release", File: mods.File{URL: "https://example.org/x.jar", Name: "x.jar", SHA1: "a"}}},
		"badnam": {{ProjectID: "badnam", ID: "B1", Channel: "release", File: mods.File{URL: "https://cdn.modrinth.com/x", Name: "../x.jar", SHA1: "a"}}},
	}}
	h := newHarness(t, func(d *Deps) { d.Mods = map[string]mods.Source{mods.Modrinth: src} })
	in := h.create(t, nil)
	ctx := context.Background()
	if _, err := h.m.ModsInfo(ctx, in.ID); !errors.Is(err, ErrNoMods) {
		t.Fatalf("vanilla: %v", err)
	}
	if err := h.store.SetInstalled(ctx, in.ID, map[string]string{"flavor": "fabric", "version": "1.21.1"}); err != nil {
		t.Fatal(err)
	}
	return h, src, in.ID
}

func TestModsInstallWithDependency(t *testing.T) {
	h, src, id := modHarness(t)
	ctx := context.Background()
	info, err := h.m.ModsInfo(ctx, id)
	if err != nil || info.Dir != "mods" || info.Label != "Mods" || info.GameVersion != "1.21.1" {
		t.Fatalf("%v %+v", err, info)
	}
	if _, _, err := h.m.SearchMods(ctx, id, mods.Modrinth, "lith", 0, 10); err != nil {
		t.Fatal(err)
	}
	if src.lastT.ModrinthType != "mod" || strings.Join(src.lastT.ModrinthLoaders, ",") != "fabric" || src.lastT.GameVersion != "1.21.1" {
		t.Fatalf("target %+v", src.lastT)
	}
	if _, _, err := h.m.SearchMods(ctx, id, mods.Hangar, "x", 0, 10); !errors.Is(err, ErrNoSource) {
		t.Fatalf("hangar on fabric: %v", err)
	}

	done, err := h.m.InstallMod(ctx, id, mods.Modrinth, "lith", "L1", "admin")
	if err != nil || len(done) != 1 {
		t.Fatalf("%v %+v", err, done)
	}
	// Updating fetches the dependency too and drops the old file.
	found, err := h.m.ModUpdates(ctx, id, true)
	ups, errs := found.Updates, found.Errs
	if err != nil || len(errs) != 0 || len(ups) != 1 || ups[0].Latest.ID != "L2" {
		t.Fatalf("updates: %v %v %+v", err, errs, ups)
	}
	if done, err = h.m.UpdateMod(ctx, id, "lithium-1.jar", "admin"); err != nil || len(done) != 2 {
		t.Fatalf("update: %v %+v", err, done)
	}
	_, list, err := h.m.Mods(ctx, id)
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %+v", err, list)
	}
	for _, m := range list {
		if !m.Enabled || m.Missing {
			t.Fatalf("%+v", m)
		}
		if m.ProjectID == "fapi" && !m.Dependency {
			t.Fatalf("fabric api should be a dependency: %+v", m)
		}
	}
	if h.agent.file(id, "mods/lithium-1.jar") != "" || h.agent.file(id, "mods/lithium-2.jar") == "" {
		t.Fatal("old file kept or new file missing")
	}
	if d := h.agent.downloads[len(h.agent.downloads)-1]; d.GetSha512() != "abc" {
		t.Fatalf("checksum not passed: %+v", d)
	}
	if !strings.Contains(h.agent.file(id, "mods/.hearthkeep-mods.json"), `"projectId": "fapi"`) {
		t.Fatal("manifest not written")
	}

	// A file put there by hand is listed without a source.
	if err := os.WriteFile(filepath.Join(h.agent.dir, id, "mods", "manual.jar"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.m.SetModEnabled(ctx, id, "lithium-2.jar", false); err != nil {
		t.Fatal(err)
	}
	_, list, _ = h.m.Mods(ctx, id)
	var manual, lith *InstalledMod
	for i := range list {
		switch list[i].File {
		case "manual.jar":
			manual = &list[i]
		case "lithium-2.jar":
			lith = &list[i]
		}
	}
	if manual == nil || manual.Source != "" || lith == nil || lith.Enabled || lith.Missing {
		t.Fatalf("%+v", list)
	}
	if h.agent.file(id, "mods/lithium-2.jar.disabled") == "" {
		t.Fatal("not renamed")
	}
	if err := h.m.RemoveMod(ctx, id, "lithium-2.jar"); err != nil {
		t.Fatal(err)
	}
	if err := h.m.RemoveMod(ctx, id, "manual.jar"); err != nil {
		t.Fatal(err)
	}
	if _, list, _ = h.m.Mods(ctx, id); len(list) != 1 || list[0].ProjectID != "fapi" {
		t.Fatalf("after remove: %+v", list)
	}
	if err := h.m.RemoveMod(ctx, id, "nothing.jar"); !errors.Is(err, ErrModNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestModsRefuseOddFiles(t *testing.T) {
	h, _, id := modHarness(t)
	ctx := context.Background()
	before := len(h.agent.downloads)
	if _, err := h.m.InstallMod(ctx, id, mods.Modrinth, "evil", "", "admin"); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "refusing") {
		t.Fatalf("other host: %v", err)
	}
	if _, err := h.m.InstallMod(ctx, id, mods.Modrinth, "badnam", "", "admin"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad name: %v", err)
	}
	if err := h.m.SetModEnabled(ctx, id, "../x.jar", true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("path: %v", err)
	}
	if len(h.agent.downloads) != before {
		t.Fatal("downloaded anyway")
	}
}
