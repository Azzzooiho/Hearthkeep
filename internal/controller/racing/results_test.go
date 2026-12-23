// SPDX-License-Identifier: AGPL-3.0-or-later

package racing

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/configfmt/textenc"
)

func load(t testing.TB, name string) *Session {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	s, err := Parse(name, data)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return s
}

func names(s *Session, rows []Row) string {
	var out []string
	for _, r := range rows {
		if r.Position > 0 {
			out = append(out, strings.Fields(s.Drivers[s.Lines[r.Line].Drivers[0]].Name)[0])
		}
	}
	return strings.Join(out, " ")
}

func TestRealAssettoCorsaRace(t *testing.T) {
	s := load(t, "2019_3_2_21_36_RACE.json")
	if s.Track != "ks_nurburgring" || s.Layout != "layout_sprint_b" || s.Kind != Race || !s.At.Equal(time.Date(2019, 3, 2, 21, 36, 0, 0, time.UTC)) {
		t.Errorf("session: %+v", s)
	}
	rows := Classify(s, nil)
	if got := names(s, rows); !strings.HasPrefix(got, "Grace Fermat Emmy Ada Carl Dorothy") {
		t.Errorf("order: %s", got)
	}
	if r := rows[1]; r.Gap != 631771-627696 || r.Laps != 6 || r.Best != 102764 {
		t.Errorf("second: %+v", r)
	}
	if d, ms := Fastest(s, rows); s.Drivers[d].Name != "Grace Hopper" || ms != 100301 {
		t.Errorf("fastest: %v %d", d, ms)
	}
	chart := Chart(s)
	if got := chart[rows[0].Line]; len(got) != 6 || got[5] != 1 {
		t.Errorf("winner's positions: %v", got)
	}
}

// A car that stopped early is behind by laps, not by time.
func TestLapsBehind(t *testing.T) {
	s := load(t, "2019_3_2_22_28_RACE.json")
	rows := Classify(s, nil)
	if r := rows[5]; r.GapLaps != 5 || r.Gap != 0 || r.Position != 6 {
		t.Errorf("sixth: %+v", r)
	}
	for _, r := range rows[6:] {
		if r.Position != 0 {
			t.Errorf("a car without a lap was classified: %+v", r)
		}
	}
}

func TestPracticeAndQualifying(t *testing.T) {
	for name, first := range map[string]string{"2019_3_2_17_27_PRACTICE.json": "Grace", "2019_3_2_21_21_QUALIFY.json": "Grace"} {
		s := load(t, name)
		rows := Classify(s, nil)
		if got := names(s, rows); !strings.HasPrefix(got, first) {
			t.Errorf("%s: %s", name, got)
		}
		if rows[0].Total != 0 || rows[1].Gap <= 0 {
			t.Errorf("%s: %+v", name, rows[:2])
		}
	}
	// Laps with cut corners are not best laps.
	s := load(t, "2019_3_2_17_27_PRACTICE.json")
	for _, b := range BestLaps(s) {
		for _, l := range s.Laps {
			if l.Driver == b.Driver && l.Model == b.Model && l.Valid && l.Time < b.Time {
				t.Errorf("%s has a better lap than %d", s.Drivers[b.Driver].Name, b.Time)
			}
		}
	}
}

func TestACC(t *testing.T) {
	raw, err := os.ReadFile("testdata/acc_race.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, enc := range []textenc.Encoding{textenc.UTF8, textenc.UTF16LE, textenc.UTF16LENo} {
		s, err := Parse("251219_203000_R.json", textenc.Encode(enc, raw))
		if err != nil {
			t.Fatalf("%s: %v", enc, err)
		}
		if s.Kind != Race || s.Track != "monza" || !s.At.Equal(time.Date(2025, 12, 19, 20, 30, 0, 0, time.UTC)) {
			t.Errorf("%s: %+v", enc, s)
		}
		if s.Drivers[0].Key != "76561198000000004" || s.Drivers[4].Key != "P2533274800000001" {
			t.Errorf("drivers: %+v", s.Drivers)
		}
		rows := Classify(s, nil)
		if names(s, rows) != "Ada Grace Carl" || rows[1].Gap != 1500 || rows[2].GapLaps != 1 || rows[3].Best != 0 {
			t.Errorf("rows: %+v", rows)
		}
		// The driver who drove the lap has it, not the first of the car.
		if d, ms := Fastest(s, rows); s.Drivers[d].Name != "Mary Somerville" || ms != 121000 {
			t.Errorf("fastest: %d %d", d, ms)
		}
		if l := s.Lines[0]; l.Ballast != 10 || l.Restrictor != 5 || l.Number != 7 || l.Model != "32" {
			t.Errorf("line: %+v", l)
		}
		if len(s.Penalties) != 2 || s.Penalties[0].After || !s.Penalties[1].After || s.Penalties[1].Value != 30 {
			t.Errorf("penalties: %+v", s.Penalties)
		}
		if got := Chart(s); len(got[1]) != 3 || got[0][2] != 1 || got[2][1] != 3 {
			t.Errorf("chart: %v", got)
		}
	}
	// Name with the year in four digits, as accd writes it.
	if at := nameTime("20251219_203000_R.json"); at.Year() != 2025 || at.Month() != 12 || at.Hour() != 20 {
		t.Errorf("time: %v", at)
	}
}

func TestDamagedFiles(t *testing.T) {
	good, _ := os.ReadFile("testdata/2019_3_2_21_36_RACE.json")
	for name, c := range map[string]struct {
		data string
		want string
	}{
		"empty":     {"", "empty"},
		"cut off":   {string(good[:len(good)/2]), "end of the file is missing"},
		"not json":  {"<html></html>", "not a result file"},
		"other":     {`{"hello": 1}`, "not the results"},
		"a list":    {`[1, 2]`, "not a result file"},
		"no track":  {`{"TrackName": "", "Type": "RACE", "Result": []}`, "track"},
		"no kind":   {`{"TrackName": "spa", "Type": "DRIFT", "Result": []}`, "track or the kind"},
		"odd utf16": {"\xff\xfe{", "not a text file"},
	} {
		_, err := Parse("x.json", []byte(c.data))
		if !errors.Is(err, ErrUnreadable) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Parse("x.json", []byte(`{"TrackName":"spa","Type":"PRACTICE","Result":[{"DriverName":"","DriverGuid":"","BestLap":999999999}],"Laps":null}`)); !errors.Is(err, ErrEmpty) {
		t.Errorf("nobody drove: %v", err)
	}
	// Odd values are left out; the rest counts.
	s, err := Parse("x.json", []byte(`{"TrackName":"spa","TrackConfig":7,"Type":"race","Cars":[],"Result":[
		{"DriverName":"A\u202e<b>\n","DriverGuid":"../x","CarId":"0","BestLap":"1000.5","TotalTime":null},
		{"DriverName":"A","DriverGuid":"1","CarId":1,"BestLap":-5,"TotalTime":1e300}],
		"Laps":[{"DriverName":"A\u202e<b>\n","CarId":0,"LapTime":1000},{"DriverName":"A","DriverGuid":"1","CarId":9,"LapTime":5}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Drivers[0] != (Driver{"name:a<b>", "A<b>"}) || s.Lines[0].Best != 1000 || s.Lines[1].Best != 0 || s.Lines[1].Total != 0 || s.Laps[1].Line != -1 {
		t.Errorf("%+v", s)
	}
}

func FuzzParse(f *testing.F) {
	for _, n := range []string{"2019_3_2_17_27_PRACTICE.json", "acc_race.json"} {
		b, _ := os.ReadFile(filepath.Join("testdata", n))
		f.Add(b)
	}
	f.Fuzz(func(_ *testing.T, data []byte) {
		s, err := Parse("x.json", data)
		if err != nil {
			return
		}
		rows := Classify(s, []Correction{{Driver: s.Drivers[0].Key, Kind: AddTime, Millis: 5000}})
		Fastest(s, rows)
		Chart(s)
		BestLaps(s)
		Standings(PointsPresets["grandPrix"], 1, nil, []Round{{Race: s, Qualify: s}, {Race: s}})
	})
}
