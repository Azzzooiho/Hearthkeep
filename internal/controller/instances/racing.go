// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/configfmt/ini"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
)

// Entry is one car on an Assetto Corsa grid ([CAR_n] in entry_list.ini).
type Entry struct {
	Model         string
	Skin          string
	DriverName    string
	Team          string
	GUID          string
	Ballast       int
	Restrictor    int
	SpectatorMode bool
	// Extra keeps other keys (e.g. AssettoServer's AI) as they are.
	Extra map[string]string
}

var (
	contentNameRe = regexp.MustCompile(`^[A-Za-z0-9_\-. ]{1,100}$`)
	guidRe        = regexp.MustCompile(`^[0-9;]{0,200}$`)
	extraKeyRe    = regexp.MustCompile(`^[A-Z0-9_]{1,40}$`)
	knownEntryKey = map[string]bool{"MODEL": true, "SKIN": true, "DRIVERNAME": true, "TEAM": true, "GUID": true, "BALLAST": true, "RESTRICTOR": true, "SPECTATOR_MODE": true}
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

// parseEntries reads the [CAR_n] sections in number order.
func parseEntries(data []byte) []Entry {
	f := ini.Parse(data)
	type numbered struct {
		n int
		e Entry
	}
	var cars []numbered
	for _, sec := range f.Sections() {
		up := strings.ToUpper(sec)
		if !strings.HasPrefix(up, "CAR_") {
			continue
		}
		n, err := strconv.Atoi(up[4:])
		if err != nil {
			continue
		}
		e := Entry{Extra: map[string]string{}}
		for _, kv := range f.Entries(sec) {
			v := strings.TrimSpace(kv.Value)
			switch strings.ToUpper(kv.Key) {
			case "MODEL":
				e.Model = v
			case "SKIN":
				e.Skin = v
			case "DRIVERNAME":
				e.DriverName = v
			case "TEAM":
				e.Team = v
			case "GUID":
				e.GUID = v
			case "BALLAST":
				e.Ballast, _ = strconv.Atoi(v)
			case "RESTRICTOR":
				e.Restrictor, _ = strconv.Atoi(v)
			case "SPECTATOR_MODE":
				e.SpectatorMode = v == "1"
			default:
				e.Extra[strings.ToUpper(kv.Key)] = v
			}
		}
		cars = append(cars, numbered{n, e})
	}
	slices.SortStableFunc(cars, func(a, b numbered) int { return a.n - b.n })
	out := make([]Entry, len(cars))
	for i, c := range cars {
		out[i] = c.e
	}
	return out
}

// renderEntries writes entries as [CAR_0]…[CAR_n], keeping whatever else
// the file holds.
func renderEntries(current []byte, entries []Entry) []byte {
	f := ini.Parse(current)
	for _, sec := range f.Sections() {
		if strings.HasPrefix(strings.ToUpper(sec), "CAR_") {
			f.DeleteSection(sec)
		}
	}
	for i, e := range entries {
		kv := []ini.Entry{{Key: "MODEL", Value: e.Model}, {Key: "SKIN", Value: e.Skin}, {Key: "SPECTATOR_MODE", Value: boolDigit(e.SpectatorMode)},
			{Key: "DRIVERNAME", Value: e.DriverName}, {Key: "TEAM", Value: e.Team}, {Key: "GUID", Value: e.GUID},
			{Key: "BALLAST", Value: strconv.Itoa(e.Ballast)}, {Key: "RESTRICTOR", Value: strconv.Itoa(e.Restrictor)}}
		keys := make([]string, 0, len(e.Extra))
		for k := range e.Extra {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			kv = append(kv, ini.Entry{Key: k, Value: e.Extra[k]})
		}
		f.AppendSection("CAR_"+strconv.Itoa(i), kv)
	}
	return f.Bytes()
}

func boolDigit(b bool) string {
	if b {
		return "1"
	}
	return "0"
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
	return parseEntries(data), nil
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
			if knownEntryKey[strings.ToUpper(k)] || !extraKeyRe.MatchString(k) || strings.ContainsAny(v, "\r\n") {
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
	if err := m.writeFile(ctx, id, el.Path, renderEntries(current, entries)); err != nil {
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

// uiName reads "name" from a ui_car.json or ui_track.json. These files are
// often not strict JSON (tabs and line breaks in strings), so a failed
// parse just means no name.
func (m *Manager) uiName(ctx context.Context, id, p string) string {
	data, _, err := m.readFile(ctx, id, p)
	if err != nil || data == nil {
		return ""
	}
	var v struct {
		Name string `json:"name"`
	}
	clean := strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(strings.TrimPrefix(string(data), "\xef\xbb\xbf"))
	if json.Unmarshal([]byte(clean), &v) != nil {
		return ""
	}
	return strings.TrimSpace(v.Name)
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
