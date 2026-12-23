// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// The live map. BlueMap draws it inside the game server and writes it to
// the server's folder as a small website. The panel shows those files
// itself, so no port is opened and the map also works while the server is
// off. Only where players are comes from the running plugin.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

const (
	// mapRoot is where BlueMap keeps its files, on every server type.
	mapRoot = "bluemap"
	mapSite = mapRoot + "/web"
	// mapPort is only reachable on the server's private network.
	mapPort = 8100
	// The map takes about this much of the size of the world: 173 MB of
	// chunks became a map of 50 MB (BlueMap 5.31, 2026-12-23). Built-up
	// places take more, so this is a bit higher.
	mapShare = 0.4
	// The game's own program with the textures (41 MB) and the map's website
	// (about 16 MB) come on top.
	mapFixed = 60 << 20
)

// MapStatus is the state of a server's live map.
type MapStatus struct {
	store.WorldMap
	Tool ToolStatus
	// Ready means there is something to see.
	Ready bool
	// DiskBytes is what the map takes now, ExpectBytes about what a map
	// of everything explored so far takes.
	DiskBytes, ExpectBytes, FreeBytes int64
}

// MapSettings are the owner's choices.
type MapSettings struct {
	Enabled     bool
	IdleOnly    bool
	ShowPlayers bool
	Hidden      []string
	// Public turns the public link on. Renew makes a new one.
	Public, Renew bool
	// Accept says yes to downloading Minecraft's own textures from Mojang,
	// which its licence only allows people who own the game.
	Accept bool
}

// Map returns a server's live map.
func (m *Manager) Map(ctx context.Context, id string) (MapStatus, error) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return MapStatus{}, err
	}
	var st MapStatus
	if st.WorldMap, err = m.d.Store.WorldMap(ctx, id); err != nil {
		return st, err
	}
	if st.Tool, err = m.toolStatus(ctx, in, toolMap); err != nil {
		return st, err
	}
	if !st.Tool.Supported {
		return st, nil
	}
	if _, err := m.StatFile(ctx, id, mapSite+"/settings.json"); err == nil {
		st.Ready = true
	} else if !errors.Is(err, ErrFileMissing) {
		return st, err
	}
	if st.DiskBytes, err = m.size(ctx, id, mapRoot); err != nil {
		return st, err
	}
	world, err := m.activeWorld(ctx, id, t)
	if err != nil {
		return st, err
	}
	var dirs []string
	for _, d := range Dimensions {
		dirs = append(dirs, regionDirs(world, d)...)
	}
	explored, err := m.size(ctx, id, dirs...)
	if err != nil {
		return st, err
	}
	st.ExpectBytes = mapFixed + int64(float64(explored)*mapShare)
	st.FreeBytes = m.freeDisk(ctx)
	return st, nil
}

// MapReady says whether the map is on and there is something to see.
func (m *Manager) MapReady(ctx context.Context, id string) (on, ready bool, err error) {
	w, err := m.d.Store.WorldMap(ctx, id)
	if err != nil || !w.Enabled {
		return false, false, err
	}
	_, err = m.StatFile(ctx, id, mapSite+"/settings.json")
	if errors.Is(err, ErrFileMissing) {
		return true, false, nil
	}
	return true, err == nil, err
}

// SetMap changes a server's live map. Turning it on installs BlueMap, which
// needs a restart.
func (m *Manager) SetMap(ctx context.Context, id string, s MapSettings, by string) error {
	st, err := m.Map(ctx, id)
	if err != nil {
		return err
	}
	if !st.Tool.Supported {
		return errNoTool(st.Tool)
	}
	for _, h := range s.Hidden {
		if !accountID.MatchString(h) {
			return say.Errorf("%w: that is not a player", ErrInvalid)
		}
	}
	turnOn := s.Enabled && (!st.Enabled || !st.Tool.Installed)
	if turnOn {
		if !s.Accept {
			return say.Errorf("%w: the map needs Minecraft's own textures. Agree to downloading them from Mojang first", ErrInvalid)
		}
		if need := st.ExpectBytes - st.DiskBytes; need > st.FreeBytes {
			return say.Errorf("%w: the map needs about %s, and only %s can be used. Free some space first", ErrInvalid, gb(need), gb(st.FreeBytes))
		}
		if _, err := m.addTool(ctx, id, toolMap, by); err != nil {
			return err
		}
	}
	in, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	if turnOn {
		if err := m.configureMap(ctx, in); err != nil {
			return err
		}
	}
	if !s.Enabled && st.Enabled {
		if err := m.removeTool(ctx, id, toolMap); err != nil {
			return err
		}
	}
	w := store.WorldMap{InstanceID: id, Enabled: s.Enabled, IdleOnly: s.IdleOnly, ShowPlayers: s.ShowPlayers, Hidden: s.Hidden, Token: st.Token}
	switch {
	case !s.Enabled || !s.Public:
		w.Token = ""
	case w.Token == "" || s.Renew:
		w.Token = randomString(24)
	}
	return m.d.Store.SetWorldMap(ctx, w)
}

var accountID = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// removeTool removes a helper plugin the panel installed.
func (m *Manager) removeTool(ctx context.Context, id string, tool Tool) error {
	_, have, err := m.Mods(ctx, id)
	if err != nil {
		return err
	}
	for _, e := range have {
		if e.Source == mods.Modrinth && e.ProjectID == tool.Project {
			if err := m.RemoveMod(ctx, id, e.File); err != nil && !errors.Is(err, ErrModNotFound) {
				return err
			}
		}
	}
	return nil
}

// configureMap writes the settings the panel relies on. BlueMap fills in
// the others itself. Checked with BlueMap 5.31, 2026-12-23.
func (m *Manager) configureMap(ctx context.Context, in store.Instance) error {
	dir := pluginDir(in, "BlueMap", "bluemap")
	for _, f := range []struct {
		name string
		vals map[string]string
	}{
		// One thread at the lowest priority, so that the game goes first.
		{"core.conf", map[string]string{"accept-download": "true", "metrics": "false", "render-thread-count": "1", "render-thread-priority": "1"}},
		// The panel pauses the drawing itself, see syncMap.
		{"plugin.conf", map[string]string{"player-render-limit": "-1", "live-player-markers": "true"}},
		{"webapp.conf", map[string]string{"enabled": "true", "webroot": `"` + mapSite + `"`, "use-cookies": "false"}},
		{"webserver.conf", map[string]string{"enabled": "true", "webroot": `"` + mapSite + `"`, "port": "8100"}},
	} {
		if _, err := m.editKeys(ctx, in.ID, path.Join(dir, f.name), f.vals); err != nil {
			return err
		}
	}
	return nil
}

// DeleteMap removes the drawn map from the disk. It must be off.
func (m *Manager) DeleteMap(ctx context.Context, id string) error {
	w, err := m.d.Store.WorldMap(ctx, id)
	if err != nil {
		return err
	}
	if w.Enabled {
		return say.Errorf("%w: turn the map off first", ErrState)
	}
	if m.isRunning(id) {
		return say.Errorf("%w: stop the server first", ErrState)
	}
	if err := m.DeleteFiles(ctx, id, []string{mapRoot}); err != nil && !errors.Is(err, ErrFileMissing) {
		return err
	}
	return nil
}

// mapState is where BlueMap keeps which maps are frozen.
const mapState = mapRoot + "/pluginState.json"

// mapLoop keeps the drawing paused or going, as it should be.
func (m *Manager) mapLoop(ctx context.Context) {
	t := time.NewTicker(pregenInterval)
	defer t.Stop()
	for {
		ids, err := m.d.Store.DrawnMaps(ctx)
		if err != nil && ctx.Err() == nil {
			m.d.Log.Warn("live maps", "err", err)
		}
		for _, id := range ids {
			if _, err := m.syncMap(ctx, id, false); err != nil && ctx.Err() == nil {
				m.d.Log.Debug("pause the map", "instance", id, "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// syncMap pauses the drawing while the world is made in advance, so that
// the two do not slow each other down, and while somebody plays, when the
// owner wants that.
//
// BlueMap has "bluemap stop" and "player-render-limit" for this, but both
// interrupt the drawing in the middle of a piece. When it was reading the
// world, that piece is taken for broken and stays empty until somebody
// changes something there (BlueMap 5.31: RenderManager.stop,
// WorldRegionUpdateTask.checkTileRenderPreconditions). Freezing a map lets
// the piece be finished first, and unfreezing looks for everything that is
// still missing.
//
// A server that stops interrupts it as well, so doStop pauses it first; the
// next start goes on. asked is how many maps were told something.
func (m *Manager) syncMap(ctx context.Context, id string, stopping bool) (asked int, err error) {
	m.mapping.Lock() // an older decision must not come last
	defer m.mapping.Unlock()
	if !m.isReady(id) {
		return 0, nil
	}
	w, err := m.d.Store.WorldMap(ctx, id)
	if err != nil || !w.Enabled {
		return 0, err
	}
	state, err := m.mapsDrawing(ctx, id)
	if err != nil {
		return 0, err
	}
	l := m.get(id)
	m.mu.Lock()
	stopping = stopping || l.busy != "" // it may be stopping
	m.mu.Unlock()
	p := m.Players(id)
	pause := stopping || m.pregenOn(id) || (w.IdleOnly && p != nil && p.Online > 0)
	var frozen, commands []string
	for _, name := range slices.Sorted(maps.Keys(state)) {
		drawing, ours := state[name], slices.Contains(w.Frozen, name)
		switch {
		case !drawnMap.MatchString(name):
		case pause && drawing:
			frozen = append(frozen, name)
			commands = append(commands, "bluemap freeze "+name)
		case pause && ours:
			frozen = append(frozen, name)
		case !pause && ours && !drawing:
			frozen = append(frozen, name) // until it worked
			commands = append(commands, "bluemap unfreeze "+name)
		}
	}
	// Remember it first: a map must not stay frozen for good.
	if !slices.Equal(frozen, w.Frozen) {
		if err := m.d.Store.SetFrozenMaps(ctx, id, frozen); err != nil {
			return 0, err
		}
	}
	for _, c := range commands {
		if err := m.SendCommand(ctx, id, c); err != nil {
			return asked, err
		}
		asked++
	}
	return asked, nil
}

// mapsDrawing says which maps there are and whether they are drawn.
func (m *Manager) mapsDrawing(ctx context.Context, id string) (map[string]bool, error) {
	out := map[string]bool{}
	b, info, err := m.readFile(ctx, id, mapState)
	if err != nil {
		return nil, err
	}
	if info != nil {
		var state struct {
			Maps map[string]struct {
				Enabled bool `json:"update-enabled"`
			} `json:"maps"`
		}
		err := json.Unmarshal(b, &state)
		for name, s := range state.Maps {
			out[name] = s.Enabled
		}
		return out, err
	}
	// BlueMap writes that file only after a change. Until then it draws all
	// maps, which its website lists.
	b, info, err = m.readFile(ctx, id, mapSite+"/settings.json")
	if err != nil || info == nil {
		return nil, err
	}
	var site struct {
		Maps []string `json:"maps"`
	}
	err = json.Unmarshal(b, &site)
	for _, name := range site.Maps {
		out[name] = true
	}
	return out, err
}

// mapSettle is enough time to finish the piece being drawn.
const mapSettle = 3 * time.Second

// holdMap pauses the drawing before a server stops.
func (m *Manager) holdMap(ctx context.Context, id string) {
	asked, err := m.syncMap(ctx, id, true)
	if err != nil {
		m.d.Log.Debug("pause the map", "instance", id, "err", err)
	}
	if asked > 0 {
		sleepFor(ctx, mapSettle)
	}
}

var drawnMap = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)

// MapFile is a file of the map's website.
type MapFile struct {
	FileInfo
	// Gzip means that the content is compressed.
	Gzip bool
}

// mapFiles are the parts of BlueMap's website the panel shows. Anything
// else in the folder stays private.
var mapFiles = regexp.MustCompile(`^(index\.html|settings\.json|(assets|lang|maps)/[^\x00-\x1f\\]+)$`)

// FindMapFile looks up a file of the map's website.
func (m *Manager) FindMapFile(ctx context.Context, id, name string) (MapFile, error) {
	if !mapFiles.MatchString(name) || slices.ContainsFunc(strings.Split(name, "/"), func(s string) bool { return s == "" || s[0] == '.' }) {
		return MapFile{}, ErrFileMissing
	}
	p := path.Join(mapSite, name)
	f, err := m.StatFile(ctx, id, p)
	if err == nil {
		if f.IsDir {
			return MapFile{}, ErrFileMissing
		}
		return MapFile{FileInfo: f}, nil
	}
	if !errors.Is(err, ErrFileMissing) {
		return MapFile{}, err
	}
	if f, err = m.StatFile(ctx, id, p+".gz"); err != nil || f.IsDir {
		return MapFile{}, ErrFileMissing
	}
	return MapFile{FileInfo: f, Gzip: true}, nil
}

// SendMapFile writes a file FindMapFile found.
func (m *Manager) SendMapFile(ctx context.Context, id string, f MapFile, w io.Writer) error {
	return m.Download(ctx, id, f.Path, w)
}

// livePlayers is BlueMap's list of players. Everything but the account is
// passed on as it is.
type livePlayers struct {
	Players []map[string]json.RawMessage `json:"players"`
}

var mapName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)

// MapPlayers returns where players are on one of the maps, as BlueMap's
// website expects it, without those who are hidden.
func (m *Manager) MapPlayers(ctx context.Context, id, mapID string) ([]byte, error) {
	none := []byte(`{"players":[]}`)
	w, err := m.d.Store.WorldMap(ctx, id)
	if err != nil {
		return nil, err
	}
	if !w.Enabled || !w.ShowPlayers || !mapName.MatchString(mapID) || !m.isReady(id) {
		return none, nil
	}
	key := id + "/" + mapID
	m.mu.Lock()
	c, ok := m.mapLive[key]
	m.mu.Unlock()
	if !ok || time.Since(c.at) > time.Second {
		c = mapLive{at: time.Now()}
		res, err := m.d.Agent.HTTPGet(ctx, connect.NewRequest(&agentv1.HTTPGetRequest{
			InstanceId: id, Port: mapPort, Path: "/maps/" + mapID + "/live/players.json", TimeoutSeconds: 3,
		}))
		if err == nil && res.Msg.GetStatus() == 200 {
			c.body = res.Msg.GetBody()
		}
		m.mu.Lock()
		if len(m.mapLive) > 200 {
			clear(m.mapLive)
		}
		m.mapLive[key] = c
		m.mu.Unlock()
	}
	var list livePlayers
	if len(c.body) == 0 || json.Unmarshal(c.body, &list) != nil {
		return none, nil //nolint:nilerr // the map still works without players
	}
	out := livePlayers{Players: []map[string]json.RawMessage{}}
	for _, p := range list.Players {
		var acct string
		// Someone who cannot be recognised is not shown.
		if json.Unmarshal(p["uuid"], &acct) != nil || acct == "" || slices.Contains(w.Hidden, strings.ToLower(acct)) {
			continue
		}
		out.Players = append(out.Players, p)
	}
	return json.Marshal(out)
}

// mapLive is a short memory of BlueMap's answers, so that many viewers cost
// the server no more than one.
type mapLive struct {
	at   time.Time
	body []byte
}

// MapByToken finds the server a public link belongs to.
func (m *Manager) MapByToken(ctx context.Context, token string) (string, error) {
	w, err := m.d.Store.WorldMapByToken(ctx, token)
	return w.InstanceID, err
}
