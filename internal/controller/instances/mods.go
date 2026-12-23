// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// Mod errors.
var (
	ErrNoMods      = say.New("this server type has no mods or plugins; choose Fabric, Forge, NeoForge, Paper or Purpur")
	ErrModNotFound = say.New("mod not found")
	ErrNoSource    = say.New("this server cannot use that site")
)

// modManifest is the file, kept next to the mods, that says which file
// came from where. Keeping it in the server's folder means backups,
// restores and clones carry it along with the files.
const modManifest = ".hearthkeep-mods.json"

// disabledSuffix is added to a mod's file name to turn it off; loaders
// only load *.jar.
const disabledSuffix = ".disabled"

// ModDownloadHosts are the hosts mod files are downloaded from. Files
// elsewhere are refused, so a changed API answer cannot make the panel
// fetch from other hosts.
var ModDownloadHosts = []string{
	"cdn.modrinth.com",
	"hangarcdn.papermc.io",
	"download.geysermc.org",
	"edge.forgecdn.net",       // UNVERIFIED: CurseForge's download host per its docs
	"mediafilez.forgecdn.net", // UNVERIFIED: the same
}

// modsMu serialises changes to manifests.
var modsMu sync.Mutex

// ModEntry is one mod recorded in the manifest.
type ModEntry struct {
	Source      string    `json:"source"`
	ProjectID   string    `json:"projectId"`
	Name        string    `json:"name"`
	PageURL     string    `json:"pageUrl,omitempty"`
	VersionID   string    `json:"versionId"`
	Version     string    `json:"version"`
	File        string    `json:"file"`
	Dependency  bool      `json:"dependency,omitempty"`
	InstalledAt time.Time `json:"installedAt"`
	InstalledBy string    `json:"installedBy,omitempty"`
	// Pack means it came with the server's modpack, which also updates it.
	Pack bool `json:"pack,omitempty"`
	// Bundle is the plugin bundle that brought it.
	Bundle string `json:"bundle,omitempty"`
}

type modList struct {
	Mods []ModEntry `json:"mods"`
}

// InstalledMod is a mod file on the server, with what the manifest knows
// about it. Files put there by hand have no Source.
type InstalledMod struct {
	ModEntry
	Enabled bool
	// Missing means the manifest lists it but the file is gone.
	Missing bool
}

// ModsInfo describes what kind of add-ons a server takes.
type ModsInfo struct {
	Label       string
	Dir         string
	GameVersion string
	Sources     []string
	// CurseForgeKey reports whether the panel has a CurseForge API key.
	CurseForgeKey bool
}

// modContext is a server's mod target, resolved from its template and
// what is installed.
type modContext struct {
	in     store.Instance
	tm     *templates.ModTarget
	target mods.Target
}

func (m *Manager) modContext(ctx context.Context, id string) (modContext, error) {
	in, err := m.Get(ctx, id)
	if err != nil {
		return modContext{}, err
	}
	t, err := m.Template(in)
	if err != nil {
		return modContext{}, err
	}
	flavor := in.Install["flavor"]
	if flavor == "" {
		flavor = fmt.Sprint(in.Settings["flavor"])
	}
	return modContextFor(in, t, flavor, in.Install["version"])
}

// modContextFor is the mod target a server has, or would have, with a
// server type and game version.
func modContextFor(in store.Instance, t *templates.Template, flavor, version string) (modContext, error) {
	for i := range t.Mods {
		tm := &t.Mods[i]
		if len(tm.Flavors) > 0 && !slices.Contains(tm.Flavors, flavor) {
			continue
		}
		mc := modContext{in: in, tm: tm, target: mods.Target{GameVersion: version}}
		if tm.Modrinth != nil {
			mc.target.ModrinthType = tm.Modrinth.ProjectType
			mc.target.ModrinthLoaders = tm.Modrinth.Loaders
		}
		if tm.Hangar != nil {
			mc.target.HangarPlatform = tm.Hangar.Platform
		}
		if tm.CurseForge != nil {
			mc.target.CurseForgeClass = tm.CurseForge.Class
			mc.target.CurseForgeLoader = tm.CurseForge.Loader
		}
		return mc, nil
	}
	return modContext{}, ErrNoMods
}

// notInstalling refuses changes to mods while an install or a version
// change replaces them.
func (m *Manager) notInstalling(id string) error {
	l := m.get(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	if l.busy == opInstalling {
		return say.Errorf("%w: wait for the install to finish", ErrBusy)
	}
	return nil
}

func (mc modContext) sources() []string {
	var s []string
	if mc.tm.Modrinth != nil {
		s = append(s, mods.Modrinth)
	}
	if mc.tm.Hangar != nil {
		s = append(s, mods.Hangar)
	}
	if mc.tm.CurseForge != nil {
		s = append(s, mods.CurseForge)
	}
	return s
}

func (m *Manager) modSource(mc modContext, name string) (mods.Source, error) {
	if name != mods.GeyserMC && !slices.Contains(mc.sources(), name) {
		return nil, ErrNoSource
	}
	src := m.d.Mods[name]
	if src == nil {
		return nil, ErrNoSource
	}
	return src, nil
}

// ModsInfo says what kind of add-ons a server takes and from where.
func (m *Manager) ModsInfo(ctx context.Context, id string) (ModsInfo, error) {
	mc, err := m.modContext(ctx, id)
	if err != nil {
		return ModsInfo{}, err
	}
	info := ModsInfo{Label: mc.tm.Label, Dir: mc.tm.Dir, GameVersion: mc.target.GameVersion, Sources: mc.sources()}
	if m.d.CurseForgeKey != nil {
		k, err := m.d.CurseForgeKey(ctx)
		info.CurseForgeKey = err == nil && k != ""
	}
	return info, nil
}

// SearchMods searches one site for add-ons that fit the server.
func (m *Manager) SearchMods(ctx context.Context, id, source, query string, offset, limit int) ([]mods.Project, int, error) {
	mc, err := m.modContext(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	src, err := m.modSource(mc, source)
	if err != nil {
		return nil, 0, err
	}
	return src.Search(ctx, query, mc.target, offset, limit)
}

// ModVersions lists a project's versions that fit the server.
func (m *Manager) ModVersions(ctx context.Context, id, source, projectID string) ([]mods.Version, error) {
	mc, err := m.modContext(ctx, id)
	if err != nil {
		return nil, err
	}
	src, err := m.modSource(mc, source)
	if err != nil {
		return nil, err
	}
	return src.Versions(ctx, projectID, mc.target)
}

func (m *Manager) readManifest(ctx context.Context, id, dir string) (modList, error) {
	var mf modList
	data, info, err := m.readFile(ctx, id, path.Join(dir, modManifest))
	if err != nil {
		return mf, fileErr(err)
	}
	if info == nil {
		return mf, nil
	}
	if err := json.Unmarshal(data, &mf); err != nil {
		// A broken manifest only loses what the panel knows about the
		// files; the mods themselves still work.
		m.d.Log.Warn("ignoring unreadable mod manifest", "instance", id, "err", err)
		return modList{}, nil
	}
	return mf, nil
}

func (m *Manager) writeManifest(ctx context.Context, id, dir string, mf modList) error {
	sort.Slice(mf.Mods, func(i, j int) bool { return strings.ToLower(mf.Mods[i].Name) < strings.ToLower(mf.Mods[j].Name) })
	data, err := json.MarshalIndent(mf, "", "  ")
	if err != nil {
		return err
	}
	return fileErr(m.writeFile(ctx, id, path.Join(dir, modManifest), append(data, '\n')))
}

// isModFile reports whether name is an add-on file, enabled or not.
func isModFile(name string) bool {
	n := strings.TrimSuffix(strings.ToLower(name), disabledSuffix)
	return strings.HasSuffix(n, ".jar")
}

// Mods lists the add-ons on a server.
func (m *Manager) Mods(ctx context.Context, id string) (ModsInfo, []InstalledMod, error) {
	info, err := m.ModsInfo(ctx, id)
	if err != nil {
		return info, nil, err
	}
	mf, err := m.readManifest(ctx, id, info.Dir)
	if err != nil {
		return info, nil, err
	}
	files, err := m.ListFiles(ctx, id, info.Dir)
	if err != nil && !errors.Is(err, ErrFileMissing) {
		return info, nil, err
	}
	present := map[string]bool{}
	for _, f := range files {
		if !f.IsDir && isModFile(f.Name) {
			present[f.Name] = true
		}
	}
	var out []InstalledMod
	known := map[string]bool{}
	for _, e := range mf.Mods {
		known[e.File] = true
		known[e.File+disabledSuffix] = true
		im := InstalledMod{ModEntry: e, Enabled: present[e.File]}
		im.Missing = !present[e.File] && !present[e.File+disabledSuffix]
		out = append(out, im)
	}
	var manual []string
	for name := range present {
		if !known[name] {
			manual = append(manual, name)
		}
	}
	sort.Strings(manual)
	for _, name := range manual {
		base := strings.TrimSuffix(name, disabledSuffix)
		title := base
		if isCropsJar(base) {
			title = cropsName
		}
		out = append(out, InstalledMod{ModEntry: ModEntry{Name: title, File: base}, Enabled: base == name})
	}
	return info, out, nil
}

// safeModFile checks a file name from a site: a plain .jar name.
func safeModFile(name string) error {
	if name == "" || name != path.Base(name) || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") ||
		!strings.HasSuffix(strings.ToLower(name), ".jar") || len(name) > 200 {
		return say.Errorf("%w: unexpected file name %q", ErrInvalid, name)
	}
	return nil
}

func checkModURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || !slices.Contains(ModDownloadHosts, u.Hostname()) {
		return say.Errorf("%w: refusing to download from %q", ErrInvalid, raw)
	}
	return nil
}

func (m *Manager) downloadMod(ctx context.Context, id, dest string, f mods.File) error {
	stream, err := m.d.Agent.DownloadFile(ctx, connect.NewRequest(&agentv1.DownloadFileRequest{
		InstanceId: id, Url: f.URL, Path: dest, Sha1: f.SHA1, Sha256: f.SHA256, Sha512: f.SHA512,
	}))
	if err != nil {
		return fileErr(err)
	}
	defer func() { _ = stream.Close() }()
	for stream.Receive() {
	}
	return fileErr(stream.Err())
}

// InstallMod installs a version of a project (the newest that fits when
// versionID is empty) and the projects it needs. A project already on the
// server is replaced. It returns what it installed.
func (m *Manager) InstallMod(ctx context.Context, id, source, projectID, versionID, by string) ([]ModEntry, error) {
	mc, err := m.modContext(ctx, id)
	if err != nil {
		return nil, err
	}
	src, err := m.modSource(mc, source)
	if err != nil {
		return nil, err
	}
	modsMu.Lock()
	defer modsMu.Unlock()
	if err := m.notInstalling(id); err != nil {
		return nil, err
	}
	mf, err := m.readManifest(ctx, id, mc.tm.Dir)
	if err != nil {
		return nil, err
	}
	var done []ModEntry
	seen := map[string]bool{}
	var install func(projectID, versionID string, dependency bool, depth int) error
	install = func(projectID, versionID string, dependency bool, depth int) error {
		if seen[projectID] {
			return nil
		}
		seen[projectID] = true
		vs, err := src.Versions(ctx, projectID, mc.target)
		if err != nil {
			return fmt.Errorf("versions of %s: %w", projectID, err)
		}
		var v mods.Version
		if versionID == "" {
			var ok bool
			if v, ok = mods.Latest(vs); !ok {
				return say.Errorf("%w: no version of %s fits Minecraft %s", ErrInvalid, projectID, mc.target.GameVersion)
			}
		} else {
			i := slices.IndexFunc(vs, func(v mods.Version) bool { return v.ID == versionID })
			if i < 0 {
				return say.Errorf("%w: that version does not fit this server", ErrInvalid)
			}
			v = vs[i]
		}
		if v.Unavailable != "" {
			return fmt.Errorf("%w: %s", ErrInvalid, v.Unavailable)
		}
		if err := safeModFile(v.File.Name); err != nil {
			return err
		}
		if err := checkModURL(v.File.URL); err != nil {
			return err
		}
		p, err := src.Project(ctx, projectID)
		if err != nil {
			return fmt.Errorf("project %s: %w", projectID, err)
		}
		dest := path.Join(mc.tm.Dir, v.File.Name)
		if err := m.downloadMod(ctx, id, dest, v.File); err != nil {
			return err
		}
		// Drop the old version's files, unless it had the same name.
		entry := ModEntry{
			Source: source, ProjectID: projectID, Name: p.Name, PageURL: p.PageURL, VersionID: v.ID, Version: v.Name,
			File: v.File.Name, Dependency: dependency, InstalledAt: time.Now().UTC(), InstalledBy: by,
		}
		if i := slices.IndexFunc(mf.Mods, func(e ModEntry) bool { return e.Source == source && e.ProjectID == projectID }); i >= 0 {
			old := mf.Mods[i]
			entry.Dependency = old.Dependency && dependency
			entry.Bundle = old.Bundle
			if old.File != v.File.Name {
				_ = m.DeleteFiles(ctx, id, []string{path.Join(mc.tm.Dir, old.File), path.Join(mc.tm.Dir, old.File+disabledSuffix)})
			}
			mf.Mods[i] = entry
		} else {
			mf.Mods = append(mf.Mods, entry)
		}
		done = append(done, entry)
		if depth >= 3 {
			return nil
		}
		for _, d := range v.Deps {
			if !d.Required || slices.ContainsFunc(mf.Mods, func(e ModEntry) bool { return e.Source == source && e.ProjectID == d.ProjectID }) {
				continue
			}
			if err := install(d.ProjectID, "", true, depth+1); err != nil {
				return fmt.Errorf("%s needs %s: %w", p.Name, d.ProjectID, err)
			}
		}
		return nil
	}
	err = install(projectID, versionID, false, 0)
	// Record what was installed even when a dependency failed.
	if werr := m.writeManifest(ctx, id, mc.tm.Dir, mf); werr != nil && err == nil {
		err = werr
	}
	return done, err
}

func (m *Manager) findMod(ctx context.Context, id, file string) (modContext, modList, int, error) {
	mc, err := m.modContext(ctx, id)
	if err != nil {
		return mc, modList{}, -1, err
	}
	if err := safeModFile(file); err != nil {
		return mc, modList{}, -1, err
	}
	mf, err := m.readManifest(ctx, id, mc.tm.Dir)
	if err != nil {
		return mc, mf, -1, err
	}
	return mc, mf, slices.IndexFunc(mf.Mods, func(e ModEntry) bool { return e.File == file }), nil
}

// SetModEnabled turns a mod on or off by renaming its file. file is the
// enabled name (ending in .jar).
func (m *Manager) SetModEnabled(ctx context.Context, id, file string, on bool) error {
	modsMu.Lock()
	defer modsMu.Unlock()
	if err := m.notInstalling(id); err != nil {
		return err
	}
	mc, _, _, err := m.findMod(ctx, id, file)
	if err != nil {
		return err
	}
	from, to := path.Join(mc.tm.Dir, file+disabledSuffix), path.Join(mc.tm.Dir, file)
	if !on {
		from, to = to, from
	}
	if _, err := m.StatFile(ctx, id, to); err == nil {
		return nil // already so
	}
	if err := m.Move(ctx, id, from, to); err != nil {
		if errors.Is(err, ErrFileMissing) {
			return ErrModNotFound
		}
		return err
	}
	return nil
}

// RemoveMod deletes a mod's file and forgets it.
func (m *Manager) RemoveMod(ctx context.Context, id, file string) error {
	modsMu.Lock()
	defer modsMu.Unlock()
	if err := m.notInstalling(id); err != nil {
		return err
	}
	mc, mf, i, err := m.findMod(ctx, id, file)
	if err != nil {
		return err
	}
	paths := []string{path.Join(mc.tm.Dir, file), path.Join(mc.tm.Dir, file+disabledSuffix)}
	var existing []string
	for _, p := range paths {
		if _, err := m.StatFile(ctx, id, p); err == nil {
			existing = append(existing, p)
		}
	}
	if len(existing) == 0 && i < 0 {
		return ErrModNotFound
	}
	if len(existing) > 0 {
		if err := m.DeleteFiles(ctx, id, existing); err != nil {
			return err
		}
	}
	if i >= 0 {
		mf.Mods = slices.Delete(mf.Mods, i, i+1)
		return m.writeManifest(ctx, id, mc.tm.Dir, mf)
	}
	return nil
}

// ModUpdate is a newer version of an installed mod.
type ModUpdate struct {
	File    string
	Current string
	Latest  mods.Version
	// Incompatible means the installed version is not listed for this
	// server's game version and loader (for example after a Minecraft
	// update).
	Incompatible bool
}

// modUpdateCheck is a remembered answer of the mod sites.
type modUpdateCheck struct {
	key     string
	at      time.Time
	updates []ModUpdate
	errs    map[string]string
}

// How long a check is remembered, and one that partly failed.
const (
	modCheckAge       = 6 * time.Hour
	modCheckFailedAge = 10 * time.Minute
)

// ModUpdateList is what the mod sites offer for a server.
type ModUpdateList struct {
	Updates []ModUpdate
	// Errs are the mods whose site could not be reached, by file name.
	Errs      map[string]string
	CheckedAt time.Time
}

// ModUpdates checks the sites for newer versions of the server's mods that
// fit its game version. The answer is remembered until the mods or the
// version change, for a few hours at most; refresh asks again now.
func (m *Manager) ModUpdates(ctx context.Context, id string, refresh bool) (ModUpdateList, error) {
	mc, err := m.modContext(ctx, id)
	if err != nil {
		return ModUpdateList{}, err
	}
	mf, err := m.readManifest(ctx, id, mc.tm.Dir)
	if err != nil {
		return ModUpdateList{}, err
	}
	raw, err := json.Marshal(struct {
		Mods   []ModEntry
		Target mods.Target
	}{mf.Mods, mc.target})
	if err != nil {
		return ModUpdateList{}, err
	}
	key := hashOf(raw)
	m.mu.Lock()
	c, ok := m.modUpdates[id]
	m.mu.Unlock()
	age := modCheckAge
	if len(c.errs) > 0 {
		age = modCheckFailedAge
	}
	if refresh || !ok || c.key != key || time.Since(c.at) > age {
		c = modUpdateCheck{key: key, at: time.Now()}
		c.updates, c.errs = m.askModSites(ctx, mc, mf.Mods)
		if err := ctx.Err(); err != nil {
			return ModUpdateList{}, err
		}
		m.mu.Lock()
		m.modUpdates[id] = c
		m.mu.Unlock()
	}
	return ModUpdateList{Updates: c.updates, Errs: c.errs, CheckedAt: c.at}, nil
}

func (m *Manager) askModSites(ctx context.Context, mc modContext, list []ModEntry) (updates []ModUpdate, errs map[string]string) {
	errs = map[string]string{}
	for _, e := range list {
		if e.Pack {
			continue // the modpack decides
		}
		src, err := m.modSource(mc, e.Source)
		if err != nil {
			continue
		}
		vs, err := src.Versions(ctx, e.ProjectID, mc.target)
		if err != nil {
			errs[e.File] = err.Error()
			continue
		}
		latest, ok := mods.Latest(vs)
		incompatible := !slices.ContainsFunc(vs, func(v mods.Version) bool { return v.ID == e.VersionID })
		if ok && (latest.ID != e.VersionID) {
			updates = append(updates, ModUpdate{File: e.File, Current: e.Version, Latest: latest, Incompatible: incompatible})
		} else if !ok && incompatible {
			updates = append(updates, ModUpdate{File: e.File, Current: e.Version, Incompatible: true})
		}
	}
	return updates, errs
}

// UpdateMod installs the newest fitting version of an installed mod. A mod
// that is turned off stays off.
func (m *Manager) UpdateMod(ctx context.Context, id, file, by string) ([]ModEntry, error) {
	modsMu.Lock()
	mc, mf, i, err := m.findMod(ctx, id, file)
	modsMu.Unlock()
	if err != nil {
		return nil, err
	}
	if i < 0 || mf.Mods[i].Source == "" {
		return nil, say.Errorf("%w: the panel does not know where this file came from", ErrInvalid)
	}
	e := mf.Mods[i]
	on, err := m.exists(ctx, id, path.Join(mc.tm.Dir, file))
	if err != nil {
		return nil, fileErr(err)
	}
	off, err := m.exists(ctx, id, path.Join(mc.tm.Dir, file+disabledSuffix))
	if err != nil {
		return nil, fileErr(err)
	}
	done, err := m.InstallMod(ctx, id, e.Source, e.ProjectID, "", by)
	if on || !off {
		return done, err
	}
	for _, d := range done {
		if d.Source != e.Source || d.ProjectID != e.ProjectID {
			continue
		}
		// The old file, when the new one has the same name.
		oerr := m.removeIfThere(ctx, id, path.Join(mc.tm.Dir, d.File+disabledSuffix))
		if oerr == nil {
			oerr = m.SetModEnabled(ctx, id, d.File, false)
		}
		err = errors.Join(err, oerr)
	}
	return done, err
}

// UpdateAllMods installs every update that fits the server. One that fails
// does not stop the others; failed holds the reasons by file name.
func (m *Manager) UpdateAllMods(ctx context.Context, id, by string) (done []ModEntry, failed map[string]string, err error) {
	list, err := m.ModUpdates(ctx, id, true)
	if err != nil {
		return nil, nil, err
	}
	failed = map[string]string{}
	maps.Copy(failed, list.Errs)
	for _, u := range list.Updates {
		if u.Latest.ID == "" || u.Latest.Unavailable != "" {
			continue
		}
		es, err := m.UpdateMod(ctx, id, u.File, by)
		done = append(done, es...)
		switch {
		case errors.Is(err, ErrBusy), ctx.Err() != nil:
			return done, failed, err
		case err != nil:
			failed[u.File] = err.Error()
		}
	}
	return done, failed, nil
}
