// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
)

// A version change keeps everything it replaces in this folder of the
// server until the new version is installed, with a journal of what it
// moved. If a step fails, or the panel stops half way, the journal says how
// to put things back.
const (
	changeDir     = ".hearthkeep/update"
	changeJournal = changeDir + "/journal.json"
	changeNew     = changeDir + "/new"
	changeOld     = changeDir + "/old"
)

type versionChange struct {
	check *VersionCheck
	by    string
}

// fileMove is one rename of a version change.
type fileMove struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Aside moves put away a file that something else may have replaced
	// since, so undoing them deletes what is there now.
	Aside bool `json:"aside,omitempty"`
}

type journal struct {
	Flavor  string     `json:"flavor"`
	Version string     `json:"version"`
	Moves   []fileMove `json:"moves"`
	// Modpack is set when a modpack's files change instead, with the
	// settings that go with it.
	Modpack  string         `json:"modpack,omitempty"`
	Settings map[string]any `json:"settings,omitempty"`
}

// done says whether the change was finished before the panel stopped.
func (j journal) done(in store.Instance) bool {
	if j.Modpack != "" {
		return j.Modpack == in.Install[installKeyModpack]
	}
	return j.Flavor == in.Install["flavor"] && j.Version == in.Install["version"]
}

// runVersionChange downloads the new plugins, swaps them in, installs the
// new server and saves the settings. On failure it undoes the swap.
func (m *Manager) runVersionChange(ctx context.Context, in store.Instance, t *templates.Template, ch *versionChange) error {
	c := ch.check
	m.panel(ctx, in.ID, c.describe())
	modsMu.Lock()
	moves, mf, err := m.stageMods(ctx, in.ID, ch)
	if err == nil && mf != nil {
		moves = append([]fileMove{{From: path.Join(c.dir, modManifest), To: path.Join(changeOld, "manifest.json"), Aside: true}}, moves...)
	}
	if err == nil {
		// The old server files too: the new version overwrites them.
		for _, f := range minecraft.LaunchFiles {
			if ok, _ := m.exists(ctx, in.ID, f); ok {
				moves = append(moves, fileMove{From: f, To: path.Join(changeOld, "server", f), Aside: true})
			}
		}
		err = m.applyMoves(ctx, in.ID, c, moves)
	}
	if err == nil && mf != nil {
		err = m.writeManifest(ctx, in.ID, c.dir, *mf)
	}
	modsMu.Unlock()
	if err == nil {
		in.Settings = c.vals
		err = m.runInstall(ctx, in, t, nil)
	}
	ctx = context.WithoutCancel(ctx)
	if err != nil {
		if uerr := m.undoChange(ctx, in.ID); uerr != nil {
			return say.Errorf("%w. Putting the old files back failed too (%w); restore the backup made before the change", err, uerr)
		}
		m.panel(ctx, in.ID, "Put the old version and its files back.")
		return err
	}
	if err := m.d.Store.SetSettings(ctx, in.ID, c.vals); err != nil {
		return say.Errorf("save the settings: %w", err)
	}
	if err := m.dropChange(ctx, in.ID); err != nil {
		m.d.Log.Warn("remove the version change's old files", "instance", in.ID, "err", err)
	}
	return nil
}

// stageMods downloads what the change needs and plans the swap. It returns
// the manifest to write afterwards, or nil when no mods change.
func (m *Manager) stageMods(ctx context.Context, id string, ch *versionChange) ([]fileMove, *modList, error) {
	c := ch.check
	if err := m.dropChange(ctx, id); err != nil {
		return nil, nil, err
	}
	touched := slices.ContainsFunc(c.Mods, func(mod ModCheck) bool {
		return mod.target != nil || mod.Status == ModMissing && mod.Enabled
	})
	if !touched {
		return nil, nil, nil
	}
	mf, err := m.readManifest(ctx, id, c.dir)
	if err != nil {
		return nil, nil, err
	}
	files, err := m.ListFiles(ctx, id, c.dir)
	if err != nil {
		return nil, nil, err
	}
	present := map[string]bool{}
	for _, f := range files {
		present[f.Name] = true
	}
	var aside, in []fileMove
	putAside := func(name string) {
		if present[name] {
			present[name] = false
			aside = append(aside, fileMove{From: path.Join(c.dir, name), To: path.Join(changeOld, "mods", name), Aside: true})
		}
	}
	staged := map[string]bool{}
	for _, mod := range c.Mods {
		if mod.Status == ModMissing && mod.Enabled {
			putAside(mod.File + disabledSuffix)
			in = append(in, fileMove{From: path.Join(c.dir, mod.File), To: path.Join(c.dir, mod.File+disabledSuffix)})
			m.panel(ctx, id, fmt.Sprintf("Turning off %s: %s", mod.Name, mod.Reason))
			continue
		}
		v := mod.target
		if v == nil {
			continue
		}
		name := v.File.Name
		if staged[strings.ToLower(name)] {
			return nil, nil, say.Errorf("two %s want the same file name %s", strings.ToLower(c.ModsLabel), name)
		}
		staged[strings.ToLower(name)] = true
		m.panel(ctx, id, fmt.Sprintf("Downloading %s %s…", mod.Name, v.Name))
		if err := m.downloadMod(ctx, id, path.Join(changeNew, name), v.File); err != nil {
			return nil, nil, fmt.Errorf("download %s: %w", mod.Name, err)
		}
		if mod.File != "" {
			putAside(mod.File)
			putAside(mod.File + disabledSuffix)
		}
		putAside(name)
		putAside(name + disabledSuffix)
		dest := name
		if !mod.Enabled {
			dest += disabledSuffix
		}
		in = append(in, fileMove{From: path.Join(changeNew, name), To: path.Join(c.dir, dest)})
		entry := mod.entry
		entry.VersionID, entry.Version, entry.File = v.ID, v.Name, name
		entry.InstalledAt, entry.InstalledBy = time.Now().UTC(), ch.by
		if i := slices.IndexFunc(mf.Mods, func(e ModEntry) bool { return e.Source == entry.Source && e.ProjectID == entry.ProjectID }); i >= 0 {
			mf.Mods[i] = entry
		} else {
			mf.Mods = append(mf.Mods, entry)
		}
	}
	return append(aside, in...), &mf, nil
}

// applyMoves writes the journal, then renames the files.
func (m *Manager) applyMoves(ctx context.Context, id string, c *VersionCheck, moves []fileMove) error {
	return m.applyJournal(ctx, id, journal{Flavor: c.To.Flavor, Version: c.To.Version, Moves: moves})
}

func (m *Manager) applyJournal(ctx context.Context, id string, j journal) error {
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	if err := m.writeFile(ctx, id, changeJournal, data); err != nil {
		return fileErr(err)
	}
	for _, mv := range j.Moves {
		if err := m.Move(ctx, id, mv.From, mv.To); err != nil {
			return fmt.Errorf("move %s: %w", mv.From, err)
		}
	}
	return nil
}

// undoChange reverses the moves in the journal that were made. It can be
// repeated.
func (m *Manager) undoChange(ctx context.Context, id string) error {
	data, info, err := m.readFile(ctx, id, changeJournal)
	if err != nil {
		return fileErr(err)
	}
	if info == nil {
		return m.dropChange(ctx, id) // nothing was moved yet
	}
	var j journal
	if err := json.Unmarshal(data, &j); err != nil {
		return fmt.Errorf("read %s: %w", changeJournal, err)
	}
	for _, mv := range slices.Backward(j.Moves) {
		moved, err := m.exists(ctx, id, mv.To)
		if err != nil {
			return err
		}
		if !moved {
			continue
		}
		there, err := m.exists(ctx, id, mv.From)
		if err != nil {
			return err
		}
		if there {
			if !mv.Aside {
				continue
			}
			if err := m.DeleteFiles(ctx, id, []string{mv.From}); err != nil {
				return err
			}
		}
		if err := m.Move(ctx, id, mv.To, mv.From); err != nil {
			return fmt.Errorf("move %s back: %w", mv.From, err)
		}
	}
	return m.dropChange(ctx, id)
}

func (m *Manager) dropChange(ctx context.Context, id string) error {
	ok, err := m.exists(ctx, id, changeDir)
	if err != nil || !ok {
		return err
	}
	return m.DeleteFiles(ctx, id, []string{changeDir})
}

// undoUnfinished cleans up a version change the panel was stopped in. When
// the new version was already installed only the old files are left to
// remove.
func (m *Manager) undoUnfinished(ctx context.Context, in store.Instance) error {
	data, info, err := m.readFile(ctx, in.ID, changeJournal)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrAgent, err)
	}
	if info == nil {
		return nil
	}
	var j journal
	if err := json.Unmarshal(data, &j); err == nil && j.done(in) {
		if j.Modpack != "" {
			if err := m.d.Store.SetSettings(ctx, in.ID, j.Settings); err != nil {
				return err
			}
		}
		return m.dropChange(ctx, in.ID)
	}
	if err := m.undoChange(ctx, in.ID); err != nil {
		return say.Errorf("undo an interrupted version change: %w", err)
	}
	m.panel(ctx, in.ID, "An interrupted version change was undone. The old version and its files are back.")
	return nil
}

// undoAllUnfinished runs at start-up after installs were interrupted.
// Whatever it cannot do is tried again before the server starts.
func (m *Manager) undoAllUnfinished(ctx context.Context) {
	list, err := m.d.Store.Instances(ctx)
	if err != nil {
		m.d.Log.Error("list instances", "err", err)
		return
	}
	for _, in := range list {
		if err := m.undoUnfinished(ctx, in); err != nil {
			m.d.Log.Warn("undo an interrupted version change", "instance", in.ID, "err", err)
		}
	}
}
