// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/gameversion"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
)

// ErrNoVersions means a template has no version list.
var ErrNoVersions = say.New("this template has no version list")

// Versions lists the versions a template can install, newest first.
// flavor is the server type for templates that have one.
func (m *Manager) Versions(ctx context.Context, t *templates.Template, flavor string) (*gameversion.VersionList, error) {
	switch {
	case t.Installer == "minecraft-java" && m.d.Minecraft != nil:
		l, err := m.d.Minecraft.List(ctx, flavor)
		if err != nil {
			return nil, err
		}
		if best := m.popularVersion(ctx, t, flavor, l); best != "" {
			for i := range l.Versions {
				l.Versions[i].Popular = l.Versions[i].ID == best
			}
		}
		return l, nil
	case t.Installer == "minecraft-bedrock" && m.d.Bedrock != nil:
		return m.d.Bedrock.List(ctx)
	case t.Installer == "assettoserver" && m.d.AssettoServer != nil:
		return m.d.AssettoServer.List(ctx)
	case t.Installer == "download" && m.d.Downloads != nil:
		return m.d.Downloads.List(ctx, t.Download)
	}
	return nil, ErrNoVersions
}

// VersionDetails says what installing a version means.
type VersionDetails struct {
	Version string `json:"version"`
	Build   string `json:"build,omitempty"`
	Java    string `json:"java,omitempty"`
	Note    string `json:"note,omitempty"`
}

// VersionDetails looks up one version, or "latest".
func (m *Manager) VersionDetails(ctx context.Context, t *templates.Template, flavor, version string) (VersionDetails, error) {
	switch {
	case t.Installer == "minecraft-java" && m.d.Minecraft != nil:
		res, err := m.d.Minecraft.Resolve(ctx, flavor, version, "")
		if err != nil {
			return VersionDetails{}, err
		}
		return VersionDetails{
			Version: res.MCVersion, Build: res.Build, Note: res.Note,
			Java: strconv.Itoa(minecraft.JavaImageVersion(res.Java)),
		}, nil
	case t.Installer == "minecraft-bedrock" && m.d.Bedrock != nil:
		v, _, err := m.d.Bedrock.Resolve(ctx, version)
		return VersionDetails{Version: v}, err
	case t.Installer == "assettoserver" && m.d.AssettoServer != nil:
		v, err := m.d.AssettoServer.Resolve(ctx, version)
		return VersionDetails{Version: v}, err
	case t.Installer == "download" && m.d.Downloads != nil:
		f, err := m.d.Downloads.Resolve(ctx, t.Download, version)
		return VersionDetails{Version: f.Version}, err
	}
	return VersionDetails{}, ErrNoVersions
}

// popularVersion is a remembered answer; an empty version means it could
// not be worked out.
type popularVersion struct {
	version string
	until   time.Time
}

const (
	popularTTL   = 24 * time.Hour
	popularRetry = 15 * time.Minute
	// popularProbe is how many of the newest stable versions are compared.
	popularProbe = 16
	// popularShare: the newest version with at least this share of the
	// best version's add-ons gets the label, so a slightly older version
	// with a few more add-ons does not win.
	popularShare = 0.85
)

// popularVersion estimates which version most plugins or mods support,
// from how many Modrinth lists for each version. It returns "" for server
// types without add-ons and when Modrinth does not answer in time.
func (m *Manager) popularVersion(ctx context.Context, t *templates.Template, flavor string, l *gameversion.VersionList) string {
	src := m.d.Mods[mods.Modrinth]
	mc, err := modContextFor(store.Instance{}, t, flavor, "")
	if err != nil || src == nil || mc.tm.Modrinth == nil {
		return ""
	}
	key := t.ID + "/" + flavor
	m.mu.Lock()
	p, ok := m.popular[key]
	m.mu.Unlock()
	if ok && time.Now().Before(p.until) {
		return p.version
	}
	var ids []string
	for _, v := range l.Versions {
		if !v.Experimental && v.Unsupported == "" && len(ids) < popularProbe {
			ids = append(ids, v.ID)
		}
	}
	// A visitor who leaves early must not spoil the remembered answer.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 6*time.Second)
	defer cancel()
	totals := make([]int, len(ids))
	var (
		wg     sync.WaitGroup
		failed = make([]bool, len(ids))
		slots  = make(chan struct{}, 4)
	)
	for i, id := range ids {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			target := mc.target
			target.GameVersion = id
			_, n, err := src.Search(ctx, "", target, 0, 1)
			totals[i], failed[i] = n, err != nil
		})
	}
	wg.Wait()
	p = popularVersion{until: time.Now().Add(popularRetry)}
	if !slices.Contains(failed, true) && len(ids) > 0 {
		p.until = time.Now().Add(popularTTL)
		best := slices.Max(totals)
		for i, n := range totals {
			if n > 0 && float64(n) >= popularShare*float64(best) {
				p.version = ids[i]
				break
			}
		}
	}
	m.mu.Lock()
	if m.popular == nil {
		m.popular = map[string]popularVersion{}
	}
	m.popular[key] = p
	m.mu.Unlock()
	return p.version
}
