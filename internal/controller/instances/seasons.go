// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// Starting a new season: the old world is packed into one file, and the
// server gets a fresh one. Until the archive was read back and compared,
// nothing of the old world changes. After that its folders are moved aside
// (never deleted) until the panel's database says that the season is over;
// only then are they deleted. The database knows the step, so a power cut
// at any moment ends in one of two ways: everything as before, or a
// finished change.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/nbt"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

const (
	opSeason = "starting a new season"

	// seasonsDir holds the archives. Backups leave it out and a restore
	// keeps it.
	seasonsDir = ".hearthkeep/seasons"
	seasonsOld = seasonsDir + "/old"
	seasonsTmp = seasonsDir + "/tmp"
	// seasonsPlayers holds what players carry until the new world is there.
	seasonsPlayers = seasonsDir + "/players"

	whitelistFile = "whitelist.json"
)

// Steps of a season change.
const (
	SeasonStopping  = "stopping"
	SeasonPacking   = "packing"
	SeasonChecking  = "checking"
	SeasonMoving    = "moving"
	SeasonFinishing = "finishing" // the new season has begun
)

// SeasonCarry is what a new season keeps.
type SeasonCarry struct {
	Plugins, Settings, Gamerules, Whitelist bool
	Inventories, Stats, PluginData          bool
}

// SeasonRequest starts a new season.
type SeasonRequest struct {
	// Name is the finished season's.
	Name  string
	Seed  string
	Carry SeasonCarry
	// Confirm is the server's name, typed.
	Confirm string
}

// SeasonItem is a file or folder that a new season takes away.
type SeasonItem struct {
	Path string
	// Kind is world, plugins, pluginData, whitelist or map.
	Kind  string
	Bytes int64
}

// SeasonPreview says what a change would do.
type SeasonPreview struct {
	World string
	Items []SeasonItem
	// Bytes is the space the archive can need, and FreeBytes what there is.
	Bytes, FreeBytes int64
	// Modpack servers keep their mods: without them they do not start.
	Modpack bool
	// Bridge servers keep their plugins, which let Bedrock players in.
	Bridge bool
}

// ErrSeasonWorld means that there is nothing to end.
var ErrSeasonWorld = say.New("this server has no world yet; start it once first")

// HasSeasons says whether a game's worlds can be ended and started anew.
func HasSeasons(t *templates.Template) bool { return HasStats(t) }

type seasonPlan struct {
	Number     int          `json:"number"`
	Name       string       `json:"name"`
	World      string       `json:"world"`
	Archive    string       `json:"archive"`
	Items      []SeasonItem `json:"items"`
	Carry      SeasonCarry  `json:"carry"`
	WasRunning bool         `json:"wasRunning"`
}

// packed are the paths that go into the archive. The drawn map does not:
// it can be drawn again.
func (p seasonPlan) packed() []string {
	var out []string
	for _, i := range p.Items {
		if i.Kind != "map" {
			out = append(out, i.Path)
		}
	}
	return out
}

// dataNames are what plugins call the files and folders with their data,
// and never what they call their settings.
var (
	dataFolders = []string{"data", "userdata", "playerdata", "players", "claimdata", "claims", "homes", "warps", "graves", "database", "databases", "tasks"}
	dataEndings = []string{".db", ".db-wal", ".db-shm", ".sqlite", ".sqlite3", ".mv.db", ".h2.db"}
	// These keep things that belong to the server, not to a world: who may
	// do what, keys, linked accounts, downloaded heads.
	keepPluginData = []string{"luckperms", "geyser-spigot", "floodgate", "headdb", "bluemap", "spark"}
)

func isPluginData(f FileInfo) bool {
	n := strings.ToLower(f.Name)
	if f.IsDir {
		return slices.Contains(dataFolders, n)
	}
	return slices.ContainsFunc(dataEndings, func(e string) bool { return strings.HasSuffix(n, e) })
}

// seasonItems finds what a new season takes away.
func (m *Manager) seasonItems(ctx context.Context, in store.Instance, t *templates.Template, world string, c SeasonCarry) ([]SeasonItem, error) {
	var out []SeasonItem
	add := func(p, kind string) error {
		ok, err := m.exists(ctx, in.ID, p)
		if err != nil || !ok {
			return err
		}
		n, err := m.size(ctx, in.ID, p)
		out = append(out, SeasonItem{Path: p, Kind: kind, Bytes: n})
		return err
	}
	for _, suffix := range []string{"", sideFolders[0].suffix, sideFolders[1].suffix} {
		if err := add(world+suffix, "world"); err != nil {
			return nil, err
		}
	}
	if err := add(mapRoot, "map"); err != nil {
		return nil, err
	}
	if !c.Whitelist {
		if err := add(whitelistFile, "whitelist"); err != nil {
			return nil, err
		}
	}
	n := slices.IndexFunc(t.Mods, func(x templates.ModTarget) bool { return slices.Contains(x.Flavors, in.Install["flavor"]) })
	if n < 0 {
		return out, nil
	}
	tm := &t.Mods[n]
	if !c.Plugins {
		return out, add(tm.Dir, "plugins")
	}
	if c.PluginData || tm.Dir != "plugins" {
		return out, nil // mods keep their data in the world
	}
	folders, err := m.ListFiles(ctx, in.ID, tm.Dir)
	if err != nil && !errors.Is(err, ErrFileMissing) {
		return nil, err
	}
	for _, f := range folders {
		if !f.IsDir || strings.HasPrefix(f.Name, ".") || slices.Contains(keepPluginData, strings.ToLower(f.Name)) {
			continue
		}
		inside, err := m.ListFiles(ctx, in.ID, f.Path)
		if err != nil {
			return nil, err
		}
		for _, d := range inside {
			if isPluginData(d) {
				if err := add(d.Path, "pluginData"); err != nil {
					return nil, err
				}
			}
		}
	}
	return out, nil
}

func (m *Manager) seasonServer(ctx context.Context, id string) (store.Instance, *templates.Template, string, error) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return in, t, "", err
	}
	if !HasSeasons(t) {
		return in, t, "", say.Errorf("%w: this game has no seasons", ErrInvalid)
	}
	if in.InstallState != store.InstallInstalled {
		return in, t, "", say.Errorf("%w: install the server first", ErrState)
	}
	world, err := m.activeWorld(ctx, id, t)
	return in, t, world, err
}

// PreviewSeason says what starting a new season would take away.
func (m *Manager) PreviewSeason(ctx context.Context, id string, c SeasonCarry) (SeasonPreview, error) {
	in, t, world, err := m.seasonServer(ctx, id)
	if err != nil {
		return SeasonPreview{}, err
	}
	out := SeasonPreview{World: world, FreeBytes: m.freeDisk(ctx), Modpack: in.Install["modpack"] != "", Bridge: m.bridgeOn(in, t)}
	if out.Modpack || out.Bridge {
		c.Plugins = true
	}
	if out.Items, err = m.seasonItems(ctx, in, t, world, c); err != nil {
		return out, err
	}
	for _, i := range out.Items {
		if i.Kind != "map" {
			out.Bytes += i.Bytes
		}
	}
	if len(out.Items) == 0 || out.Items[0].Path != world {
		return out, fmt.Errorf("%w: %w", ErrState, ErrSeasonWorld)
	}
	return out, nil
}

// keptSettings stay as they are even when the settings start over: what is
// installed, the memory, and who may join.
var keptSettings = []string{"memory", "online_mode", "white_list", "enforce_whitelist"}

// seasonSettings are the settings of the new season.
func seasonSettings(t *templates.Template, cur templates.Values, seed string, keep bool) (templates.Values, error) {
	changes := map[string]any{"level_seed": seed}
	if !keep {
		for i := range t.Settings {
			s := &t.Settings[i]
			if s.PerServer || s.Reinstall || slices.Contains(keptSettings, s.Key) {
				continue
			}
			changes[s.Key] = s.Default
		}
	}
	vals, err := t.Apply(cur, changes)
	if err != nil {
		return nil, errors.Join(ErrInvalid, err)
	}
	return vals, nil
}

// StartSeason ends the current season and starts the next one, in the
// background; done receives the result.
func (m *Manager) StartSeason(ctx context.Context, id string, r SeasonRequest) (<-chan error, error) {
	in, t, world, err := m.seasonServer(ctx, id)
	if err != nil {
		return nil, err
	}
	name, err := seasonName(r.Name)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(r.Confirm) != in.Name {
		return nil, say.Errorf("%w: type the server's name exactly to confirm", ErrInvalid)
	}
	pre, err := m.PreviewSeason(ctx, id, r.Carry)
	if err != nil {
		return nil, err
	}
	if !r.Carry.Plugins && pre.Modpack {
		return nil, say.Errorf("%w: a modpack's server needs its mods; keep them", ErrInvalid)
	}
	if !r.Carry.Plugins && pre.Bridge {
		return nil, say.Errorf("%w: Bedrock players join through plugins; keep them, or turn that off first", ErrInvalid)
	}
	view, err := m.Settings(ctx, id)
	if err != nil {
		return nil, err
	}
	if _, err := seasonSettings(t, view.Values, r.Seed, r.Carry.Settings); err != nil {
		return nil, err
	}
	seasons, err := m.d.Store.Seasons(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := m.undoUnfinished(ctx, in); err != nil {
		return nil, err
	}
	l, err := m.claim(id, opSeason)
	if err != nil {
		return nil, err
	}
	if err := m.finishSeason(ctx, id); err != nil { // an earlier one
		m.release(l, "")
		return nil, err
	}
	plan := seasonPlan{
		Number: seasons[0].Number, Name: name, World: world, Carry: r.Carry, WasRunning: m.isRunning(id),
		Archive: fmt.Sprintf("%s/season-%d.zip", seasonsDir, seasons[0].Number),
	}
	if err := m.seasonStep(ctx, id, SeasonStopping, plan); err != nil {
		m.release(l, "")
		return nil, err
	}
	m.cancelRestart(id)
	done := make(chan error, 1)
	go func() {
		ctx := m.bg()
		err := m.runSeason(ctx, in, t, &plan, r.Seed)
		msg := ""
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, errSeasonCut) {
				m.release(l, "")
				done <- err
				return // the panel is stopping; its next start undoes this
			}
			m.d.Log.Warn("new season failed", "instance", id, "err", err)
			msg = "The new season was not started, and the old world is as it was: " + err.Error()
		}
		if ferr := m.finishSeason(ctx, id); ferr != nil {
			if errors.Is(ferr, errSeasonCut) {
				m.release(l, "")
				done <- ferr
				return
			}
			m.d.Log.Error("tidy up after a season change", "instance", id, "err", ferr)
			if err != nil {
				msg = "The new season was not started. Putting the old world back did not work yet and is tried again at the next start: " + ferr.Error()
			}
		}
		if msg != "" {
			m.panel(ctx, id, msg)
		}
		m.release(l, msg)
		if plan.WasRunning {
			if serr := m.startOp(ctx, id, opStarting, true); serr != nil {
				m.panel(ctx, id, "Could not start the server: "+serr.Error())
			} else if msg != "" {
				m.setLastError(id, msg)
			}
		}
		done <- err
	}()
	return done, nil
}

func seasonName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n == 0 || n > 60 || strings.ContainsFunc(s, func(r rune) bool { return r < ' ' }) {
		return "", say.Errorf("%w: give the season a name of up to 60 characters", ErrInvalid)
	}
	return s, nil
}

func (m *Manager) seasonStep(ctx context.Context, id, step string, p seasonPlan) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if m.seasonCut != nil && m.seasonCut(step) {
		return errSeasonCut
	}
	return m.d.Store.PutSeasonChange(ctx, store.SeasonChange{InstanceID: id, Step: step, Plan: b})
}

// errSeasonCut stands for a power cut in tests.
var errSeasonCut = errors.New("power cut")

// cut lets tests stop a change between two actions.
func (m *Manager) cut(where string) error {
	if m.seasonCut != nil && m.seasonCut(where) {
		return errSeasonCut
	}
	return nil
}

func (m *Manager) runSeason(ctx context.Context, in store.Instance, t *templates.Template, p *seasonPlan, seed string) error {
	id := in.ID
	if err := m.d.Store.SetWantRunning(ctx, id, false); err != nil {
		return err
	}
	if m.isRunning(id) {
		if err := m.doStop(ctx, in, t); err != nil {
			return say.Errorf("stop the server: %w", err)
		}
		if !m.waitStopped(ctx, id, 10*time.Second) {
			return say.Errorf("%w: the server did not stop", ErrState)
		}
	}
	if err := m.endSleep(ctx, in); err != nil {
		return err
	}
	if err := m.CountPlayers(ctx, id); err != nil {
		return say.Errorf("save the final leaderboards: %w", err)
	}
	// Nothing may read the old world into the new season.
	m.counting.Lock()
	defer m.counting.Unlock()

	view, err := m.Settings(ctx, id)
	if err != nil {
		return err
	}
	vals, err := seasonSettings(t, view.Values, seed, p.Carry.Settings)
	if err != nil {
		return err
	}
	var rules []store.GameruleChange
	if p.Carry.Gamerules {
		if rules, err = m.changedRules(ctx, id); err != nil {
			return err
		}
	}
	if p.Items, err = m.seasonItems(ctx, in, t, p.World, p.Carry); err != nil {
		return err
	}
	var need int64
	for _, i := range p.Items {
		if i.Kind != "map" {
			need += i.Bytes
		}
	}
	if free := m.freeDisk(ctx); free < need {
		return say.Errorf("%w: the archive can need %s, but only %s are free. Delete something first, such as old backups", ErrState, humanBytes(uint64(need)), humanBytes(uint64(free))) //nolint:gosec // sizes
	}
	if err := m.seasonStep(ctx, id, SeasonPacking, *p); err != nil {
		return err
	}
	m.panel(ctx, id, "Packing the old world into one file…")
	for _, old := range []string{p.Archive, seasonsOld, seasonsTmp, seasonsPlayers} {
		if err := m.removeIfThere(ctx, id, old); err != nil {
			return err
		}
	}
	if err := m.MakeDir(ctx, id, seasonsDir); err != nil {
		return err
	}
	if _, err := m.d.Agent.CreateArchive(ctx, connect.NewRequest(&agentv1.CreateArchiveRequest{InstanceId: id, Paths: p.packed(), Destination: p.Archive, KeepPaths: true})); err != nil {
		return say.Errorf("pack the old world: %w", fileErr(err))
	}
	if err := m.seasonStep(ctx, id, SeasonChecking, *p); err != nil {
		return err
	}
	m.panel(ctx, id, "Checking the file against the old world…")
	if _, err := m.d.Agent.VerifyArchive(ctx, connect.NewRequest(&agentv1.VerifyArchiveRequest{InstanceId: id, Path: p.Archive, Paths: p.packed()})); err != nil {
		return say.Errorf("the archive did not pass the check: %w", fileErr(err))
	}
	f, err := m.StatFile(ctx, id, p.Archive)
	if err != nil {
		return err
	}

	if err := m.seasonStep(ctx, id, SeasonMoving, *p); err != nil {
		return err
	}
	for _, i := range p.Items {
		if err := m.cut("move " + i.Path); err != nil {
			return err
		}
		if err := m.Move(ctx, id, i.Path, path.Join(seasonsOld, i.Path)); err != nil {
			return err
		}
	}
	if err := m.cut("carry"); err != nil {
		return err
	}
	if err := m.carryOver(ctx, in, *p); err != nil {
		return err
	}
	if err := m.cut("end"); err != nil {
		return err
	}
	return m.d.Store.EndSeason(ctx, store.SeasonEnd{
		InstanceID: id, Number: p.Number, Name: p.Name, World: p.World, At: time.Now(), Archive: p.Archive, Size: f.Size,
		Settings: vals, Rules: rules, KeepStats: p.Carry.Stats, Step: SeasonFinishing,
	})
}

// changedRules are the game rules that are not the game's own.
func (m *Manager) changedRules(ctx context.Context, id string) ([]store.GameruleChange, error) {
	cur, err := m.Gamerules(ctx, id)
	if err != nil {
		return nil, err
	}
	var out []store.GameruleChange
	for _, set := range cur.Sets {
		for _, r := range set.Rules {
			if r.Value != r.Default && ruleNameRe.MatchString(r.Name) {
				out = append(out, store.GameruleChange{Dimension: set.Dimension, Rule: r.Name, Value: templates.Format(r.Value)})
			}
		}
	}
	return out, nil
}

// playerDirs are where a world keeps files about players: "data", "stats"
// or "advancements". Minecraft 26.1 moved them.
func playerDirs(world, kind string) (now, before string) {
	if kind == "data" {
		return path.Join(world, "players/data"), path.Join(world, "playerdata")
	}
	return path.Join(world, "players", kind), path.Join(world, kind)
}

func (m *Manager) playerDir(in store.Instance, world, kind string) string {
	now, before := playerDirs(world, kind)
	if minecraft.CompareVersions(in.Install["version"], "26.1") >= 0 {
		return now
	}
	return before
}

// carryOver copies what the new world starts with.
func (m *Manager) carryOver(ctx context.Context, in store.Instance, p seasonPlan) error {
	old := path.Join(seasonsOld, p.World)
	if p.Carry.Stats {
		for _, kind := range []string{"stats", "advancements"} {
			if err := m.copyPlayers(ctx, in.ID, old, kind, m.playerDir(in, p.World, kind)); err != nil {
				return err
			}
		}
	}
	if p.Carry.Inventories {
		if err := m.copyPlayers(ctx, in.ID, old, "data", seasonsPlayers); err != nil {
			return err
		}
	}
	if p.Carry.Plugins {
		packs := path.Join(old, "datapacks")
		if ok, err := m.exists(ctx, in.ID, packs); err != nil {
			return err
		} else if ok {
			return m.copyFolder(ctx, in.ID, packs, path.Join(p.World, "datapacks"))
		}
	}
	return nil
}

func (m *Manager) copyPlayers(ctx context.Context, id, world, kind, to string) error {
	now, before := playerDirs(world, kind)
	for _, from := range []string{now, before} {
		ok, err := m.exists(ctx, id, from)
		if err != nil {
			return err
		}
		if ok {
			return m.copyFolder(ctx, id, from, to)
		}
	}
	return nil
}

// copyFolder copies a folder's content through an archive.
func (m *Manager) copyFolder(ctx context.Context, id, from, to string) error {
	tmp := path.Join(seasonsTmp, "copy.zip")
	unpacked := path.Join(seasonsTmp, "copy")
	if err := m.removeIfThere(ctx, id, seasonsTmp); err != nil {
		return err
	}
	if err := m.MakeDir(ctx, id, unpacked); err != nil {
		return err
	}
	if _, _, err := m.Compress(ctx, id, []string{from}, tmp); err != nil {
		return err
	}
	if _, _, err := m.Extract(ctx, id, tmp, unpacked); err != nil {
		return err
	}
	src := path.Join(unpacked, path.Base(from))
	if ok, err := m.exists(ctx, id, src); err != nil || !ok {
		return err // it was empty
	}
	return m.Move(ctx, id, src, to)
}

// SeasonStep returns the step a running change is at, or "".
func (m *Manager) SeasonStep(ctx context.Context, id string) (string, error) {
	c, err := m.d.Store.SeasonChange(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	return c.Step, err
}

// resumeSeason ends a change that the panel was stopped in.
func (m *Manager) resumeSeason(ctx context.Context, id string) error {
	if step, err := m.SeasonStep(ctx, id); err != nil || step == "" {
		return err
	}
	l, err := m.claim(id, opSeason)
	if err != nil {
		return err
	}
	defer m.release(l, "")
	return m.finishSeason(ctx, id)
}

// resumeSeasons runs at start-up. Whatever it cannot do is tried again
// before the server starts.
func (m *Manager) resumeSeasons(ctx context.Context) {
	list, err := m.d.Store.Instances(ctx)
	if err != nil {
		m.d.Log.Error("list instances", "err", err)
		return
	}
	for _, in := range list {
		if err := m.resumeSeason(ctx, in.ID); err != nil {
			m.d.Log.Warn("finish an interrupted season change", "instance", in.ID, "err", err)
		}
	}
}

// finishSeason brings a change to its end: undone while the season was
// still running, tidied up after it ended. It can be run again and again.
func (m *Manager) finishSeason(ctx context.Context, id string) error {
	c, err := m.d.Store.SeasonChange(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var p seasonPlan
	if err := json.Unmarshal(c.Plan, &p); err != nil {
		return err
	}
	if c.Step == SeasonFinishing {
		return m.tidySeason(ctx, id, p)
	}
	for _, i := range p.Items {
		aside := path.Join(seasonsOld, i.Path)
		moved, err := m.exists(ctx, id, aside)
		if err != nil {
			return err
		}
		if !moved {
			continue
		}
		if err := m.cut("undo " + i.Path); err != nil {
			return err
		}
		if err := m.removeIfThere(ctx, id, i.Path); err != nil { // what the new season prepared
			return err
		}
		if err := m.Move(ctx, id, aside, i.Path); err != nil {
			return err
		}
	}
	rest := []string{seasonsOld, seasonsTmp, seasonsPlayers}
	if c.Step != SeasonStopping {
		rest = append(rest, p.Archive)
	}
	for _, f := range rest {
		if err := m.removeIfThere(ctx, id, f); err != nil {
			return err
		}
	}
	if err := m.d.Store.SetWantRunning(ctx, id, p.WasRunning); err != nil {
		return err
	}
	return m.d.Store.DropSeasonChange(ctx, id)
}

func (m *Manager) tidySeason(ctx context.Context, id string, p seasonPlan) error {
	if err := m.cut("tidy"); err != nil {
		return err
	}
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return err
	}
	sec, err := m.ensureSecrets(ctx, &in, t)
	if err != nil {
		return err
	}
	if err := m.writeConfig(ctx, in, t, t.WithDefaults(in.Settings), sec, true); err != nil {
		return err
	}
	for _, f := range []string{seasonsOld, seasonsTmp} {
		if err := m.removeIfThere(ctx, id, f); err != nil {
			return err
		}
	}
	if err := m.d.Store.SetWantRunning(ctx, id, p.WasRunning); err != nil {
		return err
	}
	m.panel(ctx, id, fmt.Sprintf("%s is over. Its world is kept as one file under Seasons, and the next start makes a new world.", p.Name))
	return m.d.Store.DropSeasonChange(ctx, id)
}

// handBack gives players their things once a new season's world is there.
// Their files hold places in the old world, so they start at the spawn.
func (m *Manager) handBack(ctx context.Context, id string) {
	files, err := m.ListFiles(ctx, id, seasonsPlayers)
	if err != nil || len(files) == 0 {
		return
	}
	in, t, world, err := m.seasonServer(ctx, id)
	if err != nil {
		return
	}
	fail := func(err error) {
		m.d.Log.Warn("hand back players' things", "instance", id, "err", err)
		m.panel(ctx, id, "Players could not get their things from last season yet. The panel tries again at the next start: "+err.Error())
	}
	for try := 0; ; try++ { // RCON opens a moment after the game is ready
		if _, err = m.rcon(ctx, in, t, "save-all flush"); err == nil || try == 4 || !m.isReady(id) || !sleepFor(ctx, 2*time.Second) {
			break
		}
	}
	if err != nil {
		fail(err)
		return
	}
	level, _, err := m.readFile(ctx, id, path.Join(world, "level.dat"))
	if err != nil {
		fail(err)
		return
	}
	spawn, ok := nbt.Spawn(level)
	if !ok {
		fail(errors.New("the new world has no spawn"))
		return
	}
	// The game saves players when they leave, so nobody may be there.
	_, _ = m.rcon(ctx, in, t, "kick @a Your things from last season are being put back. Join again in a moment!")
	l := m.get(id)
	m.mu.Lock()
	started := time.Unix(l.rt.GetStartedAtUnix(), 0)
	m.mu.Unlock()
	dir, n := m.playerDir(in, world, "data"), 0
	for _, f := range files {
		if f.IsDir || path.Ext(f.Name) != ".dat" {
			continue
		}
		to := path.Join(dir, f.Name)
		if have, err := m.StatFile(ctx, id, to); err == nil && have.ModTime.Before(started) {
			continue // played here since; do not take that away
		}
		b, err := m.readUpTo(ctx, id, f.Path, 32<<20)
		if err != nil {
			fail(err)
			return
		}
		b, err = nbt.MovePlayer(b, &spawn)
		if err != nil {
			m.d.Log.Warn("a player's file cannot be read", "instance", id, "file", f.Name, "err", err)
			continue
		}
		if err := m.writeFile(ctx, id, to, b); err != nil {
			fail(fileErr(err))
			return
		}
		n++
	}
	if err := m.removeIfThere(ctx, id, seasonsPlayers); err != nil {
		fail(err)
		return
	}
	m.panel(ctx, id, fmt.Sprintf("Players have their things from last season: %d.", n))
}

// RenameSeason changes a season's name.
func (m *Manager) RenameSeason(ctx context.Context, id string, number int, name string) error {
	name, err := seasonName(name)
	if err != nil {
		return err
	}
	return m.d.Store.RenameSeason(ctx, id, number, name)
}

func (m *Manager) seasonArchive(ctx context.Context, id string, number int) (store.Season, error) {
	all, err := m.d.Store.Seasons(ctx, id)
	if err != nil {
		return store.Season{}, err
	}
	i := slices.IndexFunc(all, func(s store.Season) bool { return s.Number == number && s.Archive != "" })
	if i < 0 {
		return store.Season{}, ErrFileMissing
	}
	return all[i], nil
}

// OpenSeasonArchive finds a finished season's world. fetch writes it.
func (m *Manager) OpenSeasonArchive(ctx context.Context, id string, number int) (s store.Season, size int64, fetch func(context.Context, io.Writer) error, err error) {
	if s, err = m.seasonArchive(ctx, id, number); err != nil {
		return s, 0, nil, err
	}
	f, err := m.StatFile(ctx, id, s.Archive)
	if err != nil {
		return s, 0, nil, err
	}
	return s, f.Size, func(ctx context.Context, w io.Writer) error { return m.Download(ctx, id, s.Archive, w) }, nil
}

// DeleteSeasonArchive deletes a finished season's world. The season stays.
func (m *Manager) DeleteSeasonArchive(ctx context.Context, id string, number int) error {
	s, err := m.seasonArchive(ctx, id, number)
	if err != nil {
		return err
	}
	if err := m.removeIfThere(ctx, id, s.Archive); err != nil {
		return err
	}
	return m.d.Store.DropSeasonArchive(ctx, id, number)
}
