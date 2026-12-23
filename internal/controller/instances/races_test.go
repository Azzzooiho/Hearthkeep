// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/racing"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// raceServer creates an installed Assetto Corsa server with some content.
func (h *harness) raceServer(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	in, err := h.m.Create(ctx, CreateInput{Name: "AC", TemplateID: "assetto-corsa", By: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the end of the install", func() bool {
		x, err := h.m.Get(ctx, in.ID)
		return err == nil && h.m.Status(x).Busy == ""
	})
	if err := h.store.SetInstalled(ctx, in.ID, nil); err != nil {
		t.Fatal(err)
	}
	h.writeFile(t, in.ID, "cfg/server_cfg.ini", "[SERVER]\nNAME=x\nTRACK=imola\nADMIN_PASSWORD=topsecret\n[PRACTICE]\nTIME=10\n")
	h.writeFile(t, in.ID, "cfg/entry_list.ini", "[CAR_0]\nMODEL=abarth500\nSKIN=red\n")
	h.writeFile(t, in.ID, "acServer", "x")
	h.writeFile(t, in.ID, "content/cars/abarth500/data.acd", "x")
	h.writeFile(t, in.ID, "content/cars/abarth500/ui/ui_car.json", `{"name": "Abarth 500"}`)
	h.writeFile(t, in.ID, "content/tracks/imola/data/surfaces.ini", "x")
	h.writeFile(t, in.ID, "content/tracks/imola/ui/ui_track.json", `{"name": "Imola", "pitboxes": "24 boxes"}`)
	return in.ID
}

func (h *harness) result(t *testing.T, id, name string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "racing", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	h.writeFile(t, id, "results/"+name, string(b))
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(h.agent.dir, id, "results", name), old, old); err != nil {
		t.Fatal(err)
	}
}

func TestWeekendIsAppliedToAServer(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := h.raceServer(t)
	v, err := h.m.Weekend(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if v.Now.Track != "imola" || len(v.Facts.Tracks) != 1 || v.Facts.Tracks[0].Layouts[0].Pits != 24 || v.Facts.Cars[0].Name != "Abarth 500" || v.Running {
		t.Fatalf("%+v", v)
	}
	w := v.Now
	w.Values["practice_minutes"], w.Values["race_laps"] = "0", "7"
	issues, files, err := h.m.CheckWeekend(ctx, id, w)
	if err != nil || len(issues) != 0 || len(files) != 2 || !files[0].Changed || !strings.Contains(files[0].Text, "LAPS=7") {
		t.Fatalf("%v %+v %+v", err, issues, files)
	}
	if strings.Contains(files[0].Text, "topsecret") {
		t.Errorf("a password is shown:\n%s", files[0].Text)
	}
	if err := h.m.ApplyWeekend(ctx, id, w, false); err != nil {
		t.Fatal(err)
	}
	cfg := h.agent.file(id, "cfg/server_cfg.ini")
	if !strings.Contains(cfg, "LAPS=7") || strings.Contains(cfg, "[PRACTICE]") || !strings.Contains(cfg, "topsecret") {
		t.Fatalf("%s", cfg)
	}

	// Starting writes the panel's settings; they must not undo the weekend.
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a running server", func() bool { return h.m.isRunning(id) })
	eventually(t, "the end of the start", func() bool { in, _ := h.m.Get(ctx, id); return h.m.Status(in).Busy == "" })
	if cfg := h.agent.file(id, "cfg/server_cfg.ini"); !strings.Contains(cfg, "LAPS=7") || strings.Contains(cfg, "[PRACTICE]") {
		t.Fatalf("after a start:\n%s", cfg)
	}

	// A running session is not ended without a yes.
	w.Values["race_laps"] = "9"
	if err := h.m.ApplyWeekend(ctx, id, w, false); !errors.Is(err, ErrState) {
		t.Fatalf("while running: %v", err)
	}
	if strings.Contains(h.agent.file(id, "cfg/server_cfg.ini"), "LAPS=9") {
		t.Fatal("the file changed anyway")
	}
	if err := h.m.ApplyWeekend(ctx, id, w, true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the new weekend", func() bool {
		in, _ := h.m.Get(ctx, id)
		return h.m.Status(in).Busy == "" && h.m.isRunning(id) && strings.Contains(h.agent.file(id, "cfg/server_cfg.ini"), "LAPS=9")
	})

	w.Track = "nowhere"
	if err := h.m.ApplyWeekend(ctx, id, w, true); !errors.Is(err, ErrInvalid) {
		t.Errorf("a track the server does not have: %v", err)
	}
	if _, err := h.m.Weekend(ctx, h.installed(t, "Survival")); !errors.Is(err, ErrInvalid) {
		t.Errorf("Minecraft: %v", err)
	}
}

func TestSavedWeekends(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := h.raceServer(t)
	v, err := h.m.Weekend(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second replaces the first
		if err := h.m.SaveWeekend(ctx, id, " Friday ", false, v.Now); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.m.SaveWeekend(ctx, id, "Friday", true, v.Now); err != nil {
		t.Fatal(err)
	}
	list, err := h.store.SavedWeekends(ctx, id)
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %+v", err, list)
	}
	for _, w := range list {
		if _, listed := w.Plan.Values["only_listed"]; w.Preset && (w.Plan.Track != "" || len(w.Plan.Grid) != 0 || listed || w.Plan.Values["practice_minutes"] != "10") || !w.Preset && w.Plan.Track != "imola" {
			t.Errorf("%+v", w)
		}
	}
	if err := h.m.SaveWeekend(ctx, id, " ", false, v.Now); !errors.Is(err, ErrInvalid) {
		t.Errorf("no name: %v", err)
	}
}

func TestResultsAndChampionship(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := h.raceServer(t)
	if err := h.m.ImportRaces(ctx, id); err != nil {
		t.Fatalf("without a folder: %v", err)
	}
	for _, f := range []string{"2019_3_2_17_27_PRACTICE.json", "2019_3_2_21_21_QUALIFY.json", "2019_3_2_21_36_RACE.json", "2019_3_2_22_28_RACE.json"} {
		h.result(t, id, f)
	}
	h.writeFile(t, id, "results/2019_3_3_1_1_RACE.json", `{"TrackName": "imola", "Ty`)
	h.writeFile(t, id, "results/notes.txt", "x")
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(filepath.Join(h.agent.dir, id, "results/2019_3_3_1_1_RACE.json"), old, old)
	for range 2 { // reading twice adds nothing
		if err := h.m.ImportRaces(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	all, err := h.store.Races(ctx, id, "", 50, 0)
	if err != nil || len(all) != 4 {
		t.Fatalf("%v: %d results", err, len(all))
	}
	probs, err := h.m.RaceProblems(ctx, id)
	if err != nil || len(probs) != 1 || probs[0].File != "2019_3_3_1_1_RACE.json" || probs[0].Code == "" {
		t.Fatalf("%v %+v", err, probs)
	}
	// The file is complete now, so it is read again.
	h.result(t, id, "2019_3_2_21_36_RACE.json")
	races, err := h.store.Races(ctx, id, racing.Race, 50, 0)
	if err != nil || len(races) != 2 || !races[1].Session.At.Before(races[0].Session.At) {
		t.Fatalf("%v %+v", err, races)
	}
	first := races[1]
	quali, err := h.store.QualifyingFor(ctx, first)
	if err != nil || quali == 0 {
		t.Fatalf("no qualifying was found: %v", err)
	}
	if recs, err := h.store.RaceRecords(ctx, id); err != nil || len(recs) == 0 || recs[0].Millis > recs[1].Millis {
		t.Errorf("%v %+v", err, recs)
	}

	c := store.Championship{Name: "Winter", Points: racing.PointsPresets["grandPrix"], Rounds: []store.ChampionshipRound{{Name: "One", RaceID: first.ID, QualifyID: quali}, {Name: "Two"}}}
	cid, err := h.m.SaveChampionship(ctx, id, c)
	if err != nil {
		t.Fatal(err)
	}
	s, err := h.m.Championship(ctx, id, cid)
	if err != nil || len(s.Drivers) == 0 || s.Drivers[0].Wins != 1 {
		t.Fatalf("%v %+v", err, s.Drivers)
	}
	winner := s.Drivers[0]
	fix := store.RaceCorrection{ResultID: first.ID, Correction: racing.Correction{Driver: winner.Key, Kind: racing.Disqualify}, Reason: "Cut the chicane", By: "admin"}
	if err := h.m.CorrectRace(ctx, id, fix); err != nil {
		t.Fatal(err)
	}
	s, err = h.m.Championship(ctx, id, cid)
	if err != nil || s.Drivers[0].Key == winner.Key {
		t.Errorf("a disqualified driver leads: %v %+v", err, s.Drivers[0])
	}
	fixes, _ := h.store.RaceCorrections(ctx, first.ID)
	if err := h.store.DeleteRaceCorrection(ctx, first.ID, fixes[0].ID); err != nil {
		t.Fatal(err)
	}
	if s, _ = h.m.Championship(ctx, id, cid); s.Drivers[0].Key != winner.Key || s.Drivers[0].Points != winner.Points {
		t.Errorf("after taking it back: %+v", s.Drivers[0])
	}
	if err := h.m.DeleteRace(ctx, id, first.ID); !errors.Is(err, ErrInvalid) {
		t.Errorf("a race that counts was deleted: %v", err)
	}
	if err := h.m.DeleteRace(ctx, id, races[0].ID); err != nil {
		t.Error(err)
	}
	if err := h.m.ImportRaces(ctx, id); err != nil {
		t.Fatal(err)
	}
	if again, _ := h.store.Races(ctx, id, racing.Race, 50, 0); len(again) != 1 {
		t.Error("a deleted result came back")
	}

	for name, change := range map[string]func(c *store.Championship, f *store.RaceCorrection){
		"no name":        func(c *store.Championship, _ *store.RaceCorrection) { c.Name = " " },
		"no points":      func(c *store.Championship, _ *store.RaceCorrection) { c.Points.Positions = nil },
		"drops all":      func(c *store.Championship, _ *store.RaceCorrection) { c.Drop = 2 },
		"same twice":     func(c *store.Championship, _ *store.RaceCorrection) { c.Rounds[1].RaceID = first.ID },
		"not a race":     func(c *store.Championship, _ *store.RaceCorrection) { c.Rounds[0].RaceID = quali },
		"two teams":      func(c *store.Championship, _ *store.RaceCorrection) { c.Teams = []racing.Team{{Name: "A", Drivers: []string{"x"}}, {Name: "B", Drivers: []string{"x"}}} },
		"no reason":      func(_ *store.Championship, f *store.RaceCorrection) { f.Reason = "" },
		"unknown driver": func(_ *store.Championship, f *store.RaceCorrection) { f.Driver = "x" },
		"no time":        func(_ *store.Championship, f *store.RaceCorrection) { f.Kind = racing.AddTime },
	} {
		bad, f := c, fix
		bad.Rounds = slices.Clone(c.Rounds)
		change(&bad, &f)
		_, err := h.m.SaveChampionship(ctx, id, bad)
		if ferr := h.m.CorrectRace(ctx, id, f); !errors.Is(err, ErrInvalid) && !errors.Is(ferr, ErrInvalid) {
			t.Errorf("%s was taken", name)
		}
	}

	// By hand: the same file twice is one result, and nonsense is refused.
	b, _ := os.ReadFile(filepath.Join("..", "racing", "testdata", "2019_3_2_21_36_RACE.json"))
	if rid, added, err := h.m.UploadRace(ctx, id, "2019_3_2_21_36_RACE.json", b, "admin"); err != nil || added || rid != first.ID {
		t.Errorf("%v %v %v", rid, added, err)
	}
	if _, _, err := h.m.UploadRace(ctx, id, "x.json", []byte("{}"), "admin"); !errors.Is(err, ErrInvalid) {
		t.Errorf("nonsense: %v", err)
	}
	acc, _ := os.ReadFile(filepath.Join("..", "racing", "testdata", "acc_race.json"))
	if _, _, err := h.m.UploadRace(ctx, id, "x.json", acc, "admin"); !errors.Is(err, ErrInvalid) {
		t.Errorf("another game: %v", err)
	}
}
