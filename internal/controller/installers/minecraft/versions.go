// SPDX-License-Identifier: AGPL-3.0-or-later

package minecraft

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/gameversion"
)

// firstServer is the oldest release Mojang's manifest has a server
// download for (checked December 2026: 1.2.4 lists only the client, 1.2.5
// client and server).
const firstServer = "1.2.5"

// paperProbe is how many of the newest Paper versions are checked for a
// stable build. Experimental builds only exist for new versions.
const paperProbe = 6

// usableID matches the versions the version setting accepts. A few old
// test versions have names with spaces ("1.14 Pre-Release 5").
var usableID = regexp.MustCompile(`^[0-9][0-9a-z.\-]*$`)

// Group is the major release a version belongs to: 1.21 for 1.21.4 and
// 1.21-rc1, 26.4 for 26.4.1. Old weekly snapshots (25w14a) name none.
func Group(id string) string {
	num, _, _ := strings.Cut(id, "-")
	parts := strings.Split(num, ".")
	if len(parts) < 2 {
		return "Snapshots"
	}
	return parts[0] + "." + parts[1]
}

// List describes the versions a server type offers, newest first. Releases
// the type does not support are included with the reason.
func (r *Resolver) List(ctx context.Context, flavor string) (*gameversion.VersionList, error) {
	m, err := r.mojang(ctx)
	if err != nil {
		return nil, err
	}
	// supported maps a version to whether it is experimental for the type.
	supported, latest, err := r.supported(ctx, flavor, m)
	if err != nil {
		return nil, err
	}
	out := &gameversion.VersionList{Latest: latest}
	listed := map[string]bool{}
	for _, v := range m.Versions {
		if v.Type != "release" && v.Type != "snapshot" {
			continue // old_alpha and old_beta have no servers
		}
		if !usableID.MatchString(v.ID) {
			continue
		}
		listed[v.ID] = true
		exp, ok := supported[v.ID]
		e := gameversion.GameVersion{ID: v.ID, Group: Group(v.ID), Experimental: exp || v.Type == "snapshot"}
		if !ok {
			if v.Type == "snapshot" {
				continue
			}
			e.Unsupported = unsupportedReason(flavor, v.ID, latest)
		}
		out.Versions = append(out.Versions, e)
	}
	// Versions the manifest does not know go before the first older release.
	var extra []string
	for id := range supported {
		if !listed[id] && usableID.MatchString(id) {
			extra = append(extra, id)
		}
	}
	slices.SortFunc(extra, func(a, b string) int { return CompareVersions(b, a) })
	for _, id := range extra {
		at := slices.IndexFunc(out.Versions, func(v gameversion.GameVersion) bool {
			return !strings.Contains(v.ID, "w") && CompareVersions(v.ID, id) < 0
		})
		if at < 0 {
			at = len(out.Versions)
		}
		out.Versions = slices.Insert(out.Versions, at, gameversion.GameVersion{ID: id, Group: Group(id), Experimental: supported[id] || strings.Contains(id, "-")})
	}
	return out, nil
}

func unsupportedReason(flavor, id, latest string) string {
	name := flavorNames[flavor]
	switch {
	case flavor == "vanilla":
		return "Mojang offers no server download for this version."
	case latest != "" && CompareVersions(id, latest) > 0:
		return name + " does not support this version yet."
	default:
		return name + " was never released for this version."
	}
}

// supported returns the versions a server type has builds for, with
// whether they are experimental, and what "latest" stands for.
func (r *Resolver) supported(ctx context.Context, flavor string, m *mojangManifest) (map[string]bool, string, error) {
	out := map[string]bool{}
	switch flavor {
	case "vanilla":
		for _, v := range m.Versions {
			// Snapshot IDs do not compare; all of them are newer than 1.2.5
			// or lack a server, which the install reports.
			if v.Type == "snapshot" || v.Type == "release" && CompareVersions(v.ID, firstServer) >= 0 {
				out[v.ID] = v.Type == "snapshot"
			}
		}
		return out, m.Latest.Release, nil
	case "paper":
		vs, err := r.Versions(ctx, flavor)
		if err != nil {
			return nil, "", err
		}
		latest := ""
		for i, v := range vs {
			out[v] = false
			if i >= paperProbe {
				continue
			}
			b, err := r.paperBuild(ctx, v)
			if err != nil {
				return nil, "", err
			}
			if out[v] = !stableChannel(b.Channel); !out[v] && latest == "" {
				latest = v
			}
		}
		return out, latest, nil
	case "fabric":
		var games []fabricVersion
		if err := r.getJSON(ctx, r.EP.Fabric+"/v2/versions/game", &games); err != nil {
			return nil, "", err
		}
		for _, g := range games {
			out[g.Version] = !g.Stable
		}
		return out, newestStable(games), nil
	case "neoforge":
		vs, err := r.mavenVersions(ctx, r.EP.NeoForgeMaven+"/net/neoforged/neoforge/maven-metadata.xml")
		if err != nil {
			return nil, "", err
		}
		out["1.20.1"] = false
		var stable []string
		for _, v := range vs {
			mc, rel, beta, ok := NeoForgeMinecraft(v)
			switch {
			case !ok:
			case rel:
				out[mc] = false
				stable = append(stable, mc)
			case beta:
				if _, seen := out[mc]; !seen {
					out[mc] = true
				}
			}
		}
		return out, newest(stable), nil
	case "purpur", "forge":
		vs, err := r.Versions(ctx, flavor)
		if err != nil {
			return nil, "", err
		}
		for _, v := range vs {
			out[v] = false
		}
		return out, newest(vs), nil
	}
	return nil, "", say.Errorf("unknown server type %q", flavor)
}

// Older reports whether Minecraft version a came out before b, by Mojang's
// release order where both are known.
func (r *Resolver) Older(ctx context.Context, a, b string) bool {
	if a == b {
		return false
	}
	if m, err := r.mojang(ctx); err == nil {
		ia, ib := -1, -1
		for i, v := range m.Versions {
			switch v.ID {
			case a:
				ia = i
			case b:
				ib = i
			}
		}
		if ia >= 0 && ib >= 0 {
			return ia > ib // the manifest is newest first
		}
	}
	return CompareVersions(a, b) < 0
}
