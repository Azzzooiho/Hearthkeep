// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// Updating a modpack compares three things for every file: what the old
// pack brought, what the new pack brings, and what is on the server now.
// Files nobody edited follow the pack. Edited files stay, and when the
// pack changed the same file, people choose. The files are swapped with the
// same journal a version change uses, so a failure puts everything back.

import (
	"context"
	"crypto/sha1" //nolint:gosec // the checksum modpacks use
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/modpacks"
	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// ModpackChange is one mod in an update.
type ModpackChange struct {
	Name string `json:"name"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// ModpackCheck is what updating a server's modpack would do.
type ModpackCheck struct {
	From Modpack
	To   Modpack
	// Added, Updated and Removed are mods.
	Added, Updated, Removed []ModpackChange
	// Files is how many other files change.
	Files int
	// Kept are edited files the new pack does not touch, or mods that were
	// removed or replaced by hand.
	Kept []string
	// Conflicts are files that were edited and that the new pack changes too.
	Conflicts []string
	// Own are mods that did not come with the pack.
	Own []string
	// Memory is what the new version needs, in MiB, Has what is set.
	Memory, Has int
	// NewGame means another Minecraft version or server type.
	NewGame bool
	Confirm string

	put  map[string]string // the pack's path to the server's
	drop []string          // files to move away
	mf   modList
	vals templates.Values
	next Modpack
}

// ModpackUpdate returns the newest version of a server's pack when it is
// not the installed one, or nil.
func (m *Manager) ModpackUpdate(ctx context.Context, p *Modpack) (id, name string, err error) {
	if p.Source == SourceUpload {
		return "", "", nil
	}
	vs, err := m.ModpackVersions(ctx, p.Source, p.ProjectID)
	if err != nil {
		return "", "", err
	}
	at := slices.IndexFunc(vs, func(v mods.PackVersion) bool { return v.ID == p.VersionID })
	for i, v := range vs {
		if i == at {
			break // everything after is older
		}
		if v.Unavailable != "" || v.Channel != "release" {
			continue
		}
		if m.d.Minecraft != nil && len(v.GameVersions) > 0 &&
			!slices.ContainsFunc(v.GameVersions, func(g string) bool { return g == p.Minecraft || !m.d.Minecraft.Older(ctx, g, p.Minecraft) }) {
			continue // a fix for an older Minecraft
		}
		return v.ID, v.Name, nil
	}
	return "", "", nil
}

// CheckModpack works out what moving a server to another version of its
// pack would do. It changes nothing.
func (m *Manager) CheckModpack(ctx context.Context, id string, ref ModpackRef) (*ModpackCheck, error) {
	c, o, err := m.checkModpack(ctx, id, ref)
	if err != nil {
		return nil, err
	}
	o.Close()
	return c, nil
}

func (m *Manager) checkModpack(ctx context.Context, id string, ref ModpackRef) (_ *ModpackCheck, _ *openPack, err error) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	old, err := m.Modpack(ctx, id)
	if err != nil {
		return nil, nil, errors.Join(ErrInvalid, err)
	}
	if in.InstallState != store.InstallInstalled || old.Pending {
		return nil, nil, say.Errorf("%w: install the server first", ErrState)
	}
	if ref.Source != old.Source || ref.ProjectID != old.ProjectID {
		if ref.Source != SourceUpload {
			return nil, nil, say.Errorf("%w: this is another modpack. A different pack needs a server of its own", ErrInvalid)
		}
	}
	o, err := m.openModpack(ctx, ref)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if err != nil {
			o.Close()
		}
	}()
	if ref.Source == SourceUpload && !strings.EqualFold(o.Name, old.Name) {
		return nil, nil, say.Errorf("%w: the file is the modpack %q, but this server runs %q. A different pack needs a server of its own", ErrInvalid, o.Name, old.Name)
	}
	files, err := o.contents()
	if err != nil {
		return nil, nil, err
	}
	next := o.meta
	next.Files, next.Left = files, o.Left
	c := &ModpackCheck{
		From: *old, To: next, next: next, put: map[string]string{},
		Added: []ModpackChange{}, Updated: []ModpackChange{}, Removed: []ModpackChange{},
		Kept: []string{}, Conflicts: []string{}, Own: []string{}, Memory: modpacks.MemoryMiB(o.Mods()),
		NewGame: old.Minecraft != next.Minecraft || old.Flavor != next.Flavor,
	}
	if old.Minecraft != next.Minecraft && m.d.Minecraft != nil && m.d.Minecraft.Older(ctx, next.Minecraft, old.Minecraft) {
		return nil, nil, say.Errorf("%w: this version of the pack uses the older Minecraft %s, which cannot open this server's world", ErrInvalid, next.Minecraft)
	}
	if c.vals, err = t.Apply(t.WithDefaults(in.Settings), map[string]any{
		"flavor": next.Flavor, "version": next.Minecraft, "loader_version": next.Loader,
	}); err != nil {
		return nil, nil, errors.Join(ErrInvalid, err)
	}
	if mib, ok := c.vals[t.Runtime.Memory.Setting].(int64); ok {
		c.Has = int(mib)
	}
	if err := m.compareModpack(ctx, id, c, o); err != nil {
		return nil, nil, err
	}
	c.Confirm = c.token(id)
	return c, o, nil
}

func (m *Manager) compareModpack(ctx context.Context, id string, c *ModpackCheck, o *openPack) error {
	mf, err := m.readManifest(ctx, id, "mods")
	if err != nil {
		return err
	}
	oldAt, newAt := map[string]packFile{}, map[string]packFile{}
	var paths []string
	for _, f := range c.From.Files {
		oldAt[f.Path] = f
		paths = append(paths, f.Path)
	}
	for _, f := range c.To.Files {
		newAt[f.Path] = f
		paths = append(paths, f.Path)
	}
	have, err := m.sizes(ctx, id, append(paths, "mods/x"))
	if err != nil {
		return err
	}
	// Mods are matched by project, because their file names change with
	// every version.
	entry := map[string]ModEntry{} // by project
	for _, e := range mf.Mods {
		entry[projectKey(e.Source, e.ProjectID)] = e
	}
	oldMods := map[string]packFile{}
	for _, f := range c.From.Files {
		if f.Project != "" && modpacks.IsMod(f.Path) {
			oldMods[f.Project] = f
		}
	}
	isThere := func(p string) (on, off bool) {
		_, on = have[p]
		_, off = have[p+disabledSuffix]
		return on, off
	}
	gone := map[string]bool{} // old mod files that go
	mine := map[string]bool{} // mod files the pack accounts for
	for _, f := range c.To.Files {
		if !modpacks.IsMod(f.Path) {
			continue
		}
		e, known := entry[f.Project]
		name := modName(f.Path)
		if n, ok := o.names[f.Path]; ok {
			name = n.Name
		}
		if f.Project != "" && known && !e.Pack {
			// Someone chose this mod's version by hand.
			c.Kept = append(c.Kept, name)
			mine[path.Join("mods", e.File)] = true
			continue
		}
		was, had := oldMods[f.Project]
		if !had {
			was, had = oldAt[f.Path]
		}
		on, off := false, false
		if had {
			on, off = isThere(was.Path)
			mine[was.Path] = true
		}
		if had && !on && !off {
			c.Kept = append(c.Kept, name) // removed by hand, stays removed
			continue
		}
		mine[f.Path] = true
		if had && was.Path == f.Path && was.SHA1 == f.SHA1 {
			continue
		}
		dest := f.Path
		if had && !on {
			dest += disabledSuffix
		}
		c.put[f.Path] = dest
		ch := ModpackChange{Name: name, To: o.names[f.Path].Version}
		if had {
			gone[was.Path] = true
			ch.From = entry[was.Project].Version
			c.Updated = append(c.Updated, ch)
		} else {
			c.Added = append(c.Added, ch)
		}
	}
	for _, f := range c.From.Files {
		if !modpacks.IsMod(f.Path) || mine[f.Path] {
			continue
		}
		mine[f.Path] = true
		if on, off := isThere(f.Path); !on && !off {
			continue
		}
		gone[f.Path] = true
		name := modName(f.Path)
		if e, ok := entry[f.Project]; ok && f.Project != "" {
			name = e.Name
		}
		c.Removed = append(c.Removed, ModpackChange{Name: name})
	}
	for p := range have {
		if base := strings.TrimSuffix(p, disabledSuffix); modpacks.IsMod(base) && !mine[base] {
			c.Own = append(c.Own, modName(base))
		}
	}
	for p := range gone {
		c.drop = append(c.drop, p, p+disabledSuffix)
	}

	// Everything else.
	all := map[string]bool{}
	for _, p := range paths {
		if !modpacks.IsMod(p) {
			all[p] = true
		}
	}
	for p := range all {
		o, inOld := oldAt[p]
		n, inNew := newAt[p]
		if inOld && inNew && o.SHA1 == n.SHA1 {
			continue
		}
		size, there := have[p]
		if !there {
			switch {
			case !inNew:
			case inOld:
				c.Conflicts = append(c.Conflicts, p) // deleted by hand
			default:
				c.put[p] = p
				c.Files++
			}
			continue
		}
		var sum string
		if inOld && size == o.Size || inNew && size == n.Size {
			if sum, err = m.sumOnServer(ctx, id, p); err != nil {
				return err
			}
		}
		switch {
		case inNew && sum == n.SHA1:
		case inOld && sum == o.SHA1:
			c.Files++
			if inNew {
				c.put[p] = p
			} else {
				c.drop = append(c.drop, p)
			}
		case inNew:
			c.Conflicts = append(c.Conflicts, p)
		default:
			c.Kept = append(c.Kept, p)
		}
	}
	byName := func(a, b ModpackChange) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) }
	slices.SortFunc(c.Added, byName)
	slices.SortFunc(c.Updated, byName)
	slices.SortFunc(c.Removed, byName)
	for _, l := range [][]string{c.Kept, c.Conflicts, c.Own, c.drop} {
		slices.Sort(l)
	}

	// The list of installed mods afterwards.
	for _, e := range mf.Mods {
		if !e.Pack {
			c.mf.Mods = append(c.mf.Mods, e)
		}
	}
	for _, f := range c.To.Files {
		e, ok := o.names[f.Path]
		if !ok || !modpacks.IsMod(f.Path) {
			continue
		}
		if have, known := entry[f.Project]; known && !have.Pack {
			continue
		}
		if was, had := oldMods[f.Project]; had {
			if on, off := isThere(was.Path); !on && !off {
				continue
			}
		}
		c.mf.Mods = append(c.mf.Mods, e)
	}
	return nil
}

// sumOnServer is the SHA-1 of a server's file.
func (m *Manager) sumOnServer(ctx context.Context, id, p string) (string, error) {
	h := sha1.New() //nolint:gosec // compares files, nothing more
	if err := m.copyOut(ctx, id, p, h); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (c *ModpackCheck) token(id string) string {
	b, _ := json.Marshal([]any{id, c.From.key(), c.To.key(), c.Added, c.Updated, c.Removed, c.Kept, c.Conflicts, c.Own, c.Files})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

// ModpackUpdateRequest asks for an update that was checked before.
type ModpackUpdateRequest struct {
	Ref     ModpackRef
	Confirm string
	// Take are the conflicting files to replace with the pack's.
	Take []string
	By   string
}

type modpackChange struct {
	check *ModpackCheck
	pack  *openPack
	by    string
}

// UpdateModpack moves a stopped server to another version of its pack, in
// the background, after a backup.
func (m *Manager) UpdateModpack(ctx context.Context, id string, req ModpackUpdateRequest) error {
	c, o, err := m.checkModpack(ctx, id, req.Ref)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			o.Close()
		}
	}()
	if req.Confirm != c.Confirm {
		return ErrCheckOutdated
	}
	for _, p := range req.Take {
		if !slices.Contains(c.Conflicts, p) {
			return ErrCheckOutdated
		}
		c.put[p] = p
	}
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return err
	}
	if err := m.installOp(ctx, in, t, installPlan{modpack: &modpackChange{check: c, pack: o, by: req.By}}); err != nil {
		return err
	}
	ok = true // the install closes it
	return nil
}

// runModpackUpdate downloads the new files next to the server's, swaps
// them in and installs the server version the pack needs.
func (m *Manager) runModpackUpdate(ctx context.Context, in store.Instance, t *templates.Template, ch *modpackChange) error {
	c := ch.check
	m.panel(ctx, in.ID, fmt.Sprintf("Updating the modpack from %s to %s.", c.From.Version, c.To.Version))
	modsMu.Lock()
	err := m.swapModpack(ctx, in.ID, ch)
	modsMu.Unlock()
	if err == nil {
		in.Settings = c.vals
		in.Install = maps.Clone(in.Install)
		in.Install[installKeyModpack] = c.next.key()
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
		m.d.Log.Warn("remove the old modpack's files", "instance", in.ID, "err", err)
	}
	return nil
}

func (m *Manager) swapModpack(ctx context.Context, id string, ch *modpackChange) error {
	c := ch.check
	if err := m.dropChange(ctx, id); err != nil {
		return err
	}
	if err := m.place(ctx, id, changeNew, ch.pack, func(p string) (string, bool) { d, ok := c.put[p]; return d, ok }, nil); err != nil {
		return err
	}
	now := time.Now().UTC()
	for i := range c.mf.Mods {
		if c.mf.Mods[i].Pack {
			c.mf.Mods[i].InstalledAt, c.mf.Mods[i].InstalledBy = now, ch.by
		}
	}
	c.next.At, c.next.By = now, ch.by
	manifest := path.Join("mods", modManifest)
	if err := m.writeManifest(ctx, id, path.Join(changeNew, "mods"), c.mf); err != nil {
		return err
	}
	if err := m.writeModpack(ctx, id, path.Join(changeNew, modpackState), c.next); err != nil {
		return err
	}
	in := []string{manifest, modpackState}
	if c.next.Source == SourceUpload {
		if err := m.keepUpload(ctx, id, path.Join(changeNew, modpackFile), ch.pack); err != nil {
			return err
		}
		in = append(in, modpackFile)
	}
	for _, dest := range c.put {
		in = append(in, dest)
	}
	slices.Sort(in)
	aside := slices.Concat(in, c.drop, minecraft.LaunchFiles)
	slices.Sort(aside)
	aside = slices.Compact(aside)
	have, err := m.sizes(ctx, id, aside)
	if err != nil {
		return err
	}
	var moves []fileMove
	for _, p := range aside {
		if _, ok := have[p]; ok {
			moves = append(moves, fileMove{From: p, To: path.Join(changeOld, p), Aside: true})
		}
	}
	for _, p := range in {
		moves = append(moves, fileMove{From: path.Join(changeNew, p), To: p})
	}
	return m.applyJournal(ctx, id, journal{Modpack: c.next.key(), Settings: c.vals, Moves: moves})
}
