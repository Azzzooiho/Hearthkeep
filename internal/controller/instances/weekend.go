// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"bytes"
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/configfmt/textenc"
	"github.com/azzzooiho/hearthkeep/internal/controller/racing"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// WeekendView is what the weekend builder starts from.
type WeekendView struct {
	Game   string
	Now    racing.Weekend // what the server is set to
	Facts  racing.Facts
	Fields []racing.Field
	// Running: the new weekend needs a restart.
	Running bool
}

func (m *Manager) raceServer(ctx context.Context, id string) (store.Instance, *templates.Template, error) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return in, t, err
	}
	if t.Racing == "" {
		return in, t, say.Errorf("%w: this is not a race server", ErrInvalid)
	}
	return in, t, nil
}

// weekendFiles reads the files a weekend is made of.
func (m *Manager) weekendFiles(ctx context.Context, id, game string) (map[string][]byte, error) {
	out := map[string][]byte{}
	for _, name := range racing.Files(game) {
		data, _, err := m.readFile(ctx, id, name)
		if err != nil {
			return nil, fileErr(err)
		}
		out[name] = data
	}
	return out, nil
}

func (m *Manager) weekendFacts(ctx context.Context, in store.Instance, t *templates.Template, files map[string][]byte) (racing.Facts, error) {
	var f racing.Facts
	if t.Racing == racing.ACC {
		view, err := m.Settings(ctx, in.ID)
		if err != nil {
			return f, err
		}
		f.Public, _ = view.Values["register_to_lobby"].(bool)
		f.Connections, _ = strconv.Atoi(templates.Format(view.Values["max_connections"]))
		f.Tracks, f.Cars = racing.ACCContent(f.Public)
		return f, nil
	}
	c, err := m.Content(ctx, in.ID)
	if err != nil {
		return f, err
	}
	for _, t := range c.Tracks {
		x := racing.TrackFact{ID: t.ID, Name: t.Name}
		for _, l := range t.Layouts {
			x.Layouts = append(x.Layouts, racing.LayoutFact{ID: l, Name: t.LayoutNames[l], Pits: t.Pits[l]})
		}
		f.Tracks = append(f.Tracks, x)
	}
	for _, c := range c.Cars {
		f.Cars = append(f.Cars, racing.CarFact{ID: c.ID, Name: c.Name, Skins: c.Skins})
	}
	f.Weathers = racing.CountWeathers(files[racing.Files(t.Racing)[0]])
	return f, nil
}

// Weekend returns what the builder needs to know about a server.
func (m *Manager) Weekend(ctx context.Context, id string) (WeekendView, error) {
	in, t, err := m.raceServer(ctx, id)
	if err != nil {
		return WeekendView{}, err
	}
	v := WeekendView{Game: t.Racing, Fields: racing.Fields(t.Racing), Running: m.isRunning(id)}
	files, err := m.weekendFiles(ctx, id, t.Racing)
	if err != nil {
		return v, err
	}
	if v.Now, err = racing.Read(t.Racing, files); err != nil {
		return v, err
	}
	v.Facts, err = m.weekendFacts(ctx, in, t, files)
	return v, err
}

// WeekendFile is a file as it would become.
type WeekendFile struct {
	Path    string
	Text    string
	Changed bool
}

// CheckWeekend looks for problems and shows the files a weekend makes.
func (m *Manager) CheckWeekend(ctx context.Context, id string, w racing.Weekend) ([]racing.Issue, []WeekendFile, error) {
	in, t, err := m.raceServer(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	files, err := m.weekendFiles(ctx, id, t.Racing)
	if err != nil {
		return nil, nil, err
	}
	facts, err := m.weekendFacts(ctx, in, t, files)
	if err != nil {
		return nil, nil, err
	}
	issues := racing.Check(t.Racing, w, facts)
	if blocked(issues) {
		return issues, []WeekendFile{}, nil
	}
	made, err := racing.Write(t.Racing, files, w)
	if err != nil {
		return nil, nil, err
	}
	out := []WeekendFile{}
	for _, name := range racing.Files(t.Racing) {
		data, ok := made[name]
		if !ok {
			continue
		}
		_, text, err := textenc.Detect(data)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, WeekendFile{Path: name, Text: hidePasswords(string(text)), Changed: !bytes.Equal(data, files[name])})
	}
	return issues, out, nil
}

func blocked(issues []racing.Issue) bool {
	return slices.ContainsFunc(issues, func(i racing.Issue) bool { return i.Blocks })
}

// passwordLine is a password in one of the games' files. The people who
// plan races are not always the ones who may know it.
var passwordLine = regexp.MustCompile(`(?im)^(\s*"?[a-z_]*password"?\s*[=:]\s*)("(?:[^"\\]|\\.)+"|[^"\s][^\r\n]*)`)

func hidePasswords(text string) string {
	return passwordLine.ReplaceAllStringFunc(text, func(l string) string {
		g := passwordLine.FindStringSubmatch(l)
		if strings.HasPrefix(g[2], `"`) {
			return g[1] + `"••••••"`
		}
		return g[1] + "••••••"
	})
}

// ApplyWeekend sets a server to a weekend. A running server needs restart,
// because the games read their files when they start; with it the server is
// stopped, changed and started again, in the background.
func (m *Manager) ApplyWeekend(ctx context.Context, id string, w racing.Weekend, restart bool) error {
	in, t, err := m.raceServer(ctx, id)
	if err != nil {
		return err
	}
	if in.InstallState != store.InstallInstalled {
		return say.Errorf("%w: install the server first", ErrState)
	}
	files, err := m.weekendFiles(ctx, id, t.Racing)
	if err != nil {
		return err
	}
	facts, err := m.weekendFacts(ctx, in, t, files)
	if err != nil {
		return err
	}
	if blocked(racing.Check(t.Racing, w, facts)) {
		return say.Errorf("%w: this weekend still has problems; look at them in the last step", ErrInvalid)
	}
	if m.isRunning(id) {
		if !restart {
			return say.Errorf("%w: the server is running, and a new weekend ends the session that is being driven", ErrState)
		}
		return m.restart(editing(ctx, store.VersionForm), id, false, func(ctx context.Context) error {
			if err := m.writeWeekend(editing(ctx, store.VersionForm), id, t.Racing, w); err != nil {
				return say.Errorf("the new race weekend could not be written, so the server keeps the old one: %w", err)
			}
			return nil
		})
	}
	l, err := m.claim(id, opConfiguring)
	if err != nil {
		return err
	}
	defer m.release(l, "")
	return m.writeWeekend(editing(ctx, store.VersionForm), id, t.Racing, w)
}

// writeWeekend writes all files, or puts back the ones it wrote.
func (m *Manager) writeWeekend(ctx context.Context, id, game string, w racing.Weekend) error {
	files, err := m.weekendFiles(ctx, id, game)
	if err != nil {
		return err
	}
	made, err := racing.Write(game, files, w)
	if err != nil {
		return err
	}
	var done []string
	for _, name := range racing.Files(game) {
		data, ok := made[name]
		if !ok || bytes.Equal(data, files[name]) {
			continue
		}
		m.noticeOutside(ctx, id, name, files[name], true)
		if err := m.writeFile(ctx, id, name, data); err != nil {
			for _, d := range done {
				if files[d] == nil {
					_ = m.DeleteFiles(ctx, id, []string{d})
				} else {
					_ = m.writeFile(ctx, id, d, files[d])
				}
			}
			return fileErr(err)
		}
		done = append(done, name)
	}
	for _, name := range done {
		m.recordEdit(ctx, id, name, made[name])
	}
	// The panel keeps its own copy of the settings; the files are right.
	view, err := m.Settings(ctx, id)
	if err != nil {
		return err
	}
	return m.d.Store.SetSettings(ctx, id, view.Values)
}

// SaveWeekend keeps a weekend, or a preset, for later.
func (m *Manager) SaveWeekend(ctx context.Context, id, name string, preset bool, w racing.Weekend) error {
	_, t, err := m.raceServer(ctx, id)
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\r\n") {
		return say.Errorf("%w: give it a name of up to 100 letters", ErrInvalid)
	}
	have, err := m.d.Store.SavedWeekends(ctx, id)
	if err != nil {
		return err
	}
	if len(have) >= 200 {
		return say.Errorf("%w: there are already 200 saved weekends; delete some first", ErrInvalid)
	}
	if preset {
		// Only how the weekend goes; not where, in what and with whom.
		vals := map[string]string{}
		for _, f := range racing.Fields(t.Racing) {
			if v, ok := w.Values[f.Key]; ok && (f.Step == racing.StepSessions || f.Step == racing.StepWeather || f.Step == racing.StepRules) {
				vals[f.Key] = v
			}
		}
		w = racing.Weekend{Cars: []string{}, Grid: []racing.Entry{}, Values: vals}
	}
	return m.d.Store.SaveWeekend(ctx, store.SavedWeekend{InstanceID: id, Name: name, Preset: preset, Plan: w, UpdatedAt: time.Now()})
}
