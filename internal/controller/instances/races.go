// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/racing"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

const (
	raceInterval = time.Minute
	// raceSettle is how long a result file must have been left alone.
	raceSettle = 5 * time.Second
	// racesPerPass keeps a folder full of old results from taking over.
	racesPerPass = 200
)

// raceLoop imports results: of running servers every minute, and of all
// race servers once when the panel starts.
func (m *Manager) raceLoop(ctx context.Context) {
	t := time.NewTicker(raceInterval)
	defer t.Stop()
	for first := true; ; first = false {
		all, err := m.d.Store.Instances(ctx)
		if err != nil && ctx.Err() == nil {
			m.d.Log.Warn("race results", "err", err)
		}
		for _, in := range all {
			if in.InstallState == store.InstallInstalled && (first || m.isRunning(in.ID)) {
				m.importRaces(ctx, in.ID)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (m *Manager) importRaces(ctx context.Context, id string) {
	if err := m.ImportRaces(ctx, id); err != nil && ctx.Err() == nil {
		m.d.Log.Debug("race results", "instance", id, "err", err)
	}
}

// importRacesSoon looks once more after a server stopped, when its last
// file is complete.
func (m *Manager) importRacesSoon(ctx context.Context, id string) {
	if in, t, err := m.getWithTemplate(ctx, id); err != nil || in.InstallState != store.InstallInstalled || racing.ResultDir(t.Racing) == "" {
		return
	}
	select {
	case <-ctx.Done():
	case <-time.After(raceSettle + time.Second):
		m.importRaces(ctx, id)
	}
}

// ImportRaces reads the result files that are new or changed.
func (m *Manager) ImportRaces(ctx context.Context, id string) error {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return err
	}
	dir := racing.ResultDir(t.Racing)
	if dir == "" {
		return nil
	}
	m.racing.Lock() // one server at a time
	defer m.racing.Unlock()
	list, err := m.ListFiles(ctx, id, dir)
	if isMissing(err) {
		return nil // no session was finished yet
	}
	if err != nil {
		return err
	}
	known, err := m.d.Store.RaceFiles(ctx, id)
	if err != nil {
		return err
	}
	read := 0
	for _, f := range list {
		// ACC can also write the list of drivers there.
		if f.IsDir || !strings.HasSuffix(strings.ToLower(f.Name), ".json") || strings.Contains(f.Name, "entrylist") {
			continue
		}
		stamp := fmt.Sprintf("%d %d", f.Size, f.ModTime.UnixNano())
		if known[f.Name].Stamp == stamp || time.Since(f.ModTime) < raceSettle {
			continue
		}
		if read++; read > racesPerPass {
			break // the rest next time
		}
		data, _, err := m.readFileMax(ctx, id, f.Path, racing.MaxResultSize)
		if err != nil {
			return err
		}
		note := store.RaceFile{File: f.Name, Stamp: stamp}
		if _, _, err := m.addRace(ctx, in, t, f.Name, data, f.ModTime, ""); err != nil {
			var said *say.Error
			switch {
			case errors.Is(err, racing.ErrEmpty): // nothing happened; nothing to tell
			case errors.As(err, &said):
				if note.Problem, err = json.Marshal(RaceProblem{Text: said.Error(), Code: said.Code, Values: said.Values}); err != nil {
					return err
				}
			default:
				return err
			}
		}
		if err := m.d.Store.SetRaceFile(ctx, id, note); err != nil {
			return err
		}
	}
	return nil
}

// RaceProblem says why a result file could not be read.
type RaceProblem struct {
	File   string   `json:"file"`
	Text   string   `json:"text"`
	Code   string   `json:"code"`
	Values []string `json:"values"`
}

// RaceProblems lists the files that could not be read.
func (m *Manager) RaceProblems(ctx context.Context, id string) ([]RaceProblem, error) {
	files, err := m.d.Store.RaceFiles(ctx, id)
	if err != nil {
		return nil, err
	}
	out := []RaceProblem{}
	for _, f := range files {
		if f.Problem == nil {
			continue
		}
		var p RaceProblem
		if err := json.Unmarshal(f.Problem, &p); err != nil {
			return nil, err
		}
		p.File = f.File
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b RaceProblem) int { return strings.Compare(b.File, a.File) })
	return out[:min(len(out), 20)], nil
}

// addRace reads a result and saves it.
func (m *Manager) addRace(ctx context.Context, in store.Instance, t *templates.Template, name string, data []byte, written time.Time, by string) (int64, bool, error) {
	s, err := racing.Parse(name, data)
	if err != nil {
		return 0, false, err
	}
	if (s.Game == racing.ACC) != (t.Racing == racing.ACC) {
		return 0, false, say.Errorf("%w: this is a result of the other Assetto Corsa game", racing.ErrUnreadable)
	}
	// The name has the server's clock without its time zone, the file has
	// the right moment, unless it was copied or restored later.
	if d := s.At.Sub(written); s.At.IsZero() || !written.IsZero() && d.Abs() < 36*time.Hour {
		s.At = written
	}
	if s.At.IsZero() || s.At.After(time.Now()) {
		s.At = time.Now()
	}
	sum := sha256.Sum256(data)
	r := store.RaceResult{InstanceID: in.ID, File: name, Hash: hex.EncodeToString(sum[:]), UploadedBy: by, Names: m.raceNames(ctx, in.ID, t, s), Session: s}
	return m.d.Store.AddRace(ctx, r)
}

// raceNames looks up how the track and the cars are called.
func (m *Manager) raceNames(ctx context.Context, id string, t *templates.Template, s *racing.Session) store.RaceNames {
	n := store.RaceNames{Cars: map[string]string{}}
	models := map[string]bool{}
	for _, l := range s.Lines {
		models[l.Model] = true
	}
	for _, l := range s.Laps {
		models[l.Model] = true
	}
	if s.Game == racing.ACC {
		n.Track, _ = racing.ACCNames(s.Track, "")
		for c := range models {
			_, n.Cars[c] = racing.ACCNames("", c)
		}
		return n
	}
	n.Track = s.Track
	if t.Content == nil {
		return n
	}
	// The names come from a file, so they must be plain folder names.
	safe := func(v string) bool { return contentNameRe.MatchString(v) && !strings.Contains(v, "..") }
	if safe(s.Track) {
		dir := path.Join(t.Content.Dir, "tracks", s.Track, "ui")
		name := ""
		if safe(s.Layout) {
			name = m.uiName(ctx, id, path.Join(dir, s.Layout, "ui_track.json"))
		}
		if name == "" {
			name = m.uiName(ctx, id, path.Join(dir, "ui_track.json"))
		}
		if name != "" {
			n.Track = name
		}
	}
	for c := range models {
		n.Cars[c] = c
		if safe(c) {
			if name := m.uiName(ctx, id, path.Join(t.Content.Dir, "cars", c, "ui", "ui_car.json")); name != "" {
				n.Cars[c] = name
			}
		}
	}
	return n
}

// UploadRace adds a result file by hand.
func (m *Manager) UploadRace(ctx context.Context, id, name string, data []byte, by string) (int64, bool, error) {
	in, t, err := m.raceServer(ctx, id)
	if err != nil {
		return 0, false, err
	}
	rid, added, err := m.addRace(ctx, in, t, path.Base(name), data, time.Time{}, by)
	if errors.Is(err, racing.ErrUnreadable) || errors.Is(err, racing.ErrEmpty) {
		return 0, false, errors.Join(ErrInvalid, err)
	}
	return rid, added, err
}

// CorrectRace adds a decision to a result.
func (m *Manager) CorrectRace(ctx context.Context, id string, c store.RaceCorrection) error {
	r, err := m.d.Store.Race(ctx, id, c.ResultID)
	if err != nil {
		return err
	}
	c.Reason = strings.TrimSpace(c.Reason)
	switch {
	case c.Reason == "" || len(c.Reason) > 500:
		return say.Errorf("%w: write down why, in up to 500 letters", ErrInvalid)
	case !slices.ContainsFunc(r.Session.Drivers, func(d racing.Driver) bool { return d.Key == c.Driver }):
		return say.Errorf("%w: this driver did not take part", ErrInvalid)
	case c.Kind == racing.Disqualify:
		c.Millis = 0
	case c.Kind != racing.AddTime:
		return say.Errorf("%w: unknown kind of correction %q", ErrInvalid, c.Kind)
	case r.Session.Kind != racing.Race:
		return say.Errorf("%w: only races can have a time penalty", ErrInvalid)
	case c.Millis == 0 || c.Millis > 3_600_000 || c.Millis < -3_600_000:
		return say.Errorf("%w: a time penalty is up to an hour, and not 0", ErrInvalid)
	}
	c.At = time.Now()
	return m.d.Store.AddRaceCorrection(ctx, c)
}

// DeleteRace removes a result, unless a championship counts it.
func (m *Manager) DeleteRace(ctx context.Context, id string, race int64) error {
	list, err := m.d.Store.Championships(ctx, id)
	if err != nil {
		return err
	}
	for _, c := range list {
		if slices.ContainsFunc(c.Rounds, func(r store.ChampionshipRound) bool { return r.RaceID == race || r.QualifyID == race }) {
			return say.Errorf("%w: this result counts for the championship %q; take it out there first", ErrInvalid, c.Name)
		}
	}
	return m.d.Store.DeleteRace(ctx, id, race)
}

// Standings are a championship's tables.
type Standings struct {
	store.Championship
	Drivers []racing.Standing
	Table   []racing.Standing // of the teams
	// Results are the races and qualifyings of the rounds, by ID.
	Results map[int64]store.RaceResult
}

// Championship counts a championship from its results and corrections.
func (m *Manager) Championship(ctx context.Context, id string, cid int64) (Standings, error) {
	c, err := m.d.Store.Championship(ctx, id, cid)
	if err != nil {
		return Standings{}, err
	}
	return m.count(ctx, c)
}

func (m *Manager) count(ctx context.Context, c store.Championship) (Standings, error) {
	out := Standings{Championship: c, Results: map[int64]store.RaceResult{}}
	get := func(rid int64) (*racing.Session, []racing.Correction, error) {
		if rid == 0 {
			return nil, nil, nil
		}
		r, err := m.d.Store.Race(ctx, c.InstanceID, rid)
		if err != nil {
			return nil, nil, err
		}
		out.Results[rid] = r
		list, err := m.d.Store.RaceCorrections(ctx, rid)
		fix := make([]racing.Correction, len(list))
		for i := range list {
			fix[i] = list[i].Correction
		}
		return r.Session, fix, err
	}
	rounds := make([]racing.Round, len(c.Rounds))
	for i, r := range c.Rounds {
		var err error
		if rounds[i].Race, rounds[i].Corrections, err = get(r.RaceID); err != nil {
			return out, err
		}
		if rounds[i].Qualify, rounds[i].QualifyFix, err = get(r.QualifyID); err != nil {
			return out, err
		}
	}
	out.Drivers, out.Table = racing.Standings(c.Points, c.Drop, c.Teams, rounds)
	return out, nil
}

// SaveChampionship checks and saves a championship.
func (m *Manager) SaveChampionship(ctx context.Context, id string, c store.Championship) (int64, error) {
	if _, _, err := m.raceServer(ctx, id); err != nil {
		return 0, err
	}
	c.InstanceID, c.Name = id, strings.TrimSpace(c.Name)
	bad := func(v int) bool { return v < 0 || v > 1000 }
	switch {
	case c.Name == "" || len(c.Name) > 100:
		return 0, say.Errorf("%w: give the championship a name of up to 100 letters", ErrInvalid)
	case len(c.Points.Positions) == 0 || len(c.Points.Positions) > 100 || slices.ContainsFunc(c.Points.Positions, bad) || bad(c.Points.Pole) || bad(c.Points.Fastest):
		return 0, say.Errorf("%w: points are whole numbers from 0 to 1000, for 1 to 100 places", ErrInvalid)
	case len(c.Rounds) == 0 || len(c.Rounds) > 100:
		return 0, say.Errorf("%w: a championship has 1 to 100 races", ErrInvalid)
	case c.Drop < 0 || c.Drop >= len(c.Rounds):
		return 0, say.Errorf("%w: at least one race has to count", ErrInvalid)
	case len(c.Teams) > 100:
		return 0, say.Errorf("%w: a championship has at most 100 teams", ErrInvalid)
	}
	used := map[string]bool{}
	for i := range c.Teams {
		t := &c.Teams[i]
		if t.Name = strings.TrimSpace(t.Name); t.Name == "" || len(t.Name) > 100 || used["team "+t.Name] {
			return 0, say.Errorf("%w: every team needs a name of its own", ErrInvalid)
		}
		used["team "+t.Name] = true
		if t.Drivers == nil {
			t.Drivers = []string{}
		}
		for _, d := range t.Drivers {
			if d == "" || len(d) > 300 || used[d] {
				return 0, say.Errorf("%w: a driver can only be in one team", ErrInvalid)
			}
			used[d] = true
		}
	}
	races := map[int64]bool{}
	for i := range c.Rounds {
		r := &c.Rounds[i]
		if r.Name = strings.TrimSpace(r.Name); r.Name == "" || len(r.Name) > 100 {
			return 0, say.Errorf("%w: every race needs a name", ErrInvalid)
		}
		if r.RaceID == 0 {
			r.QualifyID = 0
			continue
		}
		if races[r.RaceID] {
			return 0, say.Errorf("%w: the same race is there twice", ErrInvalid)
		}
		races[r.RaceID] = true
		x, err := m.d.Store.Race(ctx, id, r.RaceID)
		if err != nil {
			return 0, err
		}
		if x.Session.Kind != racing.Race {
			return 0, say.Errorf("%w: only races count for a championship", ErrInvalid)
		}
		if r.QualifyID != 0 {
			q, err := m.d.Store.Race(ctx, id, r.QualifyID)
			if err != nil {
				return 0, err
			}
			if q.Session.Kind != racing.Qualify {
				return 0, say.Errorf("%w: the pole comes from a qualifying", ErrInvalid)
			}
		}
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now()
	}
	return m.d.Store.SaveChampionship(ctx, c)
}
