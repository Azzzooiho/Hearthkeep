// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// Plugin bundles: sets of plugins installed with one click. The manifest
// next to the plugins remembers which bundle brought a plugin, so removing
// a bundle leaves alone what was there before.

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"
	"unicode"

	builtin "github.com/azzzooiho/hearthkeep/bundles"
	"github.com/azzzooiho/hearthkeep/internal/controller/bundles"
	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// loadBundles reads the built-in bundles; a test checks that they are valid.
var loadBundles = sync.OnceValues(func() ([]bundles.Bundle, error) { return bundles.Load(builtin.FS()) })

// PluginState says what a bundle can do with a plugin on a server.
type PluginState string

// Plugin states.
const (
	PluginInstalled PluginState = "installed"
	PluginReady     PluginState = "ready"
	// PluginNotReady means it has no version for the server's Minecraft yet.
	PluginNotReady PluginState = "not_ready"
	// PluginUnknown means its site could not be asked.
	PluginUnknown PluginState = "unknown"
)

// BundlePlugin is a bundle's plugin on one server.
type BundlePlugin struct {
	bundles.Plugin
	State PluginState
	// Version is the one that is installed or would be.
	Version string
	// SimilarTo names an installed plugin that does the same job.
	SimilarTo string
	// FromBundle means this bundle installed it.
	FromBundle bool
	// DataFound are its data folders that exist.
	DataFound []string
}

// BundleStatus is a bundle on one server.
type BundleStatus struct {
	bundles.Bundle
	Plugins []BundlePlugin
	// Installed means at least one plugin came with this bundle.
	Installed bool
}

// ErrNoBundle means there is no bundle with that name for the server.
var ErrNoBundle = say.New("this bundle does not exist for this server")

// Bundles lists the bundles for a server's type.
func (m *Manager) Bundles(ctx context.Context, id string) ([]BundleStatus, error) {
	mc, err := m.modContext(ctx, id)
	if err != nil {
		return nil, err
	}
	all, err := loadBundles()
	if err != nil {
		return nil, err
	}
	_, have, err := m.Mods(ctx, id)
	if err != nil {
		return nil, err
	}
	folders := map[string]bool{}
	files, err := m.ListFiles(ctx, id, mc.tm.Dir)
	if err != nil && !errors.Is(err, ErrFileMissing) {
		return nil, err
	}
	for _, f := range files {
		folders[f.Name] = f.IsDir
	}
	out := []BundleStatus{}
	var wg sync.WaitGroup
	for _, b := range all {
		if !slices.Contains(b.Flavors, mc.in.Install["flavor"]) {
			continue
		}
		st := BundleStatus{Bundle: b, Plugins: make([]BundlePlugin, len(b.Plugins))}
		for i, p := range b.Plugins {
			bp := &st.Plugins[i]
			bp.Plugin = p
			for _, d := range p.Data {
				if folders[d] {
					bp.DataFound = append(bp.DataFound, d)
				}
			}
			own, other := findPlugin(have, p)
			if own != nil {
				bp.State, bp.Version = PluginInstalled, own.Version
				bp.FromBundle = own.Bundle == b.ID
				st.Installed = st.Installed || bp.FromBundle
				continue
			}
			if other != nil {
				bp.SimilarTo = other.Name
			}
			wg.Go(func() { bp.State, bp.Version = m.pluginReady(ctx, mc, p) })
		}
		out = append(out, st)
	}
	wg.Wait()
	return out, nil
}

func (m *Manager) pluginReady(ctx context.Context, mc modContext, p bundles.Plugin) (PluginState, string) {
	src, err := m.modSource(mc, p.Source)
	if err != nil {
		return PluginUnknown, ""
	}
	vs, err := src.Versions(ctx, p.Project, mc.target)
	if err != nil {
		m.d.Log.Warn("cannot look up a bundle's plugin", "plugin", p.Name, "err", err)
		return PluginUnknown, ""
	}
	v, ok := mods.Latest(vs)
	if !ok || v.Unavailable != "" {
		return PluginNotReady, ""
	}
	return PluginReady, v.Name
}

// plain reduces a name to its letters and digits.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// findPlugin looks for a plugin, however it was installed, and for one that
// does the same job.
func findPlugin(have []InstalledMod, p bundles.Plugin) (own, other *InstalledMod) {
	for i := range have {
		h := &have[i]
		if h.Missing {
			continue
		}
		file := plain(strings.TrimSuffix(h.File, ".jar"))
		if (h.Source == p.Source && h.ProjectID == p.Project) || strings.HasPrefix(file, plain(p.Name)) {
			return h, nil
		}
		for _, s := range p.Similar {
			if n := plain(s); strings.Contains(plain(h.Name), n) || strings.Contains(file, n) {
				other = h
			}
		}
	}
	return nil, other
}

func (m *Manager) bundle(ctx context.Context, id, bundle string) (BundleStatus, error) {
	all, err := m.Bundles(ctx, id)
	if err != nil {
		return BundleStatus{}, err
	}
	i := slices.IndexFunc(all, func(b BundleStatus) bool { return b.ID == bundle })
	if i < 0 {
		return BundleStatus{}, fmt.Errorf("%w: %w", ErrInvalid, ErrNoBundle)
	}
	return all[i], nil
}

// InstallBundle installs the chosen plugins of a bundle, by project, with
// what they need. Plugins that are there already stay as they are. It
// returns the names of the new ones, also when a later one failed.
func (m *Manager) InstallBundle(ctx context.Context, id, bundle string, projects []string, by string) ([]string, error) {
	st, err := m.bundle(ctx, id, bundle)
	if err != nil {
		return nil, err
	}
	mc, err := m.modContext(ctx, id)
	if err != nil {
		return nil, err
	}
	var todo []BundlePlugin
	for _, project := range projects {
		i := slices.IndexFunc(st.Plugins, func(p BundlePlugin) bool { return p.Project == project })
		if i < 0 {
			return nil, fmt.Errorf("%w: %w", ErrInvalid, ErrNoBundle)
		}
		switch p := st.Plugins[i]; p.State {
		case PluginInstalled:
		case PluginReady:
			todo = append(todo, p)
		case PluginNotReady:
			return nil, say.Errorf("%w: %s has no version for Minecraft %s yet. New Minecraft versions often take a few days; an older version works now", ErrInvalid, p.Name, mc.target.GameVersion)
		default:
			return nil, say.Errorf("%w: could not look up %s; try again in a few minutes", ErrSite, p.Name)
		}
	}
	added := []string{}
	for _, p := range todo {
		before, err := m.readManifest(ctx, id, mc.tm.Dir)
		if err != nil {
			return added, err
		}
		done, err := m.InstallMod(ctx, id, p.Source, p.Project, "", by)
		if merr := m.markBundle(ctx, id, mc.tm.Dir, bundle, before, done); merr != nil && err == nil {
			err = merr
		}
		if err == nil {
			err = m.firstConfig(ctx, id, mc.tm.Dir, p.Config)
		}
		if err != nil {
			return added, fmt.Errorf("install %s: %w", p.Name, err)
		}
		added = append(added, p.Name)
	}
	return added, nil
}

// markBundle records that a bundle brought the plugins that are new.
func (m *Manager) markBundle(ctx context.Context, id, dir, bundle string, before modList, done []ModEntry) error {
	modsMu.Lock()
	defer modsMu.Unlock()
	mf, err := m.readManifest(ctx, id, dir)
	if err != nil {
		return err
	}
	same := func(a ModEntry) func(ModEntry) bool {
		return func(b ModEntry) bool { return a.Source == b.Source && a.ProjectID == b.ProjectID }
	}
	for _, e := range done {
		if e.Dependency && slices.ContainsFunc(before.Mods, same(e)) {
			continue
		}
		if i := slices.IndexFunc(mf.Mods, same(e)); i >= 0 {
			mf.Mods[i].Bundle = bundle
		}
	}
	return m.writeManifest(ctx, id, dir, mf)
}

// firstConfig writes a plugin's starting settings, unless it has some.
func (m *Manager) firstConfig(ctx context.Context, id, dir string, c *bundles.Config) error {
	if c == nil {
		return nil
	}
	p := path.Join(dir, c.File)
	if _, err := m.StatFile(ctx, id, p); err == nil {
		return nil
	} else if !errors.Is(err, ErrFileMissing) {
		return err
	}
	return fileErr(m.writeFile(ctx, id, p, []byte(c.Text)))
}

// RemoveBundle removes the plugins a bundle brought. Others that belong to
// it but were installed separately stay. With data, the removed plugins'
// folders (homes, claims and so on) are deleted too.
func (m *Manager) RemoveBundle(ctx context.Context, id, bundle string, data bool) (removed []string, err error) {
	st, err := m.bundle(ctx, id, bundle)
	if err != nil {
		return nil, err
	}
	if data {
		l, err := m.claim(id, "removing plugins")
		if err != nil {
			return nil, err
		}
		defer m.release(l, "")
		if m.isRunning(id) {
			return nil, say.Errorf("%w: stop the server before deleting its plugins' data", ErrState)
		}
	}
	mc, err := m.modContext(ctx, id)
	if err != nil {
		return nil, err
	}
	mf, err := m.readManifest(ctx, id, mc.tm.Dir)
	if err != nil {
		return nil, err
	}
	removed = []string{}
	for _, e := range mf.Mods {
		if e.Bundle != bundle {
			continue
		}
		if err := m.RemoveMod(ctx, id, e.File); err != nil && !errors.Is(err, ErrModNotFound) {
			return removed, err
		}
		removed = append(removed, e.Name)
		i := slices.IndexFunc(st.Plugins, func(p BundlePlugin) bool { return p.Project == e.ProjectID && p.Source == e.Source })
		if !data || i < 0 || len(st.Plugins[i].DataFound) == 0 {
			continue
		}
		var paths []string
		for _, d := range st.Plugins[i].DataFound {
			paths = append(paths, path.Join(mc.tm.Dir, d))
		}
		if err := m.DeleteFiles(ctx, id, paths); err != nil {
			return removed, err
		}
	}
	return removed, nil
}
