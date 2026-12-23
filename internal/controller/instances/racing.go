// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/configfmt/ini"
	"github.com/azzzooiho/hearthkeep/internal/controller/racing"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
)

// Entry is one car on a grid.
type Entry = racing.Entry

var (
	contentNameRe = regexp.MustCompile(`^[A-Za-z0-9_\-. ]{1,100}$`)
	guidRe        = regexp.MustCompile(`^[0-9;]{0,200}$`)
	extraKeyRe    = regexp.MustCompile(`^[A-Z0-9_]{1,40}$`)
)

func entryListOf(t *templates.Template) (*templates.EntryList, error) {
	if t.EntryList == nil {
		return nil, say.Errorf("%w: this game has no entry list", ErrInvalid)
	}
	return t.EntryList, nil
}

func (m *Manager) racingTemplate(ctx context.Context, id string) (*templates.Template, error) {
	in, err := m.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return m.Template(in)
}

// EntryList reads the grid.
func (m *Manager) EntryList(ctx context.Context, id string) ([]Entry, error) {
	t, err := m.racingTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	el, err := entryListOf(t)
	if err != nil {
		return nil, err
	}
	data, _, err := m.readFile(ctx, id, el.Path)
	if err != nil {
		return nil, fileErr(err)
	}
	return racing.ParseEntries(data), nil
}

// SetEntryList replaces the grid and updates the server config's car list
// and player limit. The server reads it at its next start.
func (m *Manager) SetEntryList(ctx context.Context, id string, entries []Entry) error {
	t, err := m.racingTemplate(ctx, id)
	if err != nil {
		return err
	}
	el, err := entryListOf(t)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return say.Errorf("%w: the grid needs at least one car", ErrInvalid)
	}
	var models []string
	for i, e := range entries {
		if !contentNameRe.MatchString(e.Model) || (e.Skin != "" && !contentNameRe.MatchString(e.Skin)) {
			return say.Errorf("%w: car %d: model and skin are folder names", ErrInvalid, i+1)
		}
		if !guidRe.MatchString(e.GUID) {
			return say.Errorf("%w: car %d: GUID is a Steam ID (digits)", ErrInvalid, i+1)
		}
		for _, s := range []string{e.DriverName, e.Team} {
			if len(s) > 100 || strings.ContainsAny(s, "\r\n[]=") {
				return say.Errorf("%w: car %d: names cannot contain line breaks, brackets or =", ErrInvalid, i+1)
			}
		}
		if e.Ballast < 0 || e.Ballast > 1000 || e.Restrictor < 0 || e.Restrictor > 100 {
			return say.Errorf("%w: car %d: ballast is 0-1000 kg and restrictor 0-100%%", ErrInvalid, i+1)
		}
		for k, v := range e.Extra {
			if racing.KnownEntryKey(k) || !extraKeyRe.MatchString(k) || strings.ContainsAny(v, "\r\n") {
				return say.Errorf("%w: car %d: bad extra key %q", ErrInvalid, i+1, k)
			}
		}
		if !slices.Contains(models, e.Model) {
			models = append(models, e.Model)
		}
	}
	current, _, err := m.readFile(ctx, id, el.Path)
	if err != nil {
		return fileErr(err)
	}
	if err := m.writeFile(ctx, id, el.Path, racing.RenderEntries(current, entries)); err != nil {
		return fileErr(err)
	}
	if el.ServerConfig == "" {
		return nil
	}
	data, _, err := m.readFile(ctx, id, el.ServerConfig)
	if err != nil {
		return fileErr(err)
	}
	f := ini.Parse(data)
	if el.CarsKey != "" {
		f.Set(el.CarsKey, strings.Join(models, ";"))
	}
	if el.MaxClientsKey != "" {
		f.Set(el.MaxClientsKey, strconv.Itoa(len(entries)))
	}
	if err := m.writeFile(ctx, id, el.ServerConfig, f.Bytes()); err != nil {
		return fileErr(err)
	}
	return nil
}

// Car is a car folder in the content folder.
type Car struct {
	ID    string
	Name  string
	Skins []string
}

// Track is a track folder and its layouts ("" when it has a single one).
type Track struct {
	ID      string
	Name    string
	Layouts []string
	// Pits is the number of pit boxes by layout, 0 when it is not known.
	Pits map[string]int
	// LayoutNames are the layouts' own names, where they have one.
	LayoutNames map[string]string
}

// ContentList is the cars and tracks uploaded to a server.
type ContentList struct {
	Cars   []Car
	Tracks []Track
}

func contentOf(t *templates.Template) (*templates.Content, error) {
	if t.Content == nil {
		return nil, say.Errorf("%w: this game has no content folder", ErrInvalid)
	}
	return t.Content, nil
}

// uiInfo is what a ui_car.json or ui_track.json says.
type uiInfo struct {
	Name string `json:"name"`
	// Pitboxes is a text or a number, sometimes with words around it.
	Pitboxes any `json:"pitboxes"`
}

var firstNumber = regexp.MustCompile(`[0-9]{1,3}`)

func (u uiInfo) pits() int {
	n, _ := strconv.Atoi(firstNumber.FindString(fmt.Sprint(u.Pitboxes)))
	return n
}

// uiFile reads such a file. They are often not strict JSON (tabs and line
// breaks in strings), so a failed parse just means that nothing is known.
func (m *Manager) uiFile(ctx context.Context, id, p string) uiInfo {
	var v uiInfo
	data, _, err := m.readFile(ctx, id, p)
	if err != nil || data == nil {
		return v
	}
	clean := strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(strings.TrimPrefix(string(data), "\xef\xbb\xbf"))
	if json.Unmarshal([]byte(clean), &v) != nil {
		return uiInfo{}
	}
	return v
}

func (m *Manager) uiName(ctx context.Context, id, p string) string {
	return strings.TrimSpace(m.uiFile(ctx, id, p).Name)
}

// Content lists the cars and tracks.
func (m *Manager) Content(ctx context.Context, id string) (ContentList, error) {
	t, err := m.racingTemplate(ctx, id)
	if err != nil {
		return ContentList{}, err
	}
	c, err := contentOf(t)
	if err != nil {
		return ContentList{}, err
	}
	out := ContentList{Cars: []Car{}, Tracks: []Track{}}
	cars, err := m.ListFiles(ctx, id, path.Join(c.Dir, "cars"))
	if err != nil && !isMissing(err) {
		return out, err
	}
	for _, e := range cars {
		if !e.IsDir {
			continue
		}
		dir := path.Join(c.Dir, "cars", e.Name)
		car := Car{ID: e.Name, Name: m.uiName(ctx, id, path.Join(dir, "ui", "ui_car.json")), Skins: []string{}}
		skins, err := m.ListFiles(ctx, id, path.Join(dir, "skins"))
		if err == nil {
			for _, s := range skins {
				if s.IsDir {
					car.Skins = append(car.Skins, s.Name)
				}
			}
		}
		out.Cars = append(out.Cars, car)
	}
	tracks, err := m.ListFiles(ctx, id, path.Join(c.Dir, "tracks"))
	if err != nil && !isMissing(err) {
		return out, err
	}
	for _, e := range tracks {
		if !e.IsDir {
			continue
		}
		dir := path.Join(c.Dir, "tracks", e.Name)
		tr := Track{ID: e.Name, Name: m.uiName(ctx, id, path.Join(dir, "ui", "ui_track.json")), Layouts: []string{}}
		subs, err := m.ListFiles(ctx, id, dir)
		if err != nil {
			continue
		}
		single := false
		for _, s := range subs {
			switch {
			case !s.IsDir:
			case s.Name == "data":
				single = true
			case s.Name == "ui" || s.Name == "skins" || s.Name == "extension" || s.Name == "ai" || s.Name == "texture":
			default:
				// A layout folder has its own data folder.
				if inner, err := m.ListFiles(ctx, id, path.Join(dir, s.Name)); err == nil &&
					slices.ContainsFunc(inner, func(f FileInfo) bool { return f.IsDir && f.Name == "data" }) {
					tr.Layouts = append(tr.Layouts, s.Name)
				}
			}
		}
		if single || len(tr.Layouts) == 0 {
			tr.Layouts = append([]string{""}, tr.Layouts...)
		}
		tr.Pits, tr.LayoutNames = map[string]int{}, map[string]string{}
		for _, l := range tr.Layouts {
			ui := m.uiFile(ctx, id, path.Join(dir, "ui", l, "ui_track.json"))
			tr.Pits[l] = ui.pits()
			if l != "" {
				tr.LayoutNames[l] = strings.TrimSpace(ui.Name)
			}
		}
		if tr.Name == "" && len(tr.Layouts) > 0 && tr.Layouts[0] != "" {
			tr.Name = m.uiName(ctx, id, path.Join(dir, "ui", tr.Layouts[0], "ui_track.json"))
		}
		out.Tracks = append(out.Tracks, tr)
	}
	return out, nil
}

// InstallContent unpacks an uploaded archive of cars and tracks into the
// content folder. The archive may hold content/, cars/ and tracks/ folders,
// or car and track folders directly (told apart by their files). The
// uploaded file is removed afterwards. It returns what was added.
func (m *Manager) InstallContent(ctx context.Context, id, upload string) (cars, tracks []string, err error) {
	t, err := m.racingTemplate(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	c, err := contentOf(t)
	if err != nil {
		return nil, nil, err
	}
	staging := ".hearthkeep/content-" + newID()
	defer func() { _ = m.DeleteFiles(context.WithoutCancel(ctx), id, []string{staging, upload}) }()
	if _, _, err := m.Extract(ctx, id, upload, staging); err != nil {
		return nil, nil, err
	}
	var place func(dir string, depth int) error
	move := func(src, kind string) error {
		name := path.Base(src)
		if !contentNameRe.MatchString(name) {
			return say.Errorf("%w: %q is not a usable folder name", ErrInvalid, name)
		}
		dest := path.Join(c.Dir, kind, name)
		if err := m.DeleteFiles(ctx, id, []string{dest}); err != nil && !isMissing(err) {
			return err
		}
		if err := m.MakeDir(ctx, id, path.Join(c.Dir, kind)); err != nil {
			return err
		}
		if err := m.Move(ctx, id, src, dest); err != nil {
			return err
		}
		if kind == "cars" {
			cars = append(cars, name)
		} else {
			tracks = append(tracks, name)
		}
		return nil
	}
	place = func(dir string, depth int) error {
		if depth > 3 {
			return nil
		}
		entries, err := m.ListFiles(ctx, id, dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if !e.IsDir {
				continue
			}
			p := path.Join(dir, e.Name)
			switch strings.ToLower(e.Name) {
			case "cars", "tracks":
				kids, err := m.ListFiles(ctx, id, p)
				if err != nil {
					return err
				}
				for _, k := range kids {
					if k.IsDir {
						if err := move(path.Join(p, k.Name), strings.ToLower(e.Name)); err != nil {
							return err
						}
					}
				}
				continue
			}
			switch kind, err := m.contentKind(ctx, id, p); {
			case err != nil:
				return err
			case kind != "":
				if err := move(p, kind); err != nil {
					return err
				}
			default:
				if err := place(p, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := place(staging, 0); err != nil {
		return cars, tracks, err
	}
	if len(cars)+len(tracks) == 0 {
		return nil, nil, say.Errorf("%w: no car or track found; upload a zip with car or track folders", ErrInvalid)
	}
	return cars, tracks, nil
}

// contentKind says whether a folder is a car, a track, or neither.
func (m *Manager) contentKind(ctx context.Context, id, dir string) (string, error) {
	entries, err := m.ListFiles(ctx, id, dir)
	if err != nil {
		return "", err
	}
	has := func(name string, isDir bool) bool {
		return slices.ContainsFunc(entries, func(f FileInfo) bool { return f.IsDir == isDir && strings.EqualFold(f.Name, name) })
	}
	switch {
	case has("data.acd", false), has("skins", true):
		return "cars", nil
	case has("models.ini", false), has("ai", true):
		return "tracks", nil
	case has("ui", true):
		if f, _, _ := m.readFile(ctx, id, path.Join(dir, "ui", "ui_car.json")); f != nil {
			return "cars", nil
		}
		return "tracks", nil
	case has("data", true):
		if f, _, _ := m.readFile(ctx, id, path.Join(dir, "data", "surfaces.ini")); f != nil {
			return "tracks", nil
		}
	}
	return "", nil
}
