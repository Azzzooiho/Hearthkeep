// SPDX-License-Identifier: AGPL-3.0-or-later

package racing

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/configfmt/ini"
	"github.com/azzzooiho/hearthkeep/internal/configfmt/jsonkv"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Weekend is everything the builder decides.
type Weekend struct {
	Track  string `json:"track"`
	Layout string `json:"layout"`
	// Cars are the models drivers may choose from (Assetto Corsa).
	Cars []string `json:"cars"`
	// Grid are the cars on the grid (Assetto Corsa), or the drivers with a
	// booked place (ACC).
	Grid   []Entry           `json:"grid"`
	Values map[string]string `json:"values"`
}

// Facts are what a server has.
type Facts struct {
	Tracks []TrackFact
	Cars   []CarFact
	// Public: the server is in the public list, which has its own rules.
	Public bool
	// Connections is the server's own limit; 0 is none.
	Connections int
	// Weathers is how many weathers the file has; the game picks one.
	Weathers int
}

// TrackFact is a track the server has.
type TrackFact struct {
	ID, Name string
	Layouts  []LayoutFact
}

// LayoutFact is a layout; ID is empty for the only one. Pits is 0 when it
// is not known.
type LayoutFact struct {
	ID, Name string
	Pits     int
}

// CarFact is a car the server has.
type CarFact struct {
	ID, Name, Group string
	Skins           []string
}

// Issue is something wrong with a weekend, or worth knowing. The web page
// has the words.
type Issue struct {
	Code string
	Step string
	// Blocks: the weekend cannot be used like this.
	Blocks bool
	Values map[string]string
}

type doc interface {
	Get(path string) (string, bool)
	Set(path, value string)
}

func parse(name string, data []byte) (doc, error) {
	if strings.HasSuffix(name, ".ini") {
		return ini.Parse(data), nil
	}
	f := jsonkv.Parse(data, jsonkv.UTF16LE)
	if f.Err() != nil {
		return nil, say.Errorf("%s is damaged, so the panel cannot change it; repair or delete it on the Files page", name)
	}
	return f, nil
}

func parseAll(game string, files map[string][]byte) (map[string]doc, error) {
	out := map[string]doc{}
	for _, name := range Files(game) {
		d, err := parse(name, files[name])
		if err != nil {
			return nil, err
		}
		out[name] = d
	}
	return out, nil
}

// session is the part of a file that exists only when the session does.
func (f *Field) session() string {
	switch f.Key {
	case "practice_minutes", "qualify_minutes", "race_minutes", "race_laps":
		if i := strings.LastIndex(f.path, "."); i >= 0 {
			return f.path[:i]
		}
	}
	return ""
}

// Read is the weekend a server is set to.
func Read(game string, files map[string][]byte) (Weekend, error) {
	docs, err := parseAll(game, files)
	if err != nil {
		return Weekend{}, err
	}
	w := Weekend{Cars: []string{}, Grid: []Entry{}, Values: map[string]string{}}
	for _, f := range Fields(game) {
		w.Values[f.Key] = f.Default
		if raw, ok := docs[f.file].Get(f.path); ok {
			if v, ok := f.fromFile(raw); ok {
				w.Values[f.Key] = v
			}
		}
	}
	if game == ACC {
		w.Track, _ = docs[accEvent].Get("track")
		w.Grid = readACCGrid(docs[accGrid].(*jsonkv.File))
		return w, nil
	}
	w.Track, _ = docs[acServer].Get("SERVER.TRACK")
	w.Layout, _ = docs[acServer].Get("SERVER.CONFIG_TRACK")
	w.Track, w.Layout = strings.TrimSpace(w.Track), strings.TrimSpace(w.Layout)
	w.Grid = ParseEntries(files[acGrid])
	for _, e := range w.Grid {
		if e.Model != "" && !slices.Contains(w.Cars, e.Model) {
			w.Cars = append(w.Cars, e.Model)
		}
	}
	return w, nil
}

// Write puts a checked weekend into the game's files. Everything the
// builder does not know stays as it is.
func Write(game string, files map[string][]byte, w Weekend) (map[string][]byte, error) {
	docs, err := parseAll(game, files)
	if err != nil {
		return nil, err
	}
	gone := map[string]bool{} // sessions this weekend does not have
	for _, f := range Fields(game) {
		if s := f.session(); s != "" {
			gone[s] = (gone[s] || s != "RACE" || f.Key == "race_laps") && w.Values[f.Key] == "0"
		}
	}
	for _, f := range Fields(game) {
		v, ok := w.Values[f.Key]
		if !ok {
			continue
		}
		d := docs[f.file]
		section := f.path[:max(0, strings.LastIndex(f.path, "."))]
		if gone[section] {
			continue
		}
		_, there := d.Get(f.path)
		if !there && v == f.Default && optional(f.file) {
			continue
		}
		if !there && f.session() != "" {
			newSession(game, d, section)
		}
		out := f.toFile(v)
		j, ok := d.(*jsonkv.File)
		if !ok {
			d.Set(f.path, out)
			continue
		}
		kind := jsonkv.Number
		switch {
		case f.Kind == KindChoice:
			kind = jsonkv.String
		case f.Kind == KindBool && !f.digits:
			kind = jsonkv.Bool
		}
		if err := j.SetKind(f.path, out, kind); err != nil {
			return nil, err
		}
	}
	for s, is := range gone {
		if !is {
			continue
		}
		switch d := docs[Files(game)[0]].(type) {
		case *ini.File:
			d.DeleteSection(s)
		case *jsonkv.File:
			d.Remove(s)
		}
	}
	out := map[string][]byte{}
	if game == ACC {
		docs[accEvent].Set("track", w.Track)
		if err := writeACCGrid(docs[accGrid].(*jsonkv.File), w.Grid); err != nil {
			return nil, err
		}
	} else {
		d := docs[acServer]
		d.Set("SERVER.TRACK", w.Track)
		d.Set("SERVER.CONFIG_TRACK", w.Layout)
		var models []string
		for _, e := range w.Grid {
			if !slices.Contains(models, e.Model) {
				models = append(models, e.Model)
			}
		}
		d.Set("SERVER.CARS", strings.Join(models, ";"))
		d.Set("SERVER.MAX_CLIENTS", strconv.Itoa(len(w.Grid)))
	}
	for name, d := range docs {
		switch d := d.(type) {
		case *ini.File:
			out[name] = d.Bytes()
			if name == acGrid {
				out[name] = RenderEntries(files[acGrid], w.Grid)
			}
		case *jsonkv.File:
			if len(files[name]) == 0 && d.Empty() {
				continue // nothing to say, so no new file
			}
			out[name] = d.Bytes()
		}
	}
	return out, nil
}

// optional files are only made when something in them differs from the
// game's defaults.
func optional(file string) bool { return file == accRules || file == accAssists || file == accGrid }

// newSession adds what a session needs besides its length.
func newSession(game string, d doc, section string) {
	if game == ACC {
		day := "2" // Saturday
		if strings.HasSuffix(section, "=R") {
			day = "3"
		}
		if j, ok := d.(*jsonkv.File); ok {
			_ = j.SetKind(section+".dayOfWeekend", day, jsonkv.Number)
		}
		return
	}
	names := map[string]string{"PRACTICE": "Practice", "QUALIFY": "Qualify", "RACE": "Race"}
	if _, ok := d.Get(section + ".NAME"); !ok {
		d.Set(section+".NAME", names[section])
	}
	if _, ok := d.Get(section + ".IS_OPEN"); !ok {
		d.Set(section+".IS_OPEN", "1")
	}
}

// SetSession prepares a settings file for the length of a session, which
// the settings form also has. The games take a session of 0 minutes for one
// that is over at once, so "none" means leaving it out. done says that the
// value needs no writing any more.
func SetSession(game, file, path, value string, d interface {
	Get(path string) (string, bool)
	Set(path, value string)
}) (done bool) {
	f := sessionField(game, file, path)
	if f == nil {
		return false
	}
	section := f.session()
	if value != "0" {
		if _, there := d.Get(path); !there {
			newSession(game, d, section)
		}
		return false
	}
	for _, o := range Fields(game) {
		if o.file == file && o.path != path && o.session() == section {
			if v, ok := d.Get(o.path); ok && v != "0" {
				return false // a race by time has 0 laps
			}
		}
	}
	switch d := d.(type) {
	case *ini.File:
		d.DeleteSection(section)
	case *jsonkv.File:
		d.Remove(section)
	}
	return true
}

// IsSession says whether a key is the length of a session, which is 0 when
// the file does not have it.
func IsSession(game, file, path string) bool { return sessionField(game, file, path) != nil }

func sessionField(game, file, path string) *Field {
	for _, f := range Fields(game) {
		if f.file == file && f.path == path && f.session() != "" {
			return &f
		}
	}
	return nil
}

// accEntry are the parts of an entry of ACC's entrylist.json the builder
// knows (accweb's EntrySettings).
type accEntry struct {
	Drivers []struct {
		FirstName string `json:"firstName"`
		LastName  string `json:"lastName"`
		PlayerID  string `json:"playerID"`
	} `json:"drivers"`
	RaceNumber     num `json:"raceNumber"`
	ForcedCarModel num `json:"forcedCarModel"`
	BallastKg      num `json:"ballastKg"`
	Restrictor     num `json:"restrictor"`
}

func readACCGrid(f *jsonkv.File) []Entry {
	out := []Entry{}
	raw, ok := f.Raw("entries")
	if !ok {
		return out
	}
	var list []accEntry
	if lenient(raw, &list) != nil {
		return out
	}
	for _, e := range list {
		if len(e.Drivers) != 1 {
			// Cars that are shared by several drivers are left to the file.
			continue
		}
		d := e.Drivers[0]
		x := Entry{GUID: strings.TrimPrefix(d.PlayerID, "S"), DriverName: strings.TrimSpace(d.FirstName + " " + d.LastName), Number: int(e.RaceNumber),
			Ballast: int(e.BallastKg), Restrictor: int(e.Restrictor)}
		if e.ForcedCarModel >= 0 {
			x.Model = strconv.Itoa(int(e.ForcedCarModel))
		}
		if e.RaceNumber < 0 {
			x.Number = 0
		}
		out = append(out, x)
	}
	return out
}

// writeACCGrid keeps entries it cannot show and unknown parts of the
// others, matched by the driver's Steam ID.
func writeACCGrid(f *jsonkv.File, grid []Entry) error {
	raw, had := f.Raw("entries")
	if !had && len(grid) == 0 {
		return nil
	}
	var old []map[string]json.RawMessage
	if had && json.Unmarshal(raw, &old) != nil {
		return say.New("the list of drivers in entrylist.json is damaged; repair or delete the file on the Files page")
	}
	byID := map[string]map[string]json.RawMessage{}
	out := []map[string]json.RawMessage{}
	for _, e := range old {
		var ds []map[string]any
		_ = json.Unmarshal(e["drivers"], &ds)
		if len(ds) != 1 {
			out = append(out, e)
			continue
		}
		id, _ := ds[0]["playerID"].(string)
		byID[strings.TrimPrefix(id, "S")] = e
	}
	put := func(e map[string]json.RawMessage, k string, v any) { e[k], _ = json.Marshal(v) }
	for _, g := range grid {
		e := byID[g.GUID]
		if e == nil {
			e = map[string]json.RawMessage{}
			put(e, "defaultGridPosition", -1)
			put(e, "isServerAdmin", 0)
			put(e, "customCar", "")
			put(e, "overrideCarModelForCustomCar", 0)
		}
		var ds []map[string]json.RawMessage
		_ = json.Unmarshal(e["drivers"], &ds)
		if len(ds) != 1 {
			ds = []map[string]json.RawMessage{{}}
		}
		first, last, _ := strings.Cut(g.DriverName, " ")
		put(ds[0], "playerID", "S"+g.GUID)
		put(ds[0], "firstName", first)
		put(ds[0], "lastName", last)
		if len(ds[0]["shortName"]) == 0 && g.DriverName != "" {
			r := []rune(strings.ToUpper(strings.ReplaceAll(last+first, " ", "")))
			put(ds[0], "shortName", string(r[:min(3, len(r))]))
		}
		put(e, "drivers", ds)
		override := 0
		if g.DriverName != "" {
			override = 1
		}
		put(e, "overrideDriverInfo", override)
		number, model := -1, -1
		if g.Number > 0 {
			number = g.Number
		}
		if m, err := strconv.Atoi(g.Model); err == nil {
			model = m
		}
		put(e, "raceNumber", number)
		put(e, "forcedCarModel", model)
		put(e, "ballastKg", g.Ballast)
		put(e, "restrictor", g.Restrictor)
		out = append(out, e)
	}
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	if err := f.SetRaw("entries", b); err != nil {
		return err
	}
	if _, ok := f.Get("forceEntryList"); !ok {
		return f.SetKind("forceEntryList", "0", jsonkv.Number)
	}
	return nil
}

var (
	folderRe  = regexp.MustCompile(`^[A-Za-z0-9_\-. ]{1,100}$`)
	steamRe   = regexp.MustCompile(`^[0-9]{17}$`)
	booking   = regexp.MustCompile(`^[0-9;]{0,200}$`)
	extraName = regexp.MustCompile(`^[A-Z0-9_]{1,40}$`)
)

// maxGrid is more than any track has room for.
const maxGrid = 200

// Check looks for everything that would keep a weekend from working.
func Check(game string, w Weekend, facts Facts) []Issue {
	var out []Issue
	add := func(blocks bool, step, code string, kv ...string) {
		i := Issue{Code: code, Step: step, Blocks: blocks, Values: map[string]string{}}
		for j := 0; j+1 < len(kv); j += 2 {
			i.Values[kv[j]] = kv[j+1]
		}
		out = append(out, i)
	}
	known := map[string]bool{}
	for _, f := range Fields(game) {
		known[f.Key] = true
		if v, ok := w.Values[f.Key]; !ok || !f.check(v) {
			add(true, f.Step, "value", "field", f.Key, "min", trim(f.Min), "max", trim(f.Max))
		}
	}
	for k := range w.Values {
		if !known[k] {
			add(true, StepRules, "unknown", "field", k)
		}
	}
	n := func(k string) int { v, _ := strconv.Atoi(w.Values[k]); return v }

	slots := len(w.Grid)
	if game == ACC {
		slots = n("car_slots")
	}
	pits := 0
	ti := slices.IndexFunc(facts.Tracks, func(t TrackFact) bool { return t.ID == w.Track })
	switch {
	case w.Track == "":
		add(true, StepTrack, "noTrack")
	case !folderRe.MatchString(w.Track) || !folderRe.MatchString(w.Layout+"x") || strings.Contains(w.Track, ".."):
		add(true, StepTrack, "trackMissing", "track", w.Track)
	case ti < 0:
		add(true, StepTrack, "trackMissing", "track", w.Track)
	default:
		ls := facts.Tracks[ti].Layouts
		li := slices.IndexFunc(ls, func(l LayoutFact) bool { return l.ID == w.Layout })
		if li < 0 {
			add(true, StepTrack, "layoutMissing", "layout", w.Layout)
			break
		}
		pits = ls[li].Pits
		switch {
		case pits == 0:
			add(false, StepTrack, "pitsUnknown")
		case slots > pits:
			add(true, StepGrid, "tooManyCars", "cars", strconv.Itoa(slots), "pits", strconv.Itoa(pits))
		}
	}

	if n("practice_minutes")+n("qualify_minutes")+n("race_minutes")+n("race_laps") == 0 {
		add(true, StepSessions, "noSessions")
	} else if game == ACC && n("practice_minutes")+n("qualify_minutes") == 0 {
		// accServer closes itself: "There must be at least one
		// non-Race-Session configured."
		add(true, StepSessions, "onlyRace")
	}

	seen := map[string]bool{}
	for i, e := range w.Grid {
		seat := strconv.Itoa(i + 1)
		if e.DriverName != "" && (len(e.DriverName) > 100 || strings.ContainsAny(e.DriverName, "\r\n[]=")) || len(e.Team) > 100 || strings.ContainsAny(e.Team, "\r\n[]=") {
			add(true, StepGrid, "badName", "seat", seat)
		}
		if e.Model != "" && !slices.ContainsFunc(facts.Cars, func(c CarFact) bool { return c.ID == e.Model }) {
			add(true, StepGrid, "carMissing", "seat", seat, "car", e.Model)
		}
		if e.GUID != "" && seen[e.GUID] {
			add(true, StepGrid, "seatTwice", "seat", seat)
		}
		seen[e.GUID] = true
		ballast, restrictor, low := 1000, 100, 0
		if game == ACC {
			ballast, restrictor, low = 40, 20, -40
			if !steamRe.MatchString(e.GUID) {
				add(true, StepGrid, "seatNoSteam", "seat", seat)
			}
			if e.Number < 0 || e.Number > 998 {
				add(true, StepGrid, "badNumber", "seat", seat)
			}
		} else {
			if e.Model == "" {
				add(true, StepGrid, "seatNoCar", "seat", seat)
			}
			if !booking.MatchString(e.GUID) {
				add(true, StepGrid, "badSteam", "seat", seat)
			}
			if e.Skin != "" && !folderRe.MatchString(e.Skin) {
				add(true, StepGrid, "carMissing", "seat", seat, "car", e.Skin)
			}
			for k, v := range e.Extra {
				if KnownEntryKey(k) || !extraName.MatchString(k) || strings.ContainsAny(v, "\r\n") {
					add(true, StepGrid, "badName", "seat", seat)
				}
			}
		}
		if e.Ballast < low || e.Ballast > ballast || e.Restrictor < 0 || e.Restrictor > restrictor {
			add(true, StepGrid, "badWeight", "seat", seat, "min", strconv.Itoa(low), "max", strconv.Itoa(ballast), "restrictor", strconv.Itoa(restrictor))
		}
	}
	if len(w.Grid) > maxGrid {
		add(true, StepGrid, "tooManyCars", "cars", strconv.Itoa(len(w.Grid)), "pits", strconv.Itoa(maxGrid))
	}
	booked := slices.ContainsFunc(w.Grid, func(e Entry) bool { return e.GUID != "" })
	if w.Values["only_listed"] == "true" && !booked {
		add(true, StepGrid, "nobodyListed")
	}

	if game == ACC {
		if facts.Connections > 0 && slots > facts.Connections {
			add(false, StepGrid, "connections", "cars", strconv.Itoa(slots), "limit", strconv.Itoa(facts.Connections))
		}
		if facts.Public && (n("pit_stops") > 0 || n("stint_minutes") > 0 || n("driving_minutes") > 0 || n("max_drivers") > 1 || w.Values["refuelling"] == "false" || w.Values["refuel_fixed"] == "true") {
			add(false, StepRules, "publicRules")
		}
		return out
	}
	if len(w.Grid) == 0 {
		add(true, StepGrid, "noCars")
	}
	if n("race_laps") > 0 && n("race_minutes") > 0 {
		add(true, StepSessions, "lapsAndMinutes")
	}
	if n("wind_min") > n("wind_max") {
		add(true, StepWeather, "wind")
	}
	if n("pit_start") > n("pit_end") {
		add(true, StepRules, "pitWindow")
	}
	if facts.Weathers > 1 {
		add(false, StepWeather, "manyWeathers", "count", strconv.Itoa(facts.Weathers))
	}
	return out
}

// CountWeathers is how many weathers an Assetto Corsa server chooses from.
func CountWeathers(serverCfg []byte) int {
	n := 0
	for _, s := range ini.Parse(serverCfg).Sections() {
		if strings.HasPrefix(strings.ToUpper(s), "WEATHER_") {
			n++
		}
	}
	return n
}
