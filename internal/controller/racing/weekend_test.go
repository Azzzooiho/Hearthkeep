// SPDX-License-Identifier: AGPL-3.0-or-later

package racing

import (
	"slices"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/configfmt/textenc"
)

const acCfg = "[SERVER]\nNAME=My server\nPASSWORD=hello\nTRACK=imola\nCONFIG_TRACK=\nCARS=abarth500\nMAX_CLIENTS=1\nSUN_ANGLE=48\nMY_OWN=1\n\n" +
	"[PRACTICE]\nNAME=Warm up\nTIME=10\nIS_OPEN=1\n\n[RACE]\nNAME=Race\nLAPS=5\nTIME=0\nWAIT_TIME=60\nIS_OPEN=1\n\n[WEATHER_0]\nGRAPHICS=3_clear\n"

func acFiles() map[string][]byte {
	return map[string][]byte{acServer: []byte(acCfg), acGrid: []byte("[CAR_0]\nMODEL=abarth500\nSKIN=red\nAI=fixed\n")}
}

func accFiles() map[string][]byte {
	enc := func(s string) []byte { return textenc.Encode(textenc.UTF16LE, []byte(s)) }
	return map[string][]byte{
		accEvent: enc(`{"track": "monza", "ambientTemp": 25, "mine": {"a": [1, 2]}, "sessions": [
			{"hourOfDay": 10, "dayOfWeekend": 2, "timeMultiplier": 1, "sessionType": "P", "sessionDurationMinutes": 10, "own": "keep"},
			{"hourOfDay": 16, "dayOfWeekend": 3, "timeMultiplier": 2, "sessionType": "R", "sessionDurationMinutes": 20}], "configVersion": 1}`),
		accSettings: enc(`{"serverName": "x", "password": "p", "maxCarSlots": 20, "carGroup": "GT3"}`),
		accGrid: enc(`{"entries": [
			{"drivers": [{"playerID": "S76561198000000001", "firstName": "Kim", "lastName": "Lee", "nationality": 7}], "raceNumber": 5, "forcedCarModel": -1, "overrideDriverInfo": 1, "customCar": "a.json"},
			{"drivers": [{"playerID": "S76561198000000002"}, {"playerID": "S76561198000000003"}], "raceNumber": 9}], "forceEntryList": 1}`),
	}
}

func text(t *testing.T, b []byte) string {
	t.Helper()
	_, s, err := textenc.Detect(b)
	if err != nil {
		t.Fatal(err)
	}
	return string(s)
}

func codes(is []Issue) (out []string) {
	for _, i := range is {
		out = append(out, i.Code)
	}
	return out
}

func TestWeekendAC(t *testing.T) {
	w, err := Read(AC, acFiles())
	if err != nil {
		t.Fatal(err)
	}
	if w.Track != "imola" || len(w.Grid) != 1 || w.Values["practice_minutes"] != "10" || w.Values["qualify_minutes"] != "0" || w.Values["race_laps"] != "5" || w.Values["time"] != "16:00" {
		t.Fatalf("%+v", w)
	}
	w.Track, w.Layout = "spa", "gp"
	w.Values["practice_minutes"], w.Values["qualify_minutes"], w.Values["time"] = "0", "15", "14:30"
	w.Grid = append(w.Grid, Entry{Model: "ks_mazda_mx5_cup", GUID: "76561198000000001"})
	facts := Facts{Tracks: []TrackFact{{ID: "spa", Layouts: []LayoutFact{{ID: "gp", Pits: 2}}}}, Cars: []CarFact{{ID: "abarth500"}, {ID: "ks_mazda_mx5_cup"}}}
	if is := Check(AC, w, facts); len(is) != 0 {
		t.Fatalf("%+v", is)
	}
	out, err := Write(AC, acFiles(), w)
	if err != nil {
		t.Fatal(err)
	}
	cfg := string(out[acServer])
	for _, want := range []string{"NAME=My server", "PASSWORD=hello", "MY_OWN=1", "TRACK=spa", "CONFIG_TRACK=gp", "CARS=abarth500;ks_mazda_mx5_cup", "MAX_CLIENTS=2", "SUN_ANGLE=24", "[QUALIFY]", "NAME=Qualify"} {
		if !strings.Contains(cfg, want+"\n") {
			t.Errorf("no %s in:\n%s", want, cfg)
		}
	}
	if strings.Contains(cfg, "[PRACTICE]") {
		t.Errorf("a practice of 0 minutes:\n%s", cfg)
	}
	if grid := string(out[acGrid]); !strings.Contains(grid, "AI=fixed") || !strings.Contains(grid, "GUID=76561198000000001") {
		t.Errorf("%s", grid)
	}
	again, err := Read(AC, out)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range w.Values {
		if again.Values[k] != v {
			t.Errorf("%s: %s, not %s", k, again.Values[k], v)
		}
	}
}

func TestWeekendACC(t *testing.T) {
	w, err := Read(ACC, accFiles())
	if err != nil {
		t.Fatal(err)
	}
	if w.Track != "monza" || len(w.Grid) != 1 || w.Grid[0].DriverName != "Kim Lee" || w.Grid[0].Number != 5 || w.Values["race_minutes"] != "20" || w.Values["qualify_minutes"] != "0" || w.Values["race_hour"] != "16" {
		t.Fatalf("%+v", w)
	}
	w.Track = "spa"
	w.Values["practice_minutes"], w.Values["qualify_minutes"], w.Values["pit_window"], w.Values["ideal_line"], w.Values["rain"] = "0", "12", "10", "false", "0.25"
	w.Grid = append(w.Grid, Entry{GUID: "76561198000000009", DriverName: "Ana Silva", Ballast: 10})
	tracks, cars := ACCContent(false)
	if is := Check(ACC, w, Facts{Tracks: tracks, Cars: cars}); len(is) != 0 {
		t.Fatalf("%+v", is)
	}
	out, err := Write(ACC, accFiles(), w)
	if err != nil {
		t.Fatal(err)
	}
	if out[accEvent][1] != 0 && out[accEvent][0] != 0xff {
		t.Error("the encoding changed")
	}
	event := text(t, out[accEvent])
	for _, want := range []string{`"mine"`, `"spa"`, `"Q"`, `"configVersion"`} {
		if !strings.Contains(event, want) {
			t.Errorf("no %s in %s", want, event)
		}
	}
	if strings.Contains(event, `"P"`) || strings.Index(event, `"Q"`) > strings.Index(event, `"R"`) {
		t.Errorf("sessions: %s", event)
	}
	if s := text(t, out[accRules]); !strings.Contains(s, "600") {
		t.Errorf("pit window: %s", s)
	}
	if s := text(t, out[accAssists]); !strings.Contains(s, `"disableIdealLine": 1`) {
		t.Errorf("ideal line: %s", s)
	}
	grid := text(t, out[accGrid])
	for _, want := range []string{"nationality", "a.json", "S76561198000000003", "S76561198000000009", "Silva"} {
		if !strings.Contains(grid, want) {
			t.Errorf("no %s in %s", want, grid)
		}
	}
	again, err := Read(ACC, out)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range w.Values {
		// The hour of a session that is gone has nowhere to be.
		if again.Values[k] != v && !strings.HasPrefix(k, "practice_") {
			t.Errorf("%s: %s, not %s", k, again.Values[k], v)
		}
	}
	// A server that was never started has none of the files.
	if _, err := Write(ACC, nil, w); err != nil {
		t.Error(err)
	}
	if _, err := Read(ACC, map[string][]byte{accEvent: []byte("{ broken")}); err == nil {
		t.Error("a damaged file was read")
	}
}

// Every option must survive being written and read, at both ends.
func TestWeekendFields(t *testing.T) {
	for _, game := range []string{AC, AssettoServer, ACC} {
		files := acFiles()
		if game == ACC {
			files = accFiles()
		}
		for _, f := range Fields(game) {
			var vals []string
			switch f.Kind {
			case KindBool:
				vals = []string{"true", "false"}
			case KindChoice:
				vals = f.Options
			case KindTime:
				vals = []string{"08:00", "13:00", "17:45"}
			default:
				vals = []string{trim(f.Min), trim(f.Max)}
			}
			if !f.check(f.Default) {
				t.Errorf("%s %s: the default %q is not allowed", game, f.Key, f.Default)
			}
			for _, v := range vals {
				w, err := Read(game, files)
				if err != nil {
					t.Fatal(err)
				}
				w.Values["practice_minutes"], w.Values["qualify_minutes"] = "5", "5"
				w.Values[f.Key] = v
				if !f.check(v) {
					t.Errorf("%s %s: %q is not allowed", game, f.Key, v)
				}
				out, err := Write(game, files, w)
				if err != nil {
					t.Fatal(err)
				}
				if got, err := Read(game, out); err != nil || got.Values[f.Key] != v {
					t.Errorf("%s %s: %q became %q (%v)", game, f.Key, v, got.Values[f.Key], err)
				}
			}
			if f.check("x\n[SERVER]") || f.check("") {
				t.Errorf("%s %s takes nonsense", game, f.Key)
			}
		}
		for name, p := range Presets(game) {
			for k, v := range p {
				i := slices.IndexFunc(Fields(game), func(f Field) bool { return f.Key == k })
				if i < 0 || !Fields(game)[i].check(v) {
					t.Errorf("%s %s: %s=%s", game, name, k, v)
				}
			}
		}
	}
}

func TestWeekendCheck(t *testing.T) {
	facts := Facts{Tracks: []TrackFact{{ID: "imola", Layouts: []LayoutFact{{Pits: 1}}}, {ID: "odd", Layouts: []LayoutFact{{}}}}, Cars: []CarFact{{ID: "abarth500"}}, Weathers: 2}
	tests := map[string]func(w *Weekend){
		"noTrack":        func(w *Weekend) { w.Track = "" },
		"trackMissing":   func(w *Weekend) { w.Track = "../spa" },
		"layoutMissing":  func(w *Weekend) { w.Layout = "gp" },
		"pitsUnknown":    func(w *Weekend) { w.Track = "odd" },
		"tooManyCars":    func(w *Weekend) { w.Grid = append(w.Grid, w.Grid[0]) },
		"noSessions":     func(w *Weekend) { w.Values["practice_minutes"], w.Values["race_laps"] = "0", "0" },
		"value":          func(w *Weekend) { w.Values["damage"] = "101" },
		"unknown":        func(w *Weekend) { w.Values["nope"] = "1" },
		"noCars":         func(w *Weekend) { w.Grid = nil },
		"carMissing":     func(w *Weekend) { w.Grid[0].Model = "lada" },
		"seatNoCar":      func(w *Weekend) { w.Grid[0].Model = "" },
		"badName":        func(w *Weekend) { w.Grid[0].DriverName = "x\n[SERVER]" },
		"badSteam":       func(w *Weekend) { w.Grid[0].GUID = "abc" },
		"badWeight":      func(w *Weekend) { w.Grid[0].Ballast = 5000 },
		"lapsAndMinutes": func(w *Weekend) { w.Values["race_minutes"] = "20" },
		"wind":           func(w *Weekend) { w.Values["wind_min"] = "9" },
		"pitWindow":      func(w *Weekend) { w.Values["pit_start"] = "9" },
		"nobodyListed":   func(w *Weekend) { w.Values["only_listed"] = "true" },
		"manyWeathers":   func(*Weekend) {},
	}
	for code, change := range tests {
		w, err := Read(AC, acFiles())
		if err != nil {
			t.Fatal(err)
		}
		change(&w)
		is := Check(AC, w, facts)
		i := slices.IndexFunc(is, func(i Issue) bool { return i.Code == code })
		if i < 0 {
			t.Errorf("%s: %v", code, codes(is))
			continue
		}
		if want := code != "manyWeathers" && code != "pitsUnknown"; is[i].Blocks != want {
			t.Errorf("%s blocks: %v", code, is[i].Blocks)
		}
	}

	tracks, cars := ACCContent(true)
	acc := map[string]func(w *Weekend){
		"onlyRace":    func(w *Weekend) { w.Values["practice_minutes"] = "0" },
		"publicRules": func(w *Weekend) { w.Values["pit_stops"] = "1" },
		"connections": func(w *Weekend) { w.Values["car_slots"] = "25" },
		"tooManyCars": func(w *Weekend) { w.Values["car_slots"] = "110" },
		"seatNoSteam": func(w *Weekend) { w.Grid[0].GUID = "" },
		"badNumber":   func(w *Weekend) { w.Grid[0].Number = 999 },
		"seatTwice":   func(w *Weekend) { w.Grid = append(w.Grid, w.Grid[0]) },
	}
	for code, change := range acc {
		w, err := Read(ACC, accFiles())
		if err != nil {
			t.Fatal(err)
		}
		change(&w)
		if is := codes(Check(ACC, w, Facts{Tracks: tracks, Cars: cars, Public: true, Connections: 20})); !slices.Contains(is, code) {
			t.Errorf("%s: %v", code, is)
		}
	}
}
