// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // the checksum modpacks use
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// packSite is a Modrinth with one modpack.
type packSite struct {
	fakeSource
	mu    sync.Mutex
	packs map[string][]byte // by version
	order []string
	infos map[string]mods.Info
	needs map[string][]string // version to projects
}

func (s *packSite) SearchPacks(context.Context, string, string, string, int, int) ([]mods.PackProject, int, error) {
	return []mods.PackProject{{Project: mods.Project{ID: "pack", Name: "Cosy"}, Mods: 200}}, 1, nil
}

func (s *packSite) Project(_ context.Context, id string) (mods.Project, error) {
	return mods.Project{Source: mods.Modrinth, ID: id, Name: "Cosy", PageURL: "https://modrinth.com/modpack/cosy"}, nil
}

func (s *packSite) PackVersions(context.Context, string) ([]mods.PackVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []mods.PackVersion
	for _, v := range slices.Backward(s.order) {
		sum := sha512.Sum512(s.packs[v])
		out = append(out, mods.PackVersion{Version: mods.Version{
			ID: v, Name: v, Channel: "release", File: mods.File{URL: "https://cdn.modrinth.com/" + v + ".mrpack", SHA512: hex.EncodeToString(sum[:])},
		}, GameVersions: []string{"1.21.4"}})
	}
	return out, nil
}

func (s *packSite) Infos(_ context.Context, ids []string) (map[string]mods.Info, error) {
	out := map[string]mods.Info{}
	for _, id := range ids {
		in, ok := s.infos[id]
		if !ok {
			in = mods.Info{ID: id, Name: strings.TrimLeft(id, "0"), ServerSide: "required"}
		}
		out[id] = in
	}
	return out, nil
}

func (s *packSite) VersionInfos(_ context.Context, ids []string) (map[string]mods.VersionInfo, error) {
	out := map[string]mods.VersionInfo{}
	for _, id := range ids {
		out[id] = mods.VersionInfo{Name: strings.TrimLeft(id, "0"), Requires: s.needs[id]}
	}
	return out, nil
}

func (s *packSite) ByHash(context.Context, []string) (map[string]mods.FileInfo, error) {
	return map[string]mods.FileInfo{}, nil
}

func (s *packSite) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.packs[strings.TrimSuffix(path.Base(r.URL.Path), ".mrpack")]
	code := http.StatusOK
	if !ok {
		code = http.StatusNotFound
	}
	return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(b)), Header: http.Header{}, Request: r}, nil
}

// pad makes an ID as long as Modrinth's.
func pad(s string) string { return strings.Repeat("0", 8-len(s)) + s }

type packMod struct{ project, version, file, server string }

func (s *packSite) add(t *testing.T, version string, ms []packMod, overrides map[string]string) {
	t.Helper()
	type file struct {
		Path   string            `json:"path"`
		Hashes map[string]string `json:"hashes"`
		Env    map[string]string `json:"env,omitempty"`
		URLs   []string          `json:"downloads"`
		Size   int               `json:"fileSize"`
	}
	ix := map[string]any{"formatVersion": 1, "game": "minecraft", "versionId": version, "name": "Cosy",
		"dependencies": map[string]string{"minecraft": "1.21.4"}}
	var fs []file
	for _, m := range ms {
		url := fmt.Sprintf("https://cdn.modrinth.com/data/%s/versions/%s/%s", pad(m.project), pad(m.version), m.file)
		body := []byte("jar from " + url)           // what the fake agent writes
		a, b := sha1.Sum(body), sha512.Sum512(body) //nolint:gosec // see import
		f := file{Path: "mods/" + m.file, Hashes: map[string]string{"sha1": hex.EncodeToString(a[:]), "sha512": hex.EncodeToString(b[:])}, URLs: []string{url}, Size: len(body)}
		if m.server != "" {
			f.Env = map[string]string{"client": "required", "server": m.server}
		}
		fs = append(fs, f)
	}
	ix["files"] = fs
	data, err := json.Marshal(ix)
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]string{"modrinth.index.json": string(data)}
	for p, c := range overrides {
		all["overrides/"+p] = c
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for n, c := range all {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(w, c)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.packs[version] = buf.Bytes()
	s.order = append(s.order, version)
}

func packHarness(t *testing.T) (*harness, *packSite) {
	t.Helper()
	s := &packSite{fakeSource: fakeSource{name: mods.Modrinth}, packs: map[string][]byte{}, infos: map[string]mods.Info{}, needs: map[string][]string{}}
	h := newHarness(t, func(d *Deps) {
		d.Mods = map[string]mods.Source{mods.Modrinth: s}
		d.PackDir, d.PackHTTP = t.TempDir(), &http.Client{Transport: s}
	})
	return h, s
}

func ref(v string) ModpackRef {
	return ModpackRef{Source: mods.Modrinth, ProjectID: "pack", VersionID: v}
}

func (h *harness) createPack(t *testing.T, r ModpackRef) (store.Instance, error) {
	t.Helper()
	in, err := h.m.Create(context.Background(), CreateInput{Name: "Pack", TemplateID: "minecraft-java", AcceptEULA: true, By: "admin", Modpack: &r})
	if err != nil {
		return in, err
	}
	eventually(t, "install to end", func() bool {
		got, err := h.m.Get(context.Background(), in.ID)
		return err == nil && got.InstallState != store.Installing && h.m.Status(got).State != StateInstalling
	})
	return h.m.Get(context.Background(), in.ID)
}

func TestModpackInstall(t *testing.T) {
	h, s := packHarness(t)
	ctx := context.Background()
	s.add(t, "v1", []packMod{{"a", "a1", "a-1.jar", "required"}, {"c", "c1", "c-1.jar", "unsupported"}, {"b", "b1", "b-1.jar", "optional"}},
		map[string]string{"config/x.toml": "one", "server.properties": "motd=theirs\nlevel-type=flat\n", "options.txt": "no"})
	p, err := h.m.PreviewModpack(ctx, ref("v1"))
	if err != nil || p.Mods != 2 || p.Name != "Cosy" || p.Version != "v1" || len(p.Left) != 1 {
		t.Fatalf("preview: %+v, %v", p, err)
	}
	h.agent.mu.Lock()
	h.agent.failDownload = "b-1.jar"
	h.agent.mu.Unlock()
	in, err := h.createPack(t, ref("v1"))
	if err != nil || in.InstallState != store.InstallFailed {
		t.Fatalf("interrupted: %+v, %v", in, err)
	}
	if mp, err := h.m.Modpack(ctx, in.ID); err != nil || !mp.Pending {
		t.Fatalf("still to do: %+v, %v", mp, err)
	}
	h.agent.mu.Lock()
	h.agent.failDownload, h.agent.downloads = "", nil
	h.agent.mu.Unlock()
	if err := h.m.Install(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateStopped)
	in, _ = h.m.Get(ctx, in.ID)
	if in.Install["version"] != "1.21.4" || in.Install["modpack"] != "modrinth/pack/v1" {
		t.Errorf("install: %v", in.Install)
	}
	if h.agent.file(in.ID, "mods/a-1.jar") == "" || h.agent.file(in.ID, "mods/b-1.jar") == "" || h.agent.file(in.ID, "mods/c-1.jar") != "" ||
		h.agent.file(in.ID, "config/x.toml") != "one" || h.agent.file(in.ID, "options.txt") != "" {
		t.Error("wrong files on the server")
	}
	h.agent.mu.Lock()
	for _, d := range h.agent.downloads {
		if strings.HasSuffix(d.GetUrl(), "a-1.jar") {
			t.Error("downloaded a file again that was already there")
		}
		if strings.HasSuffix(d.GetUrl(), "b-1.jar") && (d.GetSha1() == "" || d.GetSha512() == "") {
			t.Error("a download without checksums")
		}
	}
	h.agent.mu.Unlock()
	if props := h.agent.file(in.ID, "server.properties"); !strings.Contains(props, "level-type=flat") || !strings.Contains(props, "rcon.password=") {
		t.Errorf("server.properties: %s", props)
	}
	if _, err := h.m.CheckVersion(ctx, in.ID, "", "1.21.4"); !errors.Is(err, ErrModpackVersion) {
		t.Errorf("changing the version by hand: %v", err)
	}
	if _, err := h.m.SaveSettings(ctx, in.ID, map[string]any{"flavor": "paper"}); err != nil {
		t.Fatal(err)
	}
	if err := h.m.Install(ctx, in.ID); !errors.Is(err, ErrModpackVersion) {
		t.Errorf("another server type: %v", err)
	}
	c, err := h.m.Clone(ctx, in.ID, "", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if mp, err := h.m.Modpack(ctx, c.ID); err != nil || mp.Version != "v1" {
		t.Errorf("copy: %+v, %v", mp, err)
	}
}

func TestModpackLeavesOutClientMods(t *testing.T) {
	h, s := packHarness(t)
	// The pack says every mod is for both sides.
	s.infos[pad("hud")] = mods.Info{ID: pad("hud"), Name: "HUD", ServerSide: "unsupported"}
	s.infos[pad("lib")] = mods.Info{ID: pad("lib"), Name: "Lib", ServerSide: "unsupported"}
	s.infos[pad("deep")] = mods.Info{ID: pad("deep"), Name: "Deep", ServerSide: "unsupported"}
	s.needs[pad("a1")] = []string{pad("lib")}
	s.needs[pad("l1")] = []string{pad("deep")}
	s.add(t, "v1", []packMod{{"a", "a1", "a.jar", "required"}, {"hud", "h1", "hud.jar", "required"}, {"lib", "l1", "lib.jar", "required"}, {"deep", "d1", "deep.jar", "required"}}, nil)
	p, err := h.m.PreviewModpack(context.Background(), ref("v1"))
	if err != nil || len(p.Left) != 1 || p.Left[0].Path != "mods/hud.jar" || p.Mods != 3 {
		t.Fatalf("%+v, %v", p, err)
	}
	// A pack that tells them apart is believed.
	s.add(t, "v2", []packMod{{"hud", "h1", "hud.jar", "required"}, {"x", "x1", "x.jar", "unsupported"}}, nil)
	if p, err = h.m.PreviewModpack(context.Background(), ref("v2")); err != nil || p.Mods != 1 {
		t.Fatalf("%+v, %v", p, err)
	}
}

func TestModpackGuards(t *testing.T) {
	h, s := packHarness(t)
	s.add(t, "v1", []packMod{{"a", "a1", "a.jar", ""}}, nil)
	h.agent.mu.Lock()
	h.agent.memTotal, h.agent.memFree = 4096, 2048
	h.agent.mu.Unlock()
	if _, err := h.createPack(t, ref("v1")); !errors.Is(err, ErrLowMemory) {
		t.Fatalf("low memory: %v", err)
	}
	if list, _ := h.store.Instances(context.Background()); len(list) != 0 {
		t.Error("a server was made anyway")
	}
	r := ref("v1")
	in, err := h.m.Create(context.Background(), CreateInput{Name: "P", TemplateID: "minecraft-java", AcceptEULA: true, Modpack: &r, AcceptLowMemory: true})
	if err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateStopped)
	if _, err := h.m.Create(context.Background(), CreateInput{Name: "P", TemplateID: "minecraft-bedrock", AcceptEULA: true, Modpack: &r}); !errors.Is(err, ErrInvalid) {
		t.Errorf("Bedrock: %v", err)
	}
	// A file that is not what the site announced.
	s.mu.Lock()
	sum := s.packs["v1"]
	s.mu.Unlock()
	if _, err := h.m.fetchPack(context.Background(), mods.File{URL: "https://cdn.modrinth.com/v1.mrpack", SHA512: strings.Repeat("0", 128)}); !errors.Is(err, ErrSite) || len(sum) == 0 {
		t.Errorf("wrong checksum: %v", err)
	}
	if _, err := h.m.fetchPack(context.Background(), mods.File{URL: "https://example.org/v1.mrpack", SHA512: "x"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("other host: %v", err)
	}
}

func TestModpackUpload(t *testing.T) {
	h, s := packHarness(t)
	ctx := context.Background()
	s.add(t, "v1", []packMod{{"a", "a1", "a.jar", ""}}, nil)
	data := s.packs["v1"]
	id, _, err := h.m.UploadModpack("", 0, data[:100])
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.m.UploadModpack(id, 5000000, data[100:]); err == nil {
		t.Error("a hole in the file was accepted")
	}
	if _, _, err := h.m.UploadModpack("../../x12345", 5, data); !errors.Is(err, ErrInvalid) {
		t.Errorf("odd ID: %v", err)
	}
	if _, size, err := h.m.UploadModpack(id, 100, data[100:]); err != nil || size != int64(len(data)) {
		t.Fatal(size, err)
	}
	in, err := h.createPack(t, ModpackRef{Source: SourceUpload, Upload: id})
	if err != nil || in.InstallState != store.InstallInstalled {
		t.Fatal(in.InstallState, in.InstallError, err)
	}
	var got bytes.Buffer
	if err := h.m.ModpackDownload(ctx, in.ID, &got); err != nil || !bytes.Equal(got.Bytes(), data) {
		t.Errorf("the pack for players: %d bytes, %v", got.Len(), err)
	}
	if _, err := h.m.PreviewModpack(ctx, ModpackRef{Source: SourceUpload, Upload: "aaaaaaaaaaaa"}); !errors.Is(err, ErrState) {
		t.Errorf("no such upload: %v", err)
	}
}

func updateHarness(t *testing.T) (*harness, *packSite, string) {
	t.Helper()
	h, s := packHarness(t)
	s.add(t, "v1", []packMod{{"a", "a1", "a-1.jar", ""}, {"b", "b1", "b-1.jar", ""}, {"off", "o1", "off-1.jar", ""}, {"gone", "g1", "gone-1.jar", ""}, {"old", "x1", "old-1.jar", ""}, {"own", "w1", "own-1.jar", ""}},
		map[string]string{"config/same.toml": "s", "config/plain.toml": "1", "config/mine.toml": "1", "config/both.toml": "1", "config/drop.toml": "1", "config/keep.toml": "1"})
	in, err := h.createPack(t, ref("v1"))
	if err != nil || in.InstallState != store.InstallInstalled {
		t.Fatal(in.InstallError, err)
	}
	ctx, id := context.Background(), in.ID
	h.writeFile(t, id, "config/same.toml", "edited, and the pack leaves it")
	h.writeFile(t, id, "config/both.toml", "edited")
	h.writeFile(t, id, "config/keep.toml", "edited")
	h.writeFile(t, id, "mods/extra.jar", "by hand")
	if err := h.m.Move(ctx, id, "mods/off-1.jar", "mods/off-1.jar.disabled"); err != nil {
		t.Fatal(err)
	}
	if err := h.m.DeleteFiles(ctx, id, []string{"mods/gone-1.jar"}); err != nil {
		t.Fatal(err)
	}
	s.add(t, "v2", []packMod{{"a", "a2", "a-2.jar", ""}, {"b", "b1", "b-1.jar", ""}, {"off", "o2", "off-2.jar", ""}, {"gone", "g2", "gone-2.jar", ""}, {"new", "n1", "new-1.jar", ""}, {"own", "w1", "own-1.jar", ""}},
		map[string]string{"config/same.toml": "s", "config/plain.toml": "2", "config/mine.toml": "1", "config/both.toml": "2", "config/new.toml": "2"})
	return h, s, id
}

func TestModpackUpdate(t *testing.T) {
	h, _, id := updateHarness(t)
	ctx := context.Background()
	mp, err := h.m.Modpack(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if v, name, err := h.m.ModpackUpdate(ctx, mp); v != "v2" || name != "v2" || err != nil {
		t.Errorf("newer version: %q, %v", v, err)
	}
	c, err := h.m.CheckModpack(ctx, id, ref("v2"))
	if err != nil {
		t.Fatal(err)
	}
	names := func(cs []ModpackChange) string {
		var out []string
		for _, c := range cs {
			out = append(out, strings.TrimLeft(c.Name, "0"))
		}
		return strings.Join(out, " ")
	}
	if names(c.Added) != "new" || names(c.Updated) != "a off" || names(c.Removed) != "old" {
		t.Errorf("mods: +%v ~%v -%v", c.Added, c.Updated, c.Removed)
	}
	if c.Files != 3 || strings.Join(c.Conflicts, " ") != "config/both.toml" || !slices.Contains(c.Kept, "config/keep.toml") || len(c.Kept) != 2 || strings.Join(c.Own, " ") != "extra" {
		t.Errorf("files %d, conflicts %v, kept %v, own %v", c.Files, c.Conflicts, c.Kept, c.Own)
	}
	if h.agent.file(id, "mods/a-1.jar") == "" || h.agent.file(id, "config/plain.toml") != "1" {
		t.Error("the check changed something")
	}
	if err := h.m.UpdateModpack(ctx, id, ModpackUpdateRequest{Ref: ref("v2"), Confirm: "x"}); !errors.Is(err, ErrCheckOutdated) {
		t.Errorf("without confirming: %v", err)
	}
	if err := h.m.UpdateModpack(ctx, id, ModpackUpdateRequest{Ref: ref("v2"), Confirm: c.Confirm, By: "admin"}); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, id, StateStopped)
	if st := h.state(t, id); st.Message != "" {
		t.Fatal(st.Message)
	}
	for p, want := range map[string]string{
		"config/same.toml": "edited, and the pack leaves it", "config/plain.toml": "2", "config/mine.toml": "1", "config/both.toml": "edited",
		"config/drop.toml": "", "config/keep.toml": "edited", "config/new.toml": "2", "mods/extra.jar": "by hand",
	} {
		if got := h.agent.file(id, p); got != want {
			t.Errorf("%s = %q, want %q", p, got, want)
		}
	}
	for p, want := range map[string]bool{
		"mods/a-1.jar": false, "mods/a-2.jar": true, "mods/b-1.jar": true, "mods/off-1.jar.disabled": false, "mods/off-2.jar.disabled": true, "mods/off-2.jar": false,
		"mods/gone-2.jar": false, "mods/old-1.jar": false, "mods/new-1.jar": true, changeJournal: false,
	} {
		if got := h.agent.file(id, p) != ""; got != want {
			t.Errorf("%s there: %v", p, got)
		}
	}
	in, _ := h.m.Get(ctx, id)
	if in.Install["modpack"] != "modrinth/pack/v2" {
		t.Errorf("install: %v", in.Install)
	}
	if mp, err := h.m.Modpack(ctx, id); err != nil || mp.Version != "v2" || mp.By != "admin" {
		t.Errorf("%+v, %v", mp, err)
	}
	if again, err := h.m.CheckModpack(ctx, id, ref("v2")); err != nil || again.Files+len(again.Added)+len(again.Updated)+len(again.Removed)+len(again.Conflicts) != 0 {
		t.Errorf("a second time: %+v, %v", again, err)
	}
}

func TestModpackUpdateTakesThePacksFile(t *testing.T) {
	h, _, id := updateHarness(t)
	ctx := context.Background()
	c, err := h.m.CheckModpack(ctx, id, ref("v2"))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.m.UpdateModpack(ctx, id, ModpackUpdateRequest{Ref: ref("v2"), Confirm: c.Confirm, Take: []string{"config/keep.toml"}}); !errors.Is(err, ErrCheckOutdated) {
		t.Errorf("a file that is no conflict: %v", err)
	}
	if err := h.m.UpdateModpack(ctx, id, ModpackUpdateRequest{Ref: ref("v2"), Confirm: c.Confirm, Take: []string{"config/both.toml"}}); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, id, StateStopped)
	if got := h.agent.file(id, "config/both.toml"); got != "2" {
		t.Errorf("both.toml = %q", got)
	}
}

func TestModpackUpdateFailurePutsEverythingBack(t *testing.T) {
	for _, fail := range []string{"new-1.jar", "server.jar"} {
		t.Run(fail, func(t *testing.T) {
			h, _, id := updateHarness(t)
			ctx := context.Background()
			files := []string{"mods/a-1.jar", "mods/off-1.jar.disabled", "mods/old-1.jar", "mods/extra.jar", "config/plain.toml", "config/both.toml", "config/drop.toml", modpackState, "mods/" + modManifest, "server.jar"}
			before := map[string]string{}
			for _, f := range files {
				before[f] = h.agent.file(id, f)
				if before[f] == "" {
					t.Fatal("nothing at " + f)
				}
			}
			c, err := h.m.CheckModpack(ctx, id, ref("v2"))
			if err != nil {
				t.Fatal(err)
			}
			h.agent.mu.Lock()
			h.agent.failDownload = fail
			h.agent.mu.Unlock()
			if err := h.m.UpdateModpack(ctx, id, ModpackUpdateRequest{Ref: ref("v2"), Confirm: c.Confirm, Take: c.Conflicts}); err != nil {
				t.Fatal(err)
			}
			h.waitState(t, id, StateStopped)
			if st := h.state(t, id); st.Message == "" {
				t.Error("no failure reported")
			}
			for f, want := range before {
				if got := h.agent.file(id, f); got != want {
					t.Errorf("%s changed: %.60q", f, got)
				}
			}
			for _, f := range []string{"mods/a-2.jar", "mods/new-1.jar", "config/new.toml", changeJournal} {
				if h.agent.file(id, f) != "" {
					t.Errorf("%s was left behind", f)
				}
			}
		})
	}
}

func TestModpackUpdateInterrupted(t *testing.T) {
	h, _, id := updateHarness(t)
	ctx := context.Background()
	in, _ := h.m.Get(ctx, id)
	c, o, err := h.m.checkModpack(ctx, id, ref("v2"))
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	if err := h.m.swapModpack(ctx, id, &modpackChange{check: c, pack: o, by: "admin"}); err != nil {
		t.Fatal(err)
	}
	if h.agent.file(id, "mods/a-2.jar") == "" {
		t.Fatal("not swapped")
	}
	// The panel stops before the server is installed: everything goes back.
	if err := h.m.undoUnfinished(ctx, in); err != nil {
		t.Fatal(err)
	}
	if h.agent.file(id, "mods/a-1.jar") == "" || h.agent.file(id, "mods/a-2.jar") != "" || h.agent.file(id, "config/plain.toml") != "1" {
		t.Error("not put back")
	}
	if mp, _ := h.m.Modpack(ctx, id); mp == nil || mp.Version != "v1" {
		t.Errorf("%+v", mp)
	}
	// It stops after that: the new version stays.
	if err := h.m.swapModpack(ctx, id, &modpackChange{check: c, pack: o, by: "admin"}); err != nil {
		t.Fatal(err)
	}
	in.Install["modpack"] = c.next.key()
	if err := h.m.undoUnfinished(ctx, in); err != nil {
		t.Fatal(err)
	}
	if mp, _ := h.m.Modpack(ctx, id); mp == nil || mp.Version != "v2" || h.agent.file(id, "mods/a-2.jar") == "" || h.agent.file(id, changeJournal) != "" {
		t.Errorf("%+v", mp)
	}
}
