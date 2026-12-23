// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

const steve = "069a79f4-44e9-4726-a5be-fca90e38aaf5"

// gzipped NBT: a compound with the given content.
func packedNBT(content ...[]byte) string {
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	_, _ = zw.Write([]byte{10, 0, 0})
	for _, c := range content {
		_, _ = zw.Write(c)
	}
	_, _ = zw.Write([]byte{0})
	_ = zw.Close()
	return b.String()
}

func nbtInt(name string, v uint32) []byte {
	out := append([]byte{3, 0, byte(len(name))}, name...)
	return binary.BigEndian.AppendUint32(out, v)
}

// withSeason makes a Paper server with a world that was played in.
func withSeason(t *testing.T) (*harness, string) {
	t.Helper()
	h, id := onPaper(t)
	for p, c := range map[string]string{
		"world/level.dat":                             javaLevel("world", "1.21.4"),
		"world/region/r.0.0.mca":                      strings.Repeat("old world ", 5000),
		"world/stats/" + steve + ".json":              `{"stats":{"minecraft:custom":{"minecraft:play_time":7200000,"minecraft:jump":7}}}`,
		"world/playerdata/" + steve + ".dat":          packedNBT(nbtInt("XpLevel", 30), nbtInt("SpawnX", 9999)),
		"world/datapacks/pack.zip":                    "a data pack",
		"world_nether/DIM-1/region/r.0.0.mca":         "nether",
		"world_the_end/DIM1/region/r.0.0.mca":         "end",
		"plugins/HuskHomes.jar":                       "jar",
		"plugins/HuskHomes/config.yml":                "language: en",
		"plugins/HuskHomes/HuskHomesData.db":          "homes",
		"plugins/GriefPreventionData/ClaimData/1.yml": "claim",
		"plugins/GriefPreventionData/config.yml":      "claims: 1",
		"plugins/LuckPerms/luckperms.mv.db":           "ranks",
		"bluemap/web/index.html":                      "map",
		"whitelist.json":                              `[{"uuid":"` + steve + `","name":"Steve"}]`,
		"usercache.json":                              `[{"uuid":"` + steve + `","name":"Steve"}]`,
	} {
		h.writeFile(t, id, p, c)
	}
	ctx := context.Background()
	if _, err := h.m.SaveSettings(ctx, id, map[string]any{"difficulty": "hard", "white_list": true, "level_seed": "old seed"}); err != nil {
		t.Fatal(err)
	}
	return h, id
}

// files are a server's files, without the panel's own folder.
func (h *harness) files(t *testing.T, id string) map[string]string {
	t.Helper()
	root := filepath.Join(h.agent.dir, id)
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if strings.HasPrefix(rel, ".hearthkeep/") && !strings.HasPrefix(rel, seasonsDir) {
			return nil
		}
		b, err := os.ReadFile(p)
		out[rel] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameFiles(t *testing.T, got, want map[string]string) {
	t.Helper()
	for _, p := range slices.Sorted(maps.Keys(want)) {
		if v, ok := got[p]; !ok {
			t.Errorf("%s is gone", p)
		} else if v != want[p] {
			t.Errorf("%s changed", p)
		}
	}
	for p := range got {
		if _, ok := want[p]; !ok {
			t.Errorf("%s was left behind", p)
		}
	}
}

var usual = SeasonCarry{Plugins: true, Settings: true, Gamerules: true, Whitelist: true}

func (h *harness) newSeason(t *testing.T, id string, c SeasonCarry) error {
	t.Helper()
	done, err := h.m.StartSeason(context.Background(), id, SeasonRequest{Name: "Season 1", Seed: "new seed", Carry: c, Confirm: "Fast"})
	if err != nil {
		t.Fatal(err)
	}
	return wait(t, done)
}

func TestSeason(t *testing.T) {
	h, id := withSeason(t)
	ctx := context.Background()
	h.putRules(t, id, "game_rules-26.4.1.dat", "world/data/minecraft/game_rules.dat", time.Now())
	before := h.files(t, id)

	pre, err := h.m.PreviewSeason(ctx, id, usual)
	if err != nil {
		t.Fatal(err)
	}
	var items []string
	for _, i := range pre.Items {
		items = append(items, i.Kind+" "+i.Path)
	}
	want := []string{"world world", "world world_nether", "world world_the_end", "map bluemap",
		"pluginData plugins/GriefPreventionData/ClaimData", "pluginData plugins/HuskHomes/HuskHomesData.db"}
	if !slices.Equal(items, want) {
		t.Fatalf("items %q", items)
	}
	if _, err := h.m.StartSeason(ctx, id, SeasonRequest{Name: "Season 1", Carry: usual, Confirm: "fast"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("without the exact name: %v", err)
	}
	if err := h.newSeason(t, id, usual); err != nil {
		t.Fatal(err)
	}

	got := h.files(t, id)
	for _, gone := range []string{"world/level.dat", "world/region/r.0.0.mca", "world/stats/" + steve + ".json", "world_nether/DIM-1/region/r.0.0.mca",
		"plugins/HuskHomes/HuskHomesData.db", "plugins/GriefPreventionData/ClaimData/1.yml", "bluemap/web/index.html"} {
		if _, ok := got[gone]; ok {
			t.Errorf("%s is still there", gone)
		}
	}
	for _, kept := range []string{"plugins/HuskHomes.jar", "plugins/HuskHomes/config.yml", "plugins/LuckPerms/luckperms.mv.db", "whitelist.json", "world/datapacks/pack.zip"} {
		if got[kept] != before[kept] {
			t.Errorf("%s was not kept", kept)
		}
	}
	if p := got["server.properties"]; !strings.Contains(p, "level-seed=new seed") || !strings.Contains(p, "difficulty=hard") {
		t.Errorf("settings:\n%s", p)
	}
	for p := range got {
		if strings.HasPrefix(p, seasonsDir) && p != seasonsDir+"/season-1.zip" {
			t.Errorf("%s was left behind", p)
		}
	}

	seasons, err := h.store.Seasons(ctx, id)
	if err != nil || len(seasons) != 2 {
		t.Fatalf("%+v %v", seasons, err)
	}
	if s := seasons[1]; s.Name != "Season 1" || s.EndedAt == nil || s.ArchiveSize == 0 {
		t.Errorf("finished season: %+v", s)
	}
	if ps, _ := h.store.PlayerStats(ctx, id, 1, "world"); len(ps) != 1 || ps[0].Name != "Steve" {
		t.Errorf("final leaderboard: %+v", ps)
	}
	if ps, _ := h.store.PlayerStats(ctx, id, 2, "world"); len(ps) != 0 {
		t.Errorf("the new season starts with numbers: %+v", ps)
	}

	// The archive has the whole old world.
	var buf bytes.Buffer
	_, size, fetch, err := h.m.OpenSeasonArchive(ctx, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := fetch(ctx, &buf); err != nil || int64(buf.Len()) != size {
		t.Fatalf("%d of %d bytes, %v", buf.Len(), size, err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), size)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"world/level.dat", "world_nether/DIM-1/region/r.0.0.mca", "plugins/HuskHomes/HuskHomesData.db"} {
		f, err := zr.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		_, _ = b.ReadFrom(f)
		if b.String() != before[p] {
			t.Errorf("%s in the archive is different", p)
		}
	}

	// Deleting the archive keeps the season.
	if err := h.m.DeleteSeasonArchive(ctx, id, 1); err != nil {
		t.Fatal(err)
	}
	if seasons, _ = h.store.Seasons(ctx, id); len(seasons) != 2 || seasons[1].Archive != "" {
		t.Errorf("%+v", seasons)
	}
	if _, _, _, err := h.m.OpenSeasonArchive(ctx, id, 1); !errors.Is(err, ErrFileMissing) {
		t.Errorf("a deleted archive: %v", err)
	}
}

func TestSeasonCarriesPlayers(t *testing.T) {
	h, id := withSeason(t)
	ctx := context.Background()
	c := SeasonCarry{Plugins: true, Inventories: true, Stats: true, PluginData: true}
	if err := h.newSeason(t, id, c); err != nil {
		t.Fatal(err)
	}
	got := h.files(t, id)
	if got["plugins/HuskHomes/HuskHomesData.db"] != "homes" {
		t.Error("plugin data was not kept")
	}
	if _, ok := got["whitelist.json"]; ok {
		t.Error("the whitelist was kept")
	}
	if p := got["server.properties"]; !strings.Contains(p, "white-list=true") || !strings.Contains(p, "difficulty=easy") {
		t.Errorf("settings start over, but never who may join:\n%s", p)
	}
	if got["world/stats/"+steve+".json"] == "" {
		t.Error("stats were not kept")
	}
	if ps, _ := h.store.PlayerStats(ctx, id, 2, "world"); len(ps) != 1 {
		t.Errorf("%+v", ps)
	}
	if ys, _ := h.store.YearCounts(ctx, id, time.Now().Year()); len(ys) != 2 || ys[0].To["jumps"]+ys[1].To["jumps"]-ys[0].From["jumps"]-ys[1].From["jumps"] != 7 {
		t.Errorf("carried numbers count twice in the year: %+v", ys)
	}
	if got["world/playerdata/"+steve+".dat"] != "" {
		t.Error("a player would start at the old place")
	}

	// The new world is there: players get their things, at its spawn.
	h.agent.set(func() { h.agent.readyLine = "Done (1.0s)! For help, type \"help\"" })
	spawn := append([]byte{10, 0, 4}, "Data"...)
	spawn = append(append(append(append(spawn, nbtInt("SpawnX", 16)...), nbtInt("SpawnY", 70)...), nbtInt("SpawnZ", 32)...), 0)
	h.writeFile(t, id, "world/level.dat", packedNBT(spawn))
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "players have their things", func() bool {
		_, err := os.Stat(filepath.Join(h.agent.dir, id, seasonsPlayers))
		_, err2 := os.Stat(filepath.Join(h.agent.dir, id, "world/playerdata", steve+".dat"))
		return errors.Is(err, fs.ErrNotExist) && err2 == nil
	})
	zr, err := gzip.NewReader(strings.NewReader(h.agent.file(id, "world/playerdata/"+steve+".dat")))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	_, _ = b.ReadFrom(zr)
	if s := b.String(); !strings.Contains(s, "XpLevel") || strings.Contains(s, "SpawnX") || !strings.Contains(s, "Pos") {
		t.Errorf("player file: %q", s)
	}
}

// A power cut at any step ends with everything as before, or with a
// finished change; and so does a second one while the first is undone.
func TestSeasonPowerCut(t *testing.T) {
	var steps []string
	h, id := withSeason(t)
	h.m.seasonCut = func(s string) bool { steps = append(steps, s); return false }
	if err := h.newSeason(t, id, SeasonCarry{Plugins: true, Settings: true, Inventories: true, Stats: true}); err != nil {
		t.Fatal(err)
	}
	if len(steps) < 12 || steps[len(steps)-1] != "tidy" {
		t.Fatalf("steps %q", steps)
	}
	for i, at := range steps {
		t.Run(at, func(t *testing.T) {
			h, id := withSeason(t)
			before, ctx := h.files(t, id), context.Background()
			h.m.seasonCut = func(s string) bool { return s == at }
			done, err := h.m.StartSeason(ctx, id, SeasonRequest{Name: "Season 1", Carry: SeasonCarry{Plugins: true, Settings: true, Inventories: true, Stats: true}, Confirm: "Fast"})
			if err == nil {
				err = wait(t, done)
			}
			if !errors.Is(err, errSeasonCut) {
				t.Fatal(err)
			}
			// The power goes again after each file that is put back.
			for range 20 {
				undone := 0
				h.m.seasonCut = func(s string) bool { undone++; return strings.HasPrefix(s, "undo") && undone == 2 }
				h.m.resumeSeasons(ctx)
			}
			h.m.seasonCut = nil
			if err := h.m.resumeSeason(ctx, id); err != nil {
				t.Fatal(err)
			}
			seasons, err := h.store.Seasons(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if i == len(steps)-1 {
				got := h.files(t, id)
				if len(seasons) != 2 || got[seasonsDir+"/season-1.zip"] == "" || got["world/level.dat"] != "" || got[seasonsOld+"/world/level.dat"] != "" {
					t.Errorf("not finished: %+v %q", seasons, slices.Sorted(maps.Keys(got)))
				}
				return
			}
			if len(seasons) != 1 || seasons[0].EndedAt != nil {
				t.Errorf("seasons %+v", seasons)
			}
			sameFiles(t, h.files(t, id), before)
			if step, _ := h.m.SeasonStep(ctx, id); step != "" {
				t.Errorf("still at %s", step)
			}
		})
	}
}

// A damaged archive or a full disk stops everything before the old world
// is touched, and the server comes back.
func TestSeasonRefused(t *testing.T) {
	h, id := withSeason(t)
	ctx := context.Background()
	h.agent.set(func() { h.agent.readyLine = "Done (1.0s)! For help, type \"help\"" })
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, id, StateRunning)
	before := h.files(t, id)
	same := func(what string) {
		t.Helper()
		h.waitState(t, id, StateRunning)
		got := h.files(t, id)
		delete(got, "server.properties")
		want := maps.Clone(before)
		delete(want, "server.properties") // starting writes it
		sameFiles(t, got, want)
		if ss, _ := h.store.Seasons(ctx, id); len(ss) != 1 {
			t.Errorf("%s ended the season", what)
		}
	}
	h.m.seasonCut = func(s string) bool {
		if s == SeasonChecking { // the disk drops a byte
			p := filepath.Join(h.agent.dir, id, seasonsDir, "season-1.zip")
			b, err := os.ReadFile(p)
			if err != nil {
				t.Error(err)
			}
			b[bytes.Index(b, []byte("r.0.0.mca"))+len("r.0.0.mca")+20] ^= 1 // inside that file
			_ = os.WriteFile(p, b, 0o600)
		}
		return false
	}
	if err := h.newSeason(t, id, usual); err == nil || !strings.Contains(err.Error(), "check") {
		t.Fatalf("a damaged archive: %v", err)
	}
	same("a damaged archive")
	h.m.seasonCut = nil
	h.agent.set(func() { h.agent.diskFree = 1 })
	if err := h.newSeason(t, id, usual); !errors.Is(err, ErrState) {
		t.Fatalf("a full disk: %v", err)
	}
	same("a full disk")
}

// Backups leave the archives out, and a restore keeps them.
func TestSeasonArchiveAndBackups(t *testing.T) {
	h, id := withSeason(t)
	ctx := context.Background()
	_, done, err := h.m.Backup(ctx, id, BackupRequest{Kind: store.BackupManual})
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	if err := h.newSeason(t, id, usual); err != nil {
		t.Fatal(err)
	}
	b, err := h.m.Backups(ctx, id)
	if err != nil || len(b) != 1 {
		t.Fatal(b, err)
	}
	done, err = h.m.Restore(ctx, id, RestoreRequest{BackupID: b[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	got := h.files(t, id)
	if got[seasonsDir+"/season-1.zip"] == "" || got["world/level.dat"] == "" {
		t.Errorf("after a restore: %q", slices.Sorted(maps.Keys(got)))
	}
	res, err := h.agent.VerifyArchive(ctx, connect.NewRequest(&agentv1.VerifyArchiveRequest{InstanceId: id, Path: seasonsDir + "/season-1.zip",
		Paths: []string{"world", "world_nether", "world_the_end", "plugins/HuskHomes/HuskHomesData.db", "plugins/GriefPreventionData/ClaimData"}}))
	if err != nil || res.Msg.GetFiles() == 0 {
		t.Errorf("the archive after a restore: %v", err)
	}
	c, err := h.m.Clone(ctx, id, "Copy", "me")
	if err != nil {
		t.Fatal(err)
	}
	for p := range h.files(t, c.ID) {
		if strings.HasPrefix(p, seasonsDir) {
			t.Errorf("the copy has %s", p)
		}
	}
}
