// SPDX-License-Identifier: AGPL-3.0-or-later

// Package racing knows the racing games: their result files, how a race is
// classified, how a championship is counted, and what a race weekend is
// made of. It does no input or output of its own.
package racing

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/configfmt/textenc"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Games, by the server program that runs them.
const (
	AC            = "ac"            // Assetto Corsa, Kunos' acServer
	AssettoServer = "assettoserver" // Assetto Corsa, AssettoServer
	ACC           = "acc"           // Assetto Corsa Competizione
)

// Kinds of sessions.
const (
	Practice = "practice"
	Qualify  = "qualify"
	Race     = "race"
)

// Session is one session as its result file tells it. It is never changed
// after it was read: corrections are kept apart.
type Session struct {
	Game   string    `json:"game"`
	Track  string    `json:"track"`
	Layout string    `json:"layout,omitempty"`
	Kind   string    `json:"kind"`
	At     time.Time `json:"at"`
	// Drivers are named by their place in this list.
	Drivers []Driver `json:"drivers"`
	// Lines are the cars, in the order the game put them.
	Lines     []Line    `json:"lines"`
	Laps      []Lap     `json:"laps"`
	Penalties []Penalty `json:"penalties,omitempty"`
}

// Driver is a person. Key is the Steam ID, or "name:<name>" when the file
// has none.
type Driver struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// Line is one car. Times are milliseconds; 0 is none.
type Line struct {
	Drivers    []int  `json:"drivers"`
	Number     int    `json:"number,omitempty"`
	Model      string `json:"model"`
	Team       string `json:"team,omitempty"`
	Best       int64  `json:"best,omitempty"`
	Total      int64  `json:"total,omitempty"`
	Laps       int    `json:"laps"`
	Ballast    int    `json:"ballast,omitempty"`
	Restrictor int    `json:"restrictor,omitempty"`
	// Out: the game itself disqualified the car.
	Out bool `json:"out,omitempty"`
}

// Lap is a completed lap, in the order they were completed.
type Lap struct {
	Line    int     `json:"line"` // -1: a car that is not in Lines any more
	Driver  int     `json:"driver"`
	Model   string  `json:"model"`
	Time    int64   `json:"time"`
	Sectors []int64 `json:"sectors,omitempty"`
	Cuts    int     `json:"cuts,omitempty"`
	Valid   bool    `json:"valid"`
}

// Penalty is one the game gave. The order in the file already counts it.
type Penalty struct {
	Line   int    `json:"line"`
	Driver int    `json:"driver"`
	Kind   string `json:"kind"`
	Reason string `json:"reason,omitempty"`
	Value  int    `json:"value,omitempty"` // seconds, for time penalties
	Lap    int    `json:"lap,omitempty"`
	After  bool   `json:"after,omitempty"` // given after the race
}

// Limits against files that are not what they say.
const (
	// MaxResultSize is the largest result file that is read.
	MaxResultSize = 32 << 20
	maxLines      = 500
	maxLaps       = 50_000
)

// Errors of result files.
var (
	// ErrUnreadable is a file that is not a (complete) result file.
	ErrUnreadable = errors.New("unreadable result file")
	// ErrEmpty is a session in which nobody drove a lap.
	ErrEmpty = say.New("nobody finished a lap in this session")
)

// num reads a number however a server wrote it: as a number, a text or a
// switch. Anything else is 0.
type num float64

func (n *num) UnmarshalJSON(b []byte) error {
	switch s := strings.Trim(string(b), `"`); s {
	case "true":
		*n = 1
	default:
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || f != f || f > 1e15 || f < -1e15 {
			f = 0
		}
		*n = num(f)
	}
	return nil
}

// none are the times the games write for "no time".
const none = 999_999_999

func (n num) ms() int64 {
	if n <= 0 || n >= none {
		return 0
	}
	return int64(n)
}

// Parse reads a result file of either game. name is the file's name, which
// holds the time and the kind of session.
func Parse(name string, data []byte) (*Session, error) {
	if len(data) > MaxResultSize {
		return nil, say.Errorf("%w: the file is too big to be a result file", ErrUnreadable)
	}
	text, err := plain(data)
	if err != nil {
		return nil, say.Errorf("%w: this is not a text file", ErrUnreadable)
	}
	if len(bytes.TrimSpace(text)) == 0 {
		return nil, say.Errorf("%w: the file is empty", ErrUnreadable)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(text, &keys); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(err.Error(), "unexpected end") {
			return nil, say.Errorf("%w: the end of the file is missing; the server probably stopped while writing it", ErrUnreadable)
		}
		return nil, say.Errorf("%w: this is not a result file, or it is damaged", ErrUnreadable)
	}
	var s *Session
	switch {
	case keys["TrackName"] != nil && keys["Result"] != nil:
		s, err = parseAC(text)
	case keys["sessionResult"] != nil:
		s, err = parseACC(text)
	default:
		return nil, say.Errorf("%w: these are not the results of a race server", ErrUnreadable)
	}
	if err != nil {
		return nil, say.Errorf("%w: this is not a result file, or it is damaged", ErrUnreadable)
	}
	if s.Track == "" || s.Kind == "" {
		return nil, say.Errorf("%w: the track or the kind of session is missing", ErrUnreadable)
	}
	if len(s.Lines) > maxLines || len(s.Laps) > maxLaps {
		return nil, say.Errorf("%w: the file is too big to be a result file", ErrUnreadable)
	}
	if len(s.Laps) == 0 && !slices.ContainsFunc(s.Lines, func(l Line) bool { return l.Laps > 0 }) {
		return nil, ErrEmpty
	}
	s.At = nameTime(name)
	return s, nil
}

// plain is the text of a file. ACC writes UTF-16, with or without a mark.
func plain(data []byte) ([]byte, error) {
	if len(data) >= 2 && data[0] == '{' && data[1] == 0 {
		data = append([]byte{0xff, 0xfe}, data...)
	}
	_, text, err := textenc.Detect(data)
	return text, err
}

var (
	acName  = regexp.MustCompile(`^(\d{4})_(\d{1,2})_(\d{1,2})_(\d{1,2})_(\d{1,2})_`)
	accName = regexp.MustCompile(`^(\d\d)?(\d\d)(\d\d)(\d\d)_(\d\d)(\d\d)(\d\d)_`)
)

// nameTime is the time in a result file's name, or zero.
func nameTime(name string) time.Time {
	n := func(s string) int { v, _ := strconv.Atoi(s); return v }
	if g := acName.FindStringSubmatch(name); g != nil {
		return time.Date(n(g[1]), time.Month(n(g[2])), n(g[3]), n(g[4]), n(g[5]), 0, 0, time.UTC)
	}
	if g := accName.FindStringSubmatch(name); g != nil {
		return time.Date(2000+n(g[2]), time.Month(n(g[3])), n(g[4]), n(g[5]), n(g[6]), n(g[7]), 0, time.UTC)
	}
	return time.Time{}
}

// people collects a session's drivers.
type people struct {
	list []Driver
	at   map[string]int
}

func (p *people) add(steamID, name string) int {
	name = clean(name)
	key := steamID
	if key == "" {
		if name == "" {
			return -1
		}
		key = "name:" + strings.ToLower(name)
	}
	if i, ok := p.at[key]; ok {
		if p.list[i].Name == "" {
			p.list[i].Name = name
		}
		return i
	}
	if p.at == nil {
		p.at = map[string]int{}
	}
	p.at[key] = len(p.list)
	p.list = append(p.list, Driver{Key: key, Name: name})
	return len(p.list) - 1
}

// clean makes a name from a file safe to show and store.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	r := []rune(strings.TrimSpace(s))
	return string(r[:min(len(r), 100)])
}

var digits = regexp.MustCompile(`^[0-9]{1,20}$`)

// The format acServer writes. Checked against real files, see
// testdata/README.md.
type acFile struct {
	TrackName, TrackConfig, Type string
	Cars                         []struct {
		CarID  num `json:"CarId"`
		Driver struct{ Name, Team, Guid string }
		Model  string
	}
	Result []struct {
		DriverName, DriverGuid, CarModel          string
		CarID                                     num `json:"CarId"`
		BestLap, TotalTime, BallastKG, Restrictor num
	}
	Laps []acLap
}

type acLap struct {
	DriverName, DriverGuid, CarModel string
	CarID                            num `json:"CarId"`
	Timestamp, LapTime, Cuts         num
	Sectors                          []num
}

// lenient reads what fits. A value of another type than expected is left
// out; the rest of the file still counts.
func lenient(text []byte, v any) error {
	var odd *json.UnmarshalTypeError
	if err := json.Unmarshal(text, v); err != nil && !errors.As(err, &odd) {
		return err
	}
	return nil
}

func parseAC(text []byte) (*Session, error) {
	var f acFile
	if err := lenient(text, &f); err != nil {
		return nil, err
	}
	s := &Session{Game: AC, Track: clean(f.TrackName), Layout: clean(f.TrackConfig), Lines: []Line{}, Laps: []Lap{}}
	switch strings.ToUpper(f.Type) {
	case "PRACTICE", "BOOK":
		s.Kind = Practice
	case "QUALIFY":
		s.Kind = Qualify
	case "RACE":
		s.Kind = Race
	}
	var who people
	steam := func(g string) string {
		if digits.MatchString(g) {
			return g
		}
		return ""
	}
	teams := map[num]string{}
	for _, c := range f.Cars {
		teams[c.CarID] = clean(c.Driver.Team)
	}
	// A seat can have had more than one driver, so a line is the car and
	// its driver together.
	type seat struct {
		car    num
		driver int
	}
	lines := map[seat]int{}
	for _, r := range f.Result {
		d := who.add(steam(r.DriverGuid), r.DriverName)
		if d < 0 {
			continue // an empty seat
		}
		k := seat{r.CarID, d}
		if _, twice := lines[k]; twice {
			continue
		}
		lines[k] = len(s.Lines)
		s.Lines = append(s.Lines, Line{Drivers: []int{d}, Model: clean(r.CarModel), Team: teams[r.CarID], Best: r.BestLap.ms(), Total: r.TotalTime.ms(),
			Ballast: int(r.BallastKG), Restrictor: int(r.Restrictor)})
	}
	slices.SortStableFunc(f.Laps, func(a, b acLap) int { return cmp.Compare(a.Timestamp, b.Timestamp) })
	for _, l := range f.Laps {
		d := who.add(steam(l.DriverGuid), l.DriverName)
		if d < 0 || l.LapTime.ms() == 0 {
			continue
		}
		line, ok := lines[seat{l.CarID, d}]
		if !ok {
			line = -1
		} else {
			s.Lines[line].Laps++
		}
		lap := Lap{Line: line, Driver: d, Model: clean(l.CarModel), Time: l.LapTime.ms(), Cuts: int(l.Cuts), Valid: l.Cuts == 0}
		for _, x := range l.Sectors {
			lap.Sectors = append(lap.Sectors, x.ms())
		}
		s.Laps = append(s.Laps, lap)
	}
	s.Drivers = who.list
	return s, nil
}

// The format accServer writes. Sources in testdata/README.md.
type accDriver struct{ FirstName, LastName, ShortName, PlayerID string }

type accPenalty struct {
	CarID, DriverIndex, PenaltyValue, ViolationInLap num
	Reason, Penalty                                  string
}

type accFile struct {
	SessionType, TrackName string
	SessionResult          struct {
		LeaderBoardLines []struct {
			Car struct {
				CarID, RaceNumber, CarModel, BallastKg, Restrictor num
				TeamName                                           string
				Drivers                                            []accDriver
			}
			CurrentDriver accDriver
			Timing        struct{ BestLap, TotalTime, LapCount num }
		}
	}
	Laps []struct {
		CarID, DriverIndex, Laptime, IsValidForBest num
		Splits                                      []num
	}
	Penalties         []accPenalty
	PostRacePenalties []accPenalty `json:"post_race_penalties"`
}

func parseACC(text []byte) (*Session, error) {
	var f accFile
	if err := lenient(text, &f); err != nil {
		return nil, err
	}
	s := &Session{Game: ACC, Track: clean(f.TrackName), Lines: []Line{}, Laps: []Lap{}}
	switch t := strings.ToUpper(f.SessionType); {
	case strings.HasPrefix(t, "FP"), strings.HasPrefix(t, "P"):
		s.Kind = Practice
	case strings.HasPrefix(t, "Q"), strings.HasPrefix(t, "SP"):
		s.Kind = Qualify
	case strings.HasPrefix(t, "R"):
		s.Kind = Race
	}
	var who people
	// Players on Steam are "S" and their Steam ID; consoles use other
	// letters, which stay part of the key.
	add := func(d accDriver) int {
		id := clean(d.PlayerID)
		if len(id) > 40 {
			id = ""
		}
		if rest, ok := strings.CutPrefix(id, "S"); ok && digits.MatchString(rest) {
			id = rest
		}
		name := strings.TrimSpace(d.FirstName + " " + d.LastName)
		if name == "" {
			name = d.ShortName
		}
		return who.add(id, name)
	}
	lines := map[num]int{}
	for _, l := range f.SessionResult.LeaderBoardLines {
		if _, twice := lines[l.Car.CarID]; twice {
			continue
		}
		line := Line{Drivers: []int{}, Number: int(l.Car.RaceNumber), Model: strconv.Itoa(int(l.Car.CarModel)), Team: clean(l.Car.TeamName),
			Best: l.Timing.BestLap.ms(), Total: l.Timing.TotalTime.ms(), Laps: max(0, int(l.Timing.LapCount)),
			Ballast: int(l.Car.BallastKg), Restrictor: restrictor(l.Car.Restrictor)}
		for _, d := range l.Car.Drivers {
			if i := add(d); i >= 0 {
				line.Drivers = append(line.Drivers, i)
			}
		}
		if len(line.Drivers) == 0 {
			i := add(l.CurrentDriver)
			if i < 0 {
				continue
			}
			line.Drivers = append(line.Drivers, i)
		}
		lines[l.Car.CarID] = len(s.Lines)
		s.Lines = append(s.Lines, line)
	}
	at := func(car, driver num) (line, who int) {
		line, ok := lines[car]
		if !ok {
			return -1, -1
		}
		ds := s.Lines[line].Drivers
		return line, ds[min(max(0, int(driver)), len(ds)-1)]
	}
	for _, l := range f.Laps {
		line, d := at(l.CarID, l.DriverIndex)
		if line < 0 || l.Laptime.ms() == 0 {
			continue
		}
		lap := Lap{Line: line, Driver: d, Model: s.Lines[line].Model, Time: l.Laptime.ms(), Valid: l.IsValidForBest != 0}
		for _, x := range l.Splits {
			lap.Sectors = append(lap.Sectors, x.ms())
		}
		s.Laps = append(s.Laps, lap)
	}
	for i, list := range [][]accPenalty{f.Penalties, f.PostRacePenalties} {
		for _, p := range list {
			line, d := at(p.CarID, p.DriverIndex)
			if line < 0 || p.Penalty == "" || strings.EqualFold(p.Penalty, "none") {
				continue
			}
			kind := clean(p.Penalty)
			if strings.HasPrefix(strings.ToLower(kind), "disqualified") {
				s.Lines[line].Out = true
			}
			s.Penalties = append(s.Penalties, Penalty{Line: line, Driver: d, Kind: kind, Reason: clean(p.Reason), Value: int(p.PenaltyValue), Lap: int(p.ViolationInLap), After: i == 1})
		}
	}
	s.Drivers = who.list
	return s, nil
}

// restrictor is a percentage; ACC's files have a fraction.
func restrictor(n num) int {
	if n > 0 && n < 1 {
		return int(n*100 + 0.5)
	}
	return int(n)
}
