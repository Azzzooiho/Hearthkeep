// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/racing"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// WeekendPlan is a race weekend.
type WeekendPlan struct {
	Track  string            `json:"track" maxLength:"200"`
	Layout string            `json:"layout" required:"false" maxLength:"200"`
	Cars   []string          `json:"cars" required:"false" nullable:"false" maxItems:"1000" doc:"Models drivers may choose from (Assetto Corsa)"`
	Grid   []EntryView       `json:"grid" required:"false" nullable:"false" maxItems:"200" doc:"The cars on the grid, or the drivers with a booked place (Assetto Corsa Competizione)"`
	Values map[string]string `json:"values" doc:"By field key; numbers, \"true\", \"false\" and \"14:30\" as text"`
}

func planView(w racing.Weekend) WeekendPlan {
	v := WeekendPlan{Track: w.Track, Layout: w.Layout, Cars: append([]string{}, w.Cars...), Grid: []EntryView{}, Values: w.Values}
	for _, e := range w.Grid {
		v.Grid = append(v.Grid, EntryView{Model: e.Model, Skin: e.Skin, DriverName: e.DriverName, Team: e.Team, GUID: e.GUID,
			Ballast: e.Ballast, Restrictor: e.Restrictor, SpectatorMode: e.SpectatorMode, Number: e.Number, Extra: e.Extra})
	}
	if v.Values == nil {
		v.Values = map[string]string{}
	}
	return v
}

func (p WeekendPlan) weekend() racing.Weekend {
	w := racing.Weekend{Track: p.Track, Layout: p.Layout, Cars: append([]string{}, p.Cars...), Grid: []racing.Entry{}, Values: p.Values}
	for _, e := range p.Grid {
		w.Grid = append(w.Grid, racing.Entry{Model: e.Model, Skin: e.Skin, DriverName: e.DriverName, Team: e.Team, GUID: e.GUID,
			Ballast: e.Ballast, Restrictor: e.Restrictor, SpectatorMode: e.SpectatorMode, Number: e.Number, Extra: e.Extra})
	}
	return w
}

// WeekendField is one option of the builder.
type WeekendField struct {
	Key     string   `json:"key"`
	Step    string   `json:"step" enum:"track,cars,sessions,weather,rules,grid"`
	Kind    string   `json:"kind" enum:"int,float,bool,choice,time"`
	Min     float64  `json:"min"`
	Max     float64  `json:"max" doc:"0 with min 0: no limits"`
	Options []string `json:"options" nullable:"false"`
	Open    bool     `json:"open" doc:"The file may hold other values than the options"`
	More    bool     `json:"more" doc:"Shown under more options"`
}

// WeekendLayout is a layout of a track.
type WeekendLayout struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Pits int    `json:"pits" doc:"0: not known"`
}

// WeekendTrack is a track the server has.
type WeekendTrack struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Layouts []WeekendLayout `json:"layouts" nullable:"false"`
}

// WeekendCar is a car the server has.
type WeekendCar struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Group string   `json:"group"`
	Skins []string `json:"skins" nullable:"false"`
}

// WeekendPreset is a ready-made set of options.
type WeekendPreset struct {
	ID     string            `json:"id"`
	Values map[string]string `json:"values"`
}

// SavedWeekendView is a weekend kept for later.
type SavedWeekendView struct {
	ID        int64       `json:"id"`
	Name      string      `json:"name"`
	Preset    bool        `json:"preset" doc:"Only sessions, weather and rules"`
	Plan      WeekendPlan `json:"plan"`
	UpdatedAt time.Time   `json:"updatedAt"`
}

// WeekendView is what the builder starts from.
type WeekendView struct {
	Game        string             `json:"game" enum:"ac,assettoserver,acc"`
	Now         WeekendPlan        `json:"now"`
	Fields      []WeekendField     `json:"fields" nullable:"false"`
	Tracks      []WeekendTrack     `json:"tracks" nullable:"false"`
	Cars        []WeekendCar       `json:"cars" nullable:"false"`
	Public      bool               `json:"public" doc:"The server is in the game's public list, which ignores some rules (Assetto Corsa Competizione)"`
	Connections int                `json:"connections" doc:"The server's own player limit; 0: none"`
	Running     bool               `json:"running"`
	Presets     []WeekendPreset    `json:"presets" nullable:"false"`
	Saved       []SavedWeekendView `json:"saved" nullable:"false"`
}

// WeekendIssue is something to know about a weekend.
type WeekendIssue struct {
	Code   string            `json:"code"`
	Step   string            `json:"step"`
	Blocks bool              `json:"blocks" doc:"The weekend cannot be used like this"`
	Values map[string]string `json:"values"`
}

// WeekendFileView is a file a weekend makes.
type WeekendFileView struct {
	Path    string `json:"path"`
	Text    string `json:"text"`
	Changed bool   `json:"changed"`
}

type weekendOutput struct{ Body WeekendView }

type weekendCheckOutput struct {
	Body struct {
		Issues []WeekendIssue    `json:"issues" nullable:"false"`
		Files  []WeekendFileView `json:"files" nullable:"false" doc:"Empty while an issue blocks"`
	}
}

type savedWeekendsOutput struct {
	Body struct {
		Saved []SavedWeekendView `json:"saved" nullable:"false"`
	}
}

// RaceSummary is one line of the results list.
type RaceSummary struct {
	ID         int64     `json:"id"`
	Kind       string    `json:"kind" enum:"practice,qualify,race"`
	At         time.Time `json:"at"`
	Track      string    `json:"track"`
	Layout     string    `json:"layout"`
	Drivers    int       `json:"drivers"`
	Winner     string    `json:"winner"`
	Uploaded   bool      `json:"uploaded"`
	Corrected  bool      `json:"corrected"`
	Suggestion int64     `json:"qualifying" doc:"The qualifying that belongs to this race; 0: none"`
}

// RacePerson is a driver.
type RacePerson struct {
	Key     string `json:"key" doc:"Steam ID, or the name when the file has none"`
	Name    string `json:"name"`
	Account string `json:"account" doc:"The panel account; empty when not linked"`
	Me      bool   `json:"me"`
}

// RaceRow is one car in the result.
type RaceRow struct {
	Position   int    `json:"position" doc:"0: disqualified, or no lap finished"`
	Out        bool   `json:"out" doc:"Did not reach the finish"`
	Disq       bool   `json:"disqualified"`
	Drivers    []int  `json:"drivers" nullable:"false" doc:"Indexes in drivers"`
	Number     int    `json:"number"`
	Car        string `json:"car"`
	Team       string `json:"team"`
	Laps       int    `json:"laps"`
	Best       int64  `json:"best" doc:"Milliseconds; 0: none"`
	Total      int64  `json:"total"`
	Gap        int64  `json:"gap"`
	GapLaps    int    `json:"gapLaps"`
	Correction int64  `json:"correction" doc:"Milliseconds added by hand"`
	Fastest    bool   `json:"fastest"`
	// Places are the positions at the end of each lap.
	Places []int `json:"places" nullable:"false" doc:"Position after each lap, for races"`
}

// RaceLap is one lap.
type RaceLap struct {
	Row     int     `json:"row" doc:"Index in rows; -1: the car left"`
	Driver  int     `json:"driver"`
	Time    int64   `json:"time"`
	Sectors []int64 `json:"sectors" nullable:"false"`
	Cuts    int     `json:"cuts"`
	Valid   bool    `json:"valid"`
}

// RacePenalty is a penalty the game gave.
type RacePenalty struct {
	Row    int    `json:"row"`
	Driver int    `json:"driver"`
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	Value  int    `json:"value"`
	Lap    int    `json:"lap"`
	After  bool   `json:"after"`
}

// RaceCorrectionView is a decision made by hand.
type RaceCorrectionView struct {
	ID      int64     `json:"id"`
	Driver  string    `json:"driver"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind" enum:"disqualify,time"`
	Seconds float64   `json:"seconds"`
	Reason  string    `json:"reason"`
	By      string    `json:"by"`
	At      time.Time `json:"at"`
}

// RaceView is a result with everything in it.
type RaceView struct {
	RaceSummary
	File        string               `json:"file"`
	People      []RacePerson         `json:"people" nullable:"false"`
	Rows        []RaceRow            `json:"rows" nullable:"false"`
	Laps        []RaceLap            `json:"laps" nullable:"false"`
	Penalties   []RacePenalty        `json:"penalties" nullable:"false"`
	Corrections []RaceCorrectionView `json:"corrections" nullable:"false"`
}

type raceOutput struct{ Body RaceView }

type racesOutput struct {
	Body struct {
		Races []RaceSummary `json:"races" nullable:"false"`
		More  bool          `json:"more"`
		// Automatic is false for servers that write no result files.
		Automatic bool                    `json:"automatic" doc:"The server writes result files, which are read by themselves"`
		Problems  []instances.RaceProblem `json:"problems" nullable:"false" doc:"Files that could not be read"`
	}
}

type raceUploadOutput struct {
	Body struct {
		ID    int64 `json:"id"`
		Added bool  `json:"added" doc:"false: this result was there already"`
	}
}

type raceInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
	Race int64  `path:"race" minimum:"1"`
}

// RaceRecordView is a driver's best lap with a car.
type RaceRecordView struct {
	Track     string     `json:"track" doc:"Track and layout, to group by"`
	TrackName string     `json:"trackName"`
	Layout    string     `json:"layout"`
	Model     string     `json:"model"`
	Car       string     `json:"car"`
	Driver    RacePerson `json:"driver"`
	Time      int64      `json:"time"`
	At        time.Time  `json:"at"`
	Race      int64      `json:"race"`
}

type raceRecordsOutput struct {
	Body struct {
		Records []RaceRecordView `json:"records" nullable:"false"`
	}
}

// ChampionshipRound is a race of a championship.
type ChampionshipRound struct {
	Name    string `json:"name" minLength:"1" maxLength:"100"`
	Race    int64  `json:"race" required:"false" minimum:"0" doc:"0: not raced yet"`
	Qualify int64  `json:"qualify" required:"false" minimum:"0" doc:"For the pole; 0: none"`
}

// ChampionshipPlan is what people decide about a championship.
type ChampionshipPlan struct {
	Name     string              `json:"name" minLength:"1" maxLength:"100"`
	Points   racing.Points       `json:"points"`
	Drop     int                 `json:"drop" required:"false" minimum:"0" maximum:"99" doc:"How many of the worst rounds do not count"`
	Teams    []racing.Team       `json:"teams" required:"false" nullable:"false" maxItems:"100"`
	Rounds   []ChampionshipRound `json:"rounds" nullable:"false" minItems:"1" maxItems:"100"`
	Finished bool                `json:"finished" required:"false"`
}

// ChampionshipSummary is one line of the list.
type ChampionshipSummary struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Rounds   int    `json:"rounds"`
	Raced    int    `json:"raced"`
	Leader   string `json:"leader"`
	Points   int    `json:"points"`
	Finished bool   `json:"finished"`
}

// StandingView is a line in the table.
type StandingView struct {
	Driver   *RacePerson    `json:"driver,omitempty" doc:"Not for teams"`
	Name     string         `json:"name"`
	Team     string         `json:"team"`
	Position int            `json:"position"`
	Points   int            `json:"points"`
	Wins     int            `json:"wins"`
	Podiums  int            `json:"podiums"`
	Rounds   []racing.Score `json:"rounds" nullable:"false"`
}

type championshipOutput struct {
	Body struct {
		ID      int64            `json:"id"`
		Plan    ChampionshipPlan `json:"plan"`
		Drivers []StandingView   `json:"drivers" nullable:"false"`
		Teams   []StandingView   `json:"teams" nullable:"false"`
	}
}

type championshipsOutput struct {
	Body struct {
		Championships []ChampionshipSummary    `json:"championships" nullable:"false"`
		Points        map[string]racing.Points `json:"points" doc:"Ready-made points systems"`
	}
}

type championshipInput struct {
	ID           string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
	Championship int64  `path:"championship" minimum:"1"`
}

func (s *Server) raceErr(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return problem(404, say.New("this is not there any more"))
	}
	return s.instErr(err)
}

func raceSummary(r store.RaceResult, fixes []store.RaceCorrection) RaceSummary {
	x := r.Session
	v := RaceSummary{ID: r.ID, Kind: x.Kind, At: x.At, Track: r.Names.Track, Layout: x.Layout, Drivers: len(x.Lines), Uploaded: r.UploadedBy != "", Corrected: len(fixes) > 0}
	for _, row := range racing.Classify(x, corrections(fixes)) {
		if row.Position == 1 && len(x.Lines[row.Line].Drivers) > 0 {
			v.Winner = x.Drivers[x.Lines[row.Line].Drivers[0]].Name
		}
	}
	return v
}

func corrections(list []store.RaceCorrection) []racing.Correction {
	out := make([]racing.Correction, len(list))
	for i := range list {
		out[i] = list[i].Correction
	}
	return out
}

func person(d racing.Driver, links map[string]store.User, me int64) RacePerson {
	u, ok := links[d.Key]
	return RacePerson{Key: d.Key, Name: d.Name, Account: u.Username, Me: ok && u.ID == me}
}

func (s *Server) raceView(ctx context.Context, instanceID string, id, me int64) (*raceOutput, error) {
	r, err := s.d.Store.Race(ctx, instanceID, id)
	if err != nil {
		return nil, s.raceErr(err)
	}
	fixes, err := s.d.Store.RaceCorrections(ctx, id)
	if err != nil {
		return nil, s.raceErr(err)
	}
	links, err := s.d.Store.RaceDrivers(ctx)
	if err != nil {
		return nil, s.raceErr(err)
	}
	x := r.Session
	v := RaceView{RaceSummary: raceSummary(r, fixes), File: r.File, People: []RacePerson{}, Rows: []RaceRow{}, Laps: []RaceLap{}, Penalties: []RacePenalty{}, Corrections: []RaceCorrectionView{}}
	if x.Kind == racing.Race {
		if v.Suggestion, err = s.d.Store.QualifyingFor(ctx, r); err != nil {
			return nil, s.raceErr(err)
		}
	}
	for _, d := range x.Drivers {
		v.People = append(v.People, person(d, links, me))
	}
	disq := func(line racing.Line) bool {
		return slices.ContainsFunc(fixes, func(c store.RaceCorrection) bool {
			return c.Kind == racing.Disqualify && slices.ContainsFunc(line.Drivers, func(d int) bool { return x.Drivers[d].Key == c.Driver })
		})
	}
	rows := racing.Classify(x, corrections(fixes))
	_, fastest := racing.Fastest(x, rows)
	var chart [][]int
	if x.Kind == racing.Race {
		chart = racing.Chart(x)
	}
	at := make([]int, len(x.Lines)) // row of each line
	for i, row := range rows {
		l := x.Lines[row.Line]
		at[row.Line] = i
		rv := RaceRow{Position: row.Position, Out: row.Out, Disq: disq(l), Drivers: append([]int{}, l.Drivers...), Number: l.Number, Car: r.Names.Cars[l.Model], Team: l.Team,
			Laps: row.Laps, Best: row.Best, Total: row.Total, Gap: row.Gap, GapLaps: row.GapLaps, Correction: row.Correction, Places: []int{}}
		rv.Fastest = fastest > 0 && row.Best == fastest && !rv.Disq
		if row.Line < len(chart) {
			rv.Places = append(rv.Places, chart[row.Line]...)
		}
		v.Rows = append(v.Rows, rv)
	}
	rowOf := func(line int) int {
		if line < 0 || line >= len(at) {
			return -1
		}
		return at[line]
	}
	for _, l := range x.Laps {
		v.Laps = append(v.Laps, RaceLap{Row: rowOf(l.Line), Driver: l.Driver, Time: l.Time, Sectors: append([]int64{}, l.Sectors...), Cuts: l.Cuts, Valid: l.Valid})
	}
	for _, p := range x.Penalties {
		v.Penalties = append(v.Penalties, RacePenalty{Row: rowOf(p.Line), Driver: p.Driver, Kind: p.Kind, Reason: p.Reason, Value: p.Value, Lap: p.Lap, After: p.After})
	}
	for _, c := range fixes {
		name := c.Driver
		if i := slices.IndexFunc(x.Drivers, func(d racing.Driver) bool { return d.Key == c.Driver }); i >= 0 {
			name = x.Drivers[i].Name
		}
		v.Corrections = append(v.Corrections, RaceCorrectionView{ID: c.ID, Driver: c.Driver, Name: name, Kind: c.Kind, Seconds: float64(c.Millis) / 1000, Reason: c.Reason, By: c.By, At: c.At})
	}
	return &raceOutput{Body: v}, nil
}

func (s *Server) savedWeekends(ctx context.Context, id string) ([]SavedWeekendView, error) {
	list, err := s.d.Store.SavedWeekends(ctx, id)
	if err != nil {
		return nil, err
	}
	out := []SavedWeekendView{}
	for _, w := range list {
		out = append(out, SavedWeekendView{ID: w.ID, Name: w.Name, Preset: w.Preset, Plan: planView(w.Plan), UpdatedAt: w.UpdatedAt})
	}
	return out, nil
}

func (s *Server) registerRaces(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security = sessionSecurity
		op.Tags = []string{"Racing"}
		op.Errors = []int{401, 403, 404, 409, 422, 502}
		return op
	}
	m := func() *instances.Manager { return s.d.Instances }

	huma.Register(api, reg(huma.Operation{
		OperationID: "getWeekend", Method: http.MethodGet, Path: "/instances/{id}/race-weekend",
		Summary: "What the race weekend builder starts from",
	}), func(ctx context.Context, in *idPath) (*weekendOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Racing); err != nil {
			return nil, err
		}
		w, err := m().Weekend(ctx, in.ID)
		if err != nil {
			return nil, s.raceErr(err)
		}
		v := WeekendView{Game: w.Game, Now: planView(w.Now), Fields: []WeekendField{}, Tracks: []WeekendTrack{}, Cars: []WeekendCar{}, Public: w.Facts.Public,
			Connections: w.Facts.Connections, Running: w.Running, Presets: []WeekendPreset{}}
		for _, f := range w.Fields {
			v.Fields = append(v.Fields, WeekendField{Key: f.Key, Step: f.Step, Kind: f.Kind, Min: f.Min, Max: f.Max, Options: append([]string{}, f.Options...), Open: f.Open, More: f.More})
		}
		for _, t := range w.Facts.Tracks {
			tv := WeekendTrack{ID: t.ID, Name: t.Name, Layouts: []WeekendLayout{}}
			for _, l := range t.Layouts {
				tv.Layouts = append(tv.Layouts, WeekendLayout(l))
			}
			v.Tracks = append(v.Tracks, tv)
		}
		for _, c := range w.Facts.Cars {
			v.Cars = append(v.Cars, WeekendCar{ID: c.ID, Name: c.Name, Group: c.Group, Skins: append([]string{}, c.Skins...)})
		}
		presets := racing.Presets(w.Game)
		for _, id := range []string{"quick", "sprint", "endurance"} {
			if p, ok := presets[id]; ok {
				v.Presets = append(v.Presets, WeekendPreset{ID: id, Values: p})
			}
		}
		if v.Saved, err = s.savedWeekends(ctx, in.ID); err != nil {
			return nil, s.raceErr(err)
		}
		return &weekendOutput{Body: v}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "checkWeekend", Method: http.MethodPost, Path: "/instances/{id}/race-weekend/check",
		Summary: "Look for problems in a race weekend and show the files it makes", Description: "Changes nothing. Passwords in the files are hidden.",
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
		Body WeekendPlan
	}) (*weekendCheckOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Racing); err != nil {
			return nil, err
		}
		issues, files, err := m().CheckWeekend(ctx, in.ID, in.Body.weekend())
		if err != nil {
			return nil, s.raceErr(err)
		}
		out := &weekendCheckOutput{}
		out.Body.Issues, out.Body.Files = []WeekendIssue{}, []WeekendFileView{}
		for _, i := range issues {
			out.Body.Issues = append(out.Body.Issues, WeekendIssue(i))
		}
		for _, f := range files {
			out.Body.Files = append(out.Body.Files, WeekendFileView(f))
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "applyWeekend", Method: http.MethodPut, Path: "/instances/{id}/race-weekend",
		Summary:     "Set the server to a race weekend",
		Description: "A running server is only changed with restart, which ends the session that is being driven and needs the power permission too.",
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
		Body struct {
			Weekend WeekendPlan `json:"weekend"`
			Restart bool        `json:"restart" required:"false"`
		}
	}) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Racing); err != nil {
			return nil, err
		}
		if in.Body.Restart {
			if _, _, err := s.authorize(ctx, in.ID, rbac.Power); err != nil {
				return nil, err
			}
		}
		if err := m().ApplyWeekend(ctx, in.ID, in.Body.Weekend.weekend(), in.Body.Restart); err != nil {
			return nil, s.raceErr(err)
		}
		s.audit(ctx, "race.weekend", "instance:"+in.ID, map[string]any{"track": in.Body.Weekend.Track, "restart": in.Body.Restart})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "saveWeekend", Method: http.MethodPost, Path: "/instances/{id}/race-weekend/saved",
		Summary: "Keep a race weekend, or a preset, for later", Description: "One with the same name is replaced.",
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
		Body struct {
			Name   string      `json:"name" minLength:"1" maxLength:"100"`
			Preset bool        `json:"preset" required:"false" doc:"Keep only sessions, weather and rules"`
			Plan   WeekendPlan `json:"plan"`
		}
	}) (*savedWeekendsOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Racing); err != nil {
			return nil, err
		}
		if err := m().SaveWeekend(ctx, in.ID, in.Body.Name, in.Body.Preset, in.Body.Plan.weekend()); err != nil {
			return nil, s.raceErr(err)
		}
		s.audit(ctx, "race.weekend_save", "instance:"+in.ID, map[string]any{"name": in.Body.Name, "preset": in.Body.Preset})
		out := &savedWeekendsOutput{}
		var err error
		out.Body.Saved, err = s.savedWeekends(ctx, in.ID)
		return out, err
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteWeekend", Method: http.MethodDelete, Path: "/instances/{id}/race-weekend/saved/{weekend}",
		Summary: "Delete a saved race weekend",
	}), func(ctx context.Context, in *struct {
		ID      string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
		Weekend int64  `path:"weekend" minimum:"1"`
	}) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Racing); err != nil {
			return nil, err
		}
		if err := s.d.Store.DeleteWeekend(ctx, in.ID, in.Weekend); err != nil {
			return nil, s.raceErr(err)
		}
		s.audit(ctx, "race.weekend_delete", "instance:"+in.ID, map[string]any{"id": in.Weekend})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "listRaces", Method: http.MethodGet, Path: "/instances/{id}/races", Summary: "Results, the newest first",
	}), func(ctx context.Context, in *struct {
		ID     string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
		Kind   string `query:"kind" enum:"practice,qualify,race"`
		Offset int    `query:"offset" minimum:"0"`
		Limit  int    `query:"limit" minimum:"1" maximum:"200" default:"30"`
	}) (*racesOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		inst, err := m().Get(ctx, in.ID)
		if err != nil {
			return nil, s.raceErr(err)
		}
		t, err := m().Template(inst)
		if err != nil {
			return nil, s.raceErr(err)
		}
		list, err := s.d.Store.Races(ctx, in.ID, in.Kind, in.Limit+1, in.Offset)
		if err != nil {
			return nil, s.raceErr(err)
		}
		out := &racesOutput{}
		out.Body.Races = []RaceSummary{}
		out.Body.Automatic = racing.ResultDir(t.Racing) != ""
		if len(list) > in.Limit {
			list, out.Body.More = list[:in.Limit], true
		}
		for _, r := range list {
			fixes, err := s.d.Store.RaceCorrections(ctx, r.ID)
			if err != nil {
				return nil, s.raceErr(err)
			}
			v := raceSummary(r, fixes)
			if v.Kind == racing.Race {
				if v.Suggestion, err = s.d.Store.QualifyingFor(ctx, r); err != nil {
					return nil, s.raceErr(err)
				}
			}
			out.Body.Races = append(out.Body.Races, v)
		}
		out.Body.Problems, err = m().RaceProblems(ctx, in.ID)
		return out, err
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "uploadRace", Method: http.MethodPut, Path: "/instances/{id}/races/upload",
		Summary: "Add a result file by hand", Description: "The JSON file as the game wrote it, up to 32 MiB.", MaxBodyBytes: racing.MaxResultSize,
	}), func(ctx context.Context, in *struct {
		ID      string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
		Name    string `query:"name" required:"true" minLength:"1" maxLength:"255" doc:"The file's name; the date in it is used"`
		RawBody []byte `contentType:"application/octet-stream"`
	}) (*raceUploadOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.Racing)
		if err != nil {
			return nil, err
		}
		out := &raceUploadOutput{}
		if out.Body.ID, out.Body.Added, err = m().UploadRace(ctx, in.ID, in.Name, in.RawBody, cur.User.Username); err != nil {
			return nil, s.raceErr(err)
		}
		if out.Body.Added {
			s.audit(ctx, "race.upload", "instance:"+in.ID, map[string]any{"file": in.Name, "race": out.Body.ID})
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "getRace", Method: http.MethodGet, Path: "/instances/{id}/races/{race}", Summary: "One result, with laps, penalties and corrections",
	}), func(ctx context.Context, in *raceInput) (*raceOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.View)
		if err != nil {
			return nil, err
		}
		return s.raceView(ctx, in.ID, in.Race, cur.User.ID)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteRace", Method: http.MethodDelete, Path: "/instances/{id}/races/{race}",
		Summary: "Delete a result", Description: "Refused while a championship counts it. The game's own file stays; it is not read again.",
	}), func(ctx context.Context, in *raceInput) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Racing); err != nil {
			return nil, err
		}
		if err := m().DeleteRace(ctx, in.ID, in.Race); err != nil {
			return nil, s.raceErr(err)
		}
		s.audit(ctx, "race.delete", "instance:"+in.ID, map[string]any{"race": in.Race})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "correctRace", Method: http.MethodPost, Path: "/instances/{id}/races/{race}/corrections",
		Summary: "Disqualify a driver or change their race time", Description: "The original result is kept; championships are counted anew.",
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
		Race int64  `path:"race" minimum:"1"`
		Body struct {
			Driver  string  `json:"driver" minLength:"1" maxLength:"300"`
			Kind    string  `json:"kind" enum:"disqualify,time"`
			Seconds float64 `json:"seconds" required:"false" minimum:"-3600" maximum:"3600" doc:"Less than 0 gives time back"`
			Reason  string  `json:"reason" minLength:"1" maxLength:"500"`
		}
	}) (*raceOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.Racing)
		if err != nil {
			return nil, err
		}
		c := store.RaceCorrection{ResultID: in.Race, Correction: racing.Correction{Driver: in.Body.Driver, Kind: in.Body.Kind, Millis: int64(in.Body.Seconds * 1000)}, Reason: in.Body.Reason, By: cur.User.Username}
		if err := m().CorrectRace(ctx, in.ID, c); err != nil {
			return nil, s.raceErr(err)
		}
		out, err := s.raceView(ctx, in.ID, in.Race, cur.User.ID)
		if err != nil {
			return nil, err
		}
		s.audit(ctx, "race.correct", "instance:"+in.ID, map[string]any{"race": in.Race, "driver": driverName(out, in.Body.Driver), "kind": in.Body.Kind, "seconds": in.Body.Seconds, "reason": in.Body.Reason})
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "undoRaceCorrection", Method: http.MethodDelete, Path: "/instances/{id}/races/{race}/corrections/{correction}",
		Summary: "Take a correction back",
	}), func(ctx context.Context, in *struct {
		ID         string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
		Race       int64  `path:"race" minimum:"1"`
		Correction int64  `path:"correction" minimum:"1"`
	}) (*raceOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.Racing)
		if err != nil {
			return nil, err
		}
		before, err := s.raceView(ctx, in.ID, in.Race, cur.User.ID)
		if err != nil {
			return nil, err
		}
		if err := s.d.Store.DeleteRaceCorrection(ctx, in.Race, in.Correction); err != nil {
			return nil, s.raceErr(err)
		}
		for _, c := range before.Body.Corrections {
			if c.ID == in.Correction {
				s.audit(ctx, "race.correction_undo", "instance:"+in.ID, map[string]any{"race": in.Race, "driver": c.Name, "kind": c.Kind, "seconds": c.Seconds, "reason": c.Reason})
			}
		}
		return s.raceView(ctx, in.ID, in.Race, cur.User.ID)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "listRaceRecords", Method: http.MethodGet, Path: "/instances/{id}/race-records",
		Summary: "Every driver's best lap by track and car, the fastest first",
	}), func(ctx context.Context, in *idPath) (*raceRecordsOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.View)
		if err != nil {
			return nil, err
		}
		list, err := s.d.Store.RaceRecords(ctx, in.ID)
		if err != nil {
			return nil, s.raceErr(err)
		}
		links, err := s.d.Store.RaceDrivers(ctx)
		if err != nil {
			return nil, s.raceErr(err)
		}
		out := &raceRecordsOutput{}
		out.Body.Records = []RaceRecordView{}
		for _, r := range list {
			out.Body.Records = append(out.Body.Records, RaceRecordView{Track: r.Track + "/" + r.Layout, TrackName: r.Names.Track, Layout: r.Layout, Model: r.Model, Car: r.Names.Cars[r.Model],
				Driver: person(racing.Driver{Key: r.Driver, Name: r.Name}, links, cur.User.ID), Time: r.Millis, At: r.At, Race: r.ResultID})
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "linkRaceDriver", Method: http.MethodPut, Path: "/instances/{id}/race-drivers",
		Summary:     "Say which panel account a driver is",
		Description: "Admins can link anyone. Others can only say that a driver nobody claimed is themselves, or take that back.",
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
		Body struct {
			Driver  string `json:"driver" minLength:"1" maxLength:"300"`
			Account string `json:"account" required:"false" maxLength:"100" doc:"User name; empty for nobody"`
		}
	}) (*struct{}, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.View)
		if err != nil {
			return nil, err
		}
		records, err := s.d.Store.RaceRecords(ctx, in.ID)
		if err != nil {
			return nil, s.raceErr(err)
		}
		i := slices.IndexFunc(records, func(r store.RaceRecord) bool { return r.Driver == in.Body.Driver })
		if i < 0 {
			return nil, problem(404, say.New("this driver has no lap on this server"))
		}
		links, err := s.d.Store.RaceDrivers(ctx)
		if err != nil {
			return nil, s.raceErr(err)
		}
		now, linked := links[in.Body.Driver]
		if !cur.User.IsAdmin && (linked && now.ID != cur.User.ID || in.Body.Account != "" && in.Body.Account != cur.User.Username) {
			return nil, problem(403, say.New("only an admin can link a driver to someone else, or change another person's link"))
		}
		var user int64
		if in.Body.Account != "" {
			u, err := s.d.Store.UserByUsername(ctx, in.Body.Account)
			if errors.Is(err, store.ErrNotFound) {
				return nil, problem(422, say.Errorf("there is no account called %q", in.Body.Account))
			}
			if err != nil {
				return nil, s.raceErr(err)
			}
			user = u.ID
		}
		if err := s.d.Store.LinkRaceDriver(ctx, in.Body.Driver, user); err != nil {
			return nil, s.raceErr(err)
		}
		s.audit(ctx, "race.link", "instance:"+in.ID, map[string]any{"driver": records[i].Name, "key": in.Body.Driver, "account": in.Body.Account})
		return nil, nil
	})

	s.registerChampionships(api, reg)
}

func driverName(r *raceOutput, key string) string {
	for _, p := range r.Body.People {
		if p.Key == key {
			return p.Name
		}
	}
	return key
}

func (s *Server) championshipView(ctx context.Context, instanceID string, id, me int64) (*championshipOutput, error) {
	c, err := s.d.Instances.Championship(ctx, instanceID, id)
	if err != nil {
		return nil, s.raceErr(err)
	}
	links, err := s.d.Store.RaceDrivers(ctx)
	if err != nil {
		return nil, s.raceErr(err)
	}
	out := &championshipOutput{}
	out.Body.ID = c.ID
	out.Body.Plan = ChampionshipPlan{Name: c.Name, Points: c.Points, Drop: c.Drop, Teams: append([]racing.Team{}, c.Teams...), Rounds: []ChampionshipRound{}, Finished: c.FinishedAt != nil}
	for _, r := range c.Rounds {
		out.Body.Plan.Rounds = append(out.Body.Plan.Rounds, ChampionshipRound{Name: r.Name, Race: r.RaceID, Qualify: r.QualifyID})
	}
	table := func(list []racing.Standing, drivers bool) []StandingView {
		v := []StandingView{}
		for _, x := range list {
			sv := StandingView{Name: x.Name, Team: x.Team, Position: x.Position, Points: x.Points, Wins: x.Wins, Podiums: x.Podiums, Rounds: append([]racing.Score{}, x.Rounds...)}
			if drivers {
				p := person(racing.Driver{Key: x.Key, Name: x.Name}, links, me)
				sv.Driver = &p
			}
			v = append(v, sv)
		}
		return v
	}
	out.Body.Drivers, out.Body.Teams = table(c.Drivers, true), table(c.Table, false)
	return out, nil
}

func (s *Server) registerChampionships(api huma.API, reg func(huma.Operation) huma.Operation) {
	m := func() *instances.Manager { return s.d.Instances }
	save := func(ctx context.Context, instanceID string, id int64, p ChampionshipPlan) (*championshipOutput, error) {
		cur, _, err := s.authorize(ctx, instanceID, rbac.Racing)
		if err != nil {
			return nil, err
		}
		c := store.Championship{}
		action := "championship.create"
		if id != 0 {
			action = "championship.change"
			if c, err = s.d.Store.Championship(ctx, instanceID, id); err != nil {
				return nil, s.raceErr(err)
			}
		}
		c.Name, c.Points, c.Drop, c.Teams, c.Rounds = p.Name, p.Points, p.Drop, p.Teams, nil
		for _, r := range p.Rounds {
			c.Rounds = append(c.Rounds, store.ChampionshipRound{Name: r.Name, RaceID: r.Race, QualifyID: r.Qualify})
		}
		switch {
		case !p.Finished:
			c.FinishedAt = nil
		case c.FinishedAt == nil:
			now := time.Now()
			c.FinishedAt = &now
		}
		if id, err = m().SaveChampionship(ctx, instanceID, c); err != nil {
			return nil, s.raceErr(err)
		}
		s.audit(ctx, action, "instance:"+instanceID, map[string]any{"championship": id, "name": p.Name, "finished": p.Finished})
		return s.championshipView(ctx, instanceID, id, cur.User.ID)
	}

	huma.Register(api, reg(huma.Operation{
		OperationID: "listChampionships", Method: http.MethodGet, Path: "/instances/{id}/championships", Summary: "Championships, the newest first",
	}), func(ctx context.Context, in *idPath) (*championshipsOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		list, err := s.d.Store.Championships(ctx, in.ID)
		if err != nil {
			return nil, s.raceErr(err)
		}
		out := &championshipsOutput{}
		out.Body.Championships, out.Body.Points = []ChampionshipSummary{}, racing.PointsPresets
		for _, c := range list {
			x, err := m().Championship(ctx, in.ID, c.ID)
			if err != nil {
				return nil, s.raceErr(err)
			}
			v := ChampionshipSummary{ID: c.ID, Name: c.Name, Rounds: len(c.Rounds), Finished: c.FinishedAt != nil}
			for _, r := range c.Rounds {
				if r.RaceID != 0 {
					v.Raced++
				}
			}
			if len(x.Drivers) > 0 {
				v.Leader, v.Points = x.Drivers[0].Name, x.Drivers[0].Points
			}
			out.Body.Championships = append(out.Body.Championships, v)
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "createChampionship", Method: http.MethodPost, Path: "/instances/{id}/championships", Summary: "Start a championship",
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
		Body ChampionshipPlan
	}) (*championshipOutput, error) {
		return save(ctx, in.ID, 0, in.Body)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "getChampionship", Method: http.MethodGet, Path: "/instances/{id}/championships/{championship}",
		Summary: "A championship and its standings", Description: "Counted anew from the results and corrections every time.",
	}), func(ctx context.Context, in *championshipInput) (*championshipOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.View)
		if err != nil {
			return nil, err
		}
		return s.championshipView(ctx, in.ID, in.Championship, cur.User.ID)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "updateChampionship", Method: http.MethodPut, Path: "/instances/{id}/championships/{championship}", Summary: "Change a championship",
	}), func(ctx context.Context, in *struct {
		ID           string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
		Championship int64  `path:"championship" minimum:"1"`
		Body         ChampionshipPlan
	}) (*championshipOutput, error) {
		return save(ctx, in.ID, in.Championship, in.Body)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteChampionship", Method: http.MethodDelete, Path: "/instances/{id}/championships/{championship}",
		Summary: "Delete a championship", Description: "The race results stay.",
	}), func(ctx context.Context, in *championshipInput) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Racing); err != nil {
			return nil, err
		}
		c, err := s.d.Store.Championship(ctx, in.ID, in.Championship)
		if err != nil {
			return nil, s.raceErr(err)
		}
		if err := s.d.Store.DeleteChampionship(ctx, in.ID, in.Championship); err != nil {
			return nil, s.raceErr(err)
		}
		s.audit(ctx, "championship.delete", "instance:"+in.ID, map[string]any{"name": c.Name})
		return nil, nil
	})
}
