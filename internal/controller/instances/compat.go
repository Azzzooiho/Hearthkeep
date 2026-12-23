// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// Changing the game version of an installed server: what would happen to
// its plugins, mods and worlds, and a confirmation tied to that answer.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
)

// Version change errors.
var (
	// ErrNeedsConfirm means an update would move the server to another
	// version or type without anyone having seen what that does.
	ErrNeedsConfirm = say.New("this changes the server's version, so check it and confirm first")
	// ErrCheckOutdated means the confirmed summary is no longer what would
	// happen.
	ErrCheckOutdated = say.New("something changed since you checked; look at the new summary and confirm again")
	// ErrDowngrade means an older version was asked for without accepting
	// the risk to worlds.
	ErrDowngrade = say.New("this is an older version: worlds usually cannot be opened by an older version, so confirm the downgrade too")
)

// ModStatus is what a version change means for one plugin or mod.
type ModStatus string

// Mod statuses.
const (
	// ModWorks: the installed file is listed for the new version.
	ModWorks ModStatus = "works"
	// ModUpdateAvailable: another file for the new version is installed with it.
	ModUpdateAvailable ModStatus = "update"
	// ModNew: another mod's update needs it, so it is added.
	ModNew ModStatus = "new"
	// ModMissing: nothing fits the new version; it is turned off.
	ModMissing ModStatus = "missing"
	// ModUnknown: the panel cannot tell; the file stays as it is.
	ModUnknown ModStatus = "unknown"
	// ModUnused: the new server type does not load it; the file stays.
	ModUnused ModStatus = "unused"
)

// ModCheck is one plugin or mod in a version check.
type ModCheck struct {
	Name    string    `json:"name"`
	File    string    `json:"file,omitempty" doc:"The installed file; empty for one that is added"`
	Status  ModStatus `json:"status" enum:"works,update,new,missing,unknown,unused"`
	Enabled bool      `json:"enabled"`
	Current string    `json:"current,omitempty" doc:"Installed version"`
	Latest  string    `json:"latest,omitempty" doc:"Version that would be installed"`
	Reason  string    `json:"reason,omitempty"`

	entry  ModEntry      // what is installed; zero for an added one
	target *mods.Version // what to install
	deps   []mods.Dependency
}

// VersionRef is a server type with a version.
type VersionRef struct {
	Flavor     string `json:"flavor,omitempty"`
	FlavorName string `json:"flavorName,omitempty"`
	Version    string `json:"version"`
	Build      string `json:"build,omitempty"`
}

// VersionCheck is what changing the version would do.
type VersionCheck struct {
	From VersionRef `json:"from"`
	To   VersionRef `json:"to"`
	Java string     `json:"java,omitempty" doc:"Java version it runs on, picked automatically"`
	// Asked is the version as asked for, such as latest.
	Asked string `json:"asked" doc:"The version asked for, such as latest; send it back to change the version"`
	// Changes is false when only a newer build of the same version would
	// be installed.
	Changes   bool       `json:"changes"`
	Downgrade bool       `json:"downgrade" doc:"Older than what is installed: worlds usually do not open in it"`
	ModsLabel string     `json:"modsLabel,omitempty" doc:"What this server's add-ons are called, e.g. Plugins"`
	Mods      []ModCheck `json:"mods"`
	Notes     []string   `json:"notes" doc:"Other things to know before confirming"`
	Confirm   string     `json:"confirm" doc:"Send this back to change the version exactly as described"`

	vals templates.Values
	dir  string // the folder of the mods that are checked
}

func minecraftRequest(vals templates.Values) minecraft.Request {
	return minecraft.Request{
		Flavor:        templates.Format(vals["flavor"]),
		Version:       templates.Format(vals["version"]),
		LoaderVersion: templates.Format(vals["loader_version"]),
	}
}

// pinned is what an installed Minecraft server runs now, to get newer
// builds of the same version. nil for other games, which only have one
// line of versions.
func pinned(in store.Instance, t *templates.Template) *minecraft.Request {
	if t.Installer != "minecraft-java" || in.Install["version"] == "" {
		return nil
	}
	p := &minecraft.Request{Flavor: in.Install["flavor"], Version: in.Install["version"]}
	// A loader chosen by hand stays; it was picked for this version.
	if l := installedValue(in, "loader_version"); l != "" && l == templates.Format(in.Settings["loader_version"]) {
		p.LoaderVersion = l
	}
	return p
}

// hasWorldVersions says whether an older version of the game cannot open
// newer worlds.
func hasWorldVersions(t *templates.Template) bool {
	return t.Installer == "minecraft-java" || t.Installer == "minecraft-bedrock"
}

func (m *Manager) olderVersion(ctx context.Context, t *templates.Template, a, b string) bool {
	if t.Installer == "minecraft-java" {
		return m.d.Minecraft.Older(ctx, a, b)
	}
	return a != b && minecraft.CompareVersions(a, b) < 0
}

// guardVersion refuses an update that would change the version without a
// confirmed check. Games without plugins may move forward on their own.
func (m *Manager) guardVersion(ctx context.Context, in store.Instance, t *templates.Template) error {
	if !hasWorldVersions(t) || in.Install["version"] == "" {
		return nil
	}
	if in.Install[installKeyModpack] != "" {
		s := t.WithDefaults(in.Settings)
		if templates.Format(s["flavor"]) != in.Install["flavor"] || templates.Format(s["version"]) != in.Install["version"] {
			return ErrModpackVersion
		}
		return nil
	}
	req := minecraftRequest(t.WithDefaults(in.Settings))
	var to, name string
	if t.Installer == "minecraft-java" {
		if m.d.Minecraft == nil {
			return nil
		}
		res, err := m.d.Minecraft.Resolve(ctx, req.Flavor, req.Version, req.LoaderVersion)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrAgent, err)
		}
		if res.Flavor == in.Install["flavor"] && res.MCVersion == in.Install["version"] {
			return nil
		}
		to, name = res.MCVersion, minecraft.FlavorName(res.Flavor)+" "
	} else {
		if m.d.Bedrock == nil {
			return nil
		}
		v, _, err := m.d.Bedrock.Resolve(ctx, req.Version)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrAgent, err)
		}
		if !m.olderVersion(ctx, t, v, in.Install["version"]) {
			return nil
		}
		to = v
	}
	return fmt.Errorf("%w (from %s to %s%s)", ErrNeedsConfirm, in.Install["version"], name, to)
}

// CheckVersion works out what changing an installed server to a version
// ("latest" or a number) and server type would do. It changes nothing. An
// empty flavor keeps the server type; an empty version means what the
// settings ask for.
func (m *Manager) CheckVersion(ctx context.Context, id, flavor, version string) (*VersionCheck, error) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	if !HasVersions(t) {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, ErrNoVersions)
	}
	if in.InstallState != store.InstallInstalled || in.Install["version"] == "" {
		return nil, say.Errorf("%w: install the server first", ErrState)
	}
	if in.Install[installKeyModpack] != "" {
		return nil, ErrModpackVersion
	}
	old := t.WithDefaults(in.Settings)
	if version == "" {
		version = templates.Format(old["version"])
		if flavor == "" {
			flavor = templates.Format(old["flavor"])
		}
	}
	changes := map[string]any{"version": version}
	if t.SettingByKey("flavor") != nil {
		if flavor == "" {
			flavor = in.Install["flavor"]
		}
		changes["flavor"] = flavor
	}
	vals, err := t.Apply(old, changes)
	if err != nil {
		return nil, errors.Join(ErrInvalid, err)
	}
	loader := ""
	if p := pinned(in, t); p != nil && flavor == in.Install["flavor"] && version == in.Install["version"] {
		loader = p.LoaderVersion
	}
	c := &VersionCheck{
		From: VersionRef{Version: in.Install["version"], Build: in.Install["build"], Flavor: in.Install["flavor"]},
		Mods: []ModCheck{}, Notes: []string{}, vals: vals,
	}
	d, err := m.VersionDetails(ctx, t, flavor, version)
	switch {
	case errors.Is(err, minecraft.ErrNotFound):
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrAgent, err)
	}
	c.Asked = version
	c.To = VersionRef{Version: d.Version, Build: d.Build, Flavor: flavor}
	c.Java = d.Java
	if d.Note != "" {
		c.Notes = append(c.Notes, d.Note)
	}
	if flavor != "" {
		c.From.FlavorName, c.To.FlavorName = minecraft.FlavorName(c.From.Flavor), minecraft.FlavorName(c.To.Flavor)
	}
	c.Changes = c.From.Version != c.To.Version || c.From.Flavor != c.To.Flavor
	c.Downgrade = hasWorldVersions(t) && m.olderVersion(ctx, t, c.To.Version, c.From.Version)
	if t.SettingByKey("loader_version") != nil {
		if !c.Changes && loader == "" {
			if p := pinned(in, t); p != nil {
				loader = p.LoaderVersion
			}
		}
		vals["loader_version"] = loader
	}
	if c.Changes && len(t.Mods) > 0 {
		if err := m.checkMods(ctx, in, t, c); err != nil {
			return nil, err
		}
		c.Notes = append(c.Notes, worldNotes(c)...)
	}
	c.Confirm = c.token(in, version)
	return c, nil
}

// worldNotes warns about worlds when the server type changes.
func worldNotes(c *VersionCheck) []string {
	var out []string
	bukkit := func(f string) bool { return f == "paper" || f == "purpur" }
	if bukkit(c.From.Flavor) && !bukkit(c.To.Flavor) {
		out = append(out, c.From.FlavorName+" can keep the Nether and the End in folders of their own. "+c.To.FlavorName+
			" may not find them there and start fresh ones. The backup made first still has them.")
	}
	loses := slices.ContainsFunc(c.Mods, func(mc ModCheck) bool {
		return mc.Enabled && (mc.Status == ModMissing || mc.Status == ModUnused)
	})
	if loses && !bukkit(c.From.Flavor) {
		out = append(out, "Blocks and items from mods that are no longer loaded disappear from the world.")
	}
	return out
}

// checkMods fills in c.Mods.
func (m *Manager) checkMods(ctx context.Context, in store.Instance, t *templates.Template, c *VersionCheck) error {
	oldMC, err := modContextFor(in, t, c.From.Flavor, c.From.Version)
	if errors.Is(err, ErrNoMods) {
		return nil // nothing the panel knows of is loaded today
	}
	if err != nil {
		return err
	}
	c.ModsLabel, c.dir = oldMC.tm.Label, oldMC.tm.Dir
	_, installed, err := m.Mods(ctx, in.ID)
	if err != nil {
		return err
	}
	for _, im := range installed {
		if im.Missing {
			continue
		}
		c.Mods = append(c.Mods, ModCheck{Name: im.Name, File: im.File, Current: im.Version, Enabled: im.Enabled, entry: im.ModEntry})
	}
	newMC, err := modContextFor(in, t, c.To.Flavor, c.To.Version)
	if err != nil || newMC.tm.Dir != oldMC.tm.Dir {
		for i := range c.Mods {
			c.Mods[i].Status = ModUnused
			c.Mods[i].Reason = c.To.FlavorName + " does not load it. The file stays where it is."
		}
		return nil
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 6)
	for i := range c.Mods {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			m.checkMod(ctx, newMC, &c.Mods[i])
		})
	}
	wg.Wait()
	m.checkDeps(ctx, newMC, c)
	if c.Downgrade {
		// Nobody is still going to publish for an older version.
		for i := range c.Mods {
			c.Mods[i].Reason = strings.Replace(c.Mods[i].Reason, " yet.", ".", 1)
		}
	}
	return nil
}

func (m *Manager) checkMod(ctx context.Context, mc modContext, c *ModCheck) {
	if isCropsJar(c.File) {
		c.Status, c.Reason = checkCrops(mc.target.GameVersion)
		return
	}
	if c.entry.Source == "" {
		c.Status, c.Reason = ModUnknown, "Added by hand, so the panel cannot look it up."
		return
	}
	src, err := m.modSource(mc, c.entry.Source)
	if err != nil {
		c.Status, c.Reason = ModUnknown, "Its site has nothing for this server type."
		return
	}
	vs, err := src.Versions(ctx, c.entry.ProjectID, mc.target)
	if err != nil && !errors.Is(err, mods.ErrNotFound) {
		c.Status, c.Reason = ModUnknown, "Could not look it up: "+err.Error()
		return
	}
	if i := slices.IndexFunc(vs, func(v mods.Version) bool { return v.ID == c.entry.VersionID }); i >= 0 {
		c.Status, c.deps = ModWorks, vs[i].Deps
		return
	}
	v, ok := mods.Latest(vs)
	if !ok {
		c.Status, c.Reason = ModMissing, "No version for "+mc.target.GameVersion+" yet."
		if len(vs) > 0 {
			c.Reason = "The panel cannot download the version for " + mc.target.GameVersion + ": " + vs[0].Unavailable
		}
		return
	}
	if err := errors.Join(safeModFile(v.File.Name), checkModURL(v.File.URL)); err != nil {
		c.Status, c.Reason = ModMissing, "The panel refuses its download: "+err.Error()
		return
	}
	c.Status, c.Latest, c.target, c.deps = ModUpdateAvailable, v.Name, &v, v.Deps
}

// maxNewDeps bounds how many mods an update may pull in.
const maxNewDeps = 30

// checkDeps adds what the updates newly need, and marks mods whose needs
// cannot be met.
func (m *Manager) checkDeps(ctx context.Context, mc modContext, c *VersionCheck) {
	find := func(source, project string) *ModCheck {
		for i := range c.Mods {
			if e := c.Mods[i].entry; e.Source == source && e.ProjectID == project {
				return &c.Mods[i]
			}
		}
		return nil
	}
	added := 0
	for i := 0; i < len(c.Mods); i++ { // c.Mods grows
		if c.Mods[i].target == nil {
			continue
		}
		for _, d := range c.Mods[i].deps {
			source := c.Mods[i].entry.Source
			if !d.Required || find(source, d.ProjectID) != nil {
				continue
			}
			n := ModCheck{Name: d.ProjectID, Enabled: c.Mods[i].Enabled, entry: ModEntry{Source: source, ProjectID: d.ProjectID, Dependency: true}}
			if src, err := m.modSource(mc, source); err == nil && added < maxNewDeps {
				if p, err := src.Project(ctx, d.ProjectID); err == nil {
					n.Name, n.entry.Name, n.entry.PageURL = p.Name, p.Name, p.PageURL
				}
			}
			added++
			if added <= maxNewDeps {
				m.checkMod(ctx, mc, &n)
			}
			if n.Status == ModUpdateAvailable {
				n.Status, n.Reason = ModNew, "Needed by "+c.Mods[i].Name+"."
			} else {
				n.Status = ModMissing
			}
			c.Mods = append(c.Mods, n)
		}
	}
	// A mod without something it needs does not load either.
	for changed := true; changed; {
		changed = false
		for i := range c.Mods {
			mod := &c.Mods[i]
			if mod.Status == ModMissing || mod.Status == ModUnknown {
				continue
			}
			for _, d := range mod.deps {
				if need := find(mod.entry.Source, d.ProjectID); d.Required && need != nil && need.Status == ModMissing {
					mod.Status, mod.Latest, mod.target = ModMissing, "", nil
					mod.Reason = "It needs " + need.Name + ", which has no version for " + mc.target.GameVersion + " yet."
					changed = true
					break
				}
			}
		}
	}
	// Drop added mods that nothing needs any more, or that do not exist:
	// they are not something the user has.
	for {
		cur := slices.Clone(c.Mods)
		c.Mods = slices.DeleteFunc(c.Mods, func(mod ModCheck) bool {
			return mod.File == "" && (mod.Status == ModMissing || !neededBy(cur, mod.entry))
		})
		if len(c.Mods) == len(cur) {
			return
		}
	}
}

// neededBy reports whether something that gets installed needs e.
func neededBy(list []ModCheck, e ModEntry) bool {
	return slices.ContainsFunc(list, func(o ModCheck) bool {
		return o.target != nil && o.entry.Source == e.Source &&
			slices.ContainsFunc(o.deps, func(d mods.Dependency) bool { return d.Required && d.ProjectID == e.ProjectID })
	})
}

// token ties a confirmation to this exact summary: the same server, the
// same versions, and the same outcome for every mod. New server builds of
// the same version do not change it.
func (c *VersionCheck) token(in store.Instance, asked string) string {
	parts := []string{in.ID, c.From.Flavor, c.From.Version, c.To.Flavor, c.To.Version, asked, strconv.FormatBool(c.Downgrade)}
	for _, mod := range c.Mods {
		id := ""
		if mod.target != nil {
			id = mod.target.ID
		}
		parts = append(parts, mod.entry.Source, mod.entry.ProjectID, mod.File, mod.entry.VersionID, string(mod.Status), strconv.FormatBool(mod.Enabled), id)
	}
	b, _ := json.Marshal(parts)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

// ChangeRequest asks for a version change that was checked before.
type ChangeRequest struct {
	Flavor  string
	Version string
	// Confirm is the check's token.
	Confirm string
	// AcceptDowngrade accepts that worlds may not open in an older version.
	AcceptDowngrade bool
	By              string
}

// ChangeVersion moves a stopped server to another version or server type
// together with its plugins, as the confirmed check described: updates are
// installed and what has no version yet is turned off. If anything fails,
// the server and its plugins go back to how they were. It runs in the
// background.
func (m *Manager) ChangeVersion(ctx context.Context, id string, req ChangeRequest) (*VersionCheck, error) {
	c, err := m.CheckVersion(ctx, id, req.Flavor, req.Version)
	if err != nil {
		return nil, err
	}
	if req.Confirm != c.Confirm {
		return nil, ErrCheckOutdated
	}
	if c.Downgrade && !req.AcceptDowngrade {
		return nil, ErrDowngrade
	}
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	return c, m.installOp(ctx, in, t, installPlan{change: &versionChange{check: c, by: req.By}})
}

// describe is the console's summary of a change.
func (c *VersionCheck) describe() string {
	name := func(r VersionRef) string { return strings.TrimSpace(r.FlavorName + " " + r.Version) }
	s := "Changing from " + name(c.From) + " to " + name(c.To) + "."
	n := map[ModStatus]int{}
	for _, mod := range c.Mods {
		n[mod.Status]++
	}
	if k := n[ModUpdateAvailable] + n[ModNew]; k > 0 {
		s += fmt.Sprintf(" %d %s to download.", k, strings.ToLower(c.ModsLabel))
	}
	return s
}
