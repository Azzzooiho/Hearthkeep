// SPDX-License-Identifier: AGPL-3.0-or-later

package mods

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// GeyserMC is GeyserMC's own download site, the only place that offers
// Floodgate for Paper. It is used by the panel itself, not for searching.
const GeyserMC = "geysermc"

// GeyserMCSource is https://download.geysermc.org. Projects are "geyser"
// and "floodgate". Its answers do not say which Minecraft versions a build
// is for; Hangar, where GeyserMC lists the same downloads, does.
type GeyserMCSource struct {
	Base   string
	Hangar string
	c      client
}

// NewGeyserMC returns a source; empty addresses mean the public sites.
func NewGeyserMC(base, hangar string, c *http.Client) *GeyserMCSource {
	if base == "" {
		base = "https://download.geysermc.org"
	}
	if hangar == "" {
		hangar = "https://hangar.papermc.io"
	}
	return &GeyserMCSource{Base: strings.TrimRight(base, "/"), Hangar: strings.TrimRight(hangar, "/"), c: newClient(c)}
}

// Name implements Source.
func (s *GeyserMCSource) Name() string { return GeyserMC }

// Search implements Source; there is nothing to search.
func (s *GeyserMCSource) Search(context.Context, string, Target, int, int) ([]Project, int, error) {
	return nil, 0, nil
}

// Project implements Source.
func (s *GeyserMCSource) Project(_ context.Context, id string) (Project, error) {
	names := map[string]string{"geyser": "Geyser", "floodgate": "Floodgate"}
	if names[id] == "" {
		return Project{}, ErrNotFound
	}
	return Project{Source: GeyserMC, ID: id, Slug: id, Name: names[id], Author: "GeyserMC", PageURL: "https://geysermc.org/download/?project=" + id}, nil
}

type geyserBuild struct {
	Version   string    `json:"version"`
	Build     int       `json:"build"`
	Time      time.Time `json:"time"`
	Channel   string    `json:"channel"`
	Downloads map[string]struct {
		Name   string `json:"name"`
		SHA256 string `json:"sha256"`
	} `json:"downloads"`
}

// Versions implements Source. Only builds for Bukkit-style servers (Paper,
// Purpur) are offered; mods for Fabric and NeoForge are on Modrinth.
func (s *GeyserMCSource) Versions(ctx context.Context, projectID string, t Target) ([]Version, error) {
	p, err := s.Project(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(t.ModrinthLoaders, "spigot") {
		return []Version{}, nil
	}
	fits, err := s.fits(ctx, p.Name, t.GameVersion)
	if err != nil || !fits {
		return []Version{}, err
	}
	base := s.Base + "/v2/projects/" + url.PathEscape(projectID) + "/versions/"
	var latest geyserBuild
	if err := s.c.get(ctx, base+"latest/builds/latest", &latest); err != nil {
		return nil, err
	}
	d, ok := latest.Downloads["spigot"]
	if !ok || latest.Version == "" || d.SHA256 == "" {
		return []Version{}, nil
	}
	name := func(b int) string { return latest.Version + "-b" + strconv.Itoa(b) }
	out := []Version{{
		Source: GeyserMC, ProjectID: projectID, ID: name(latest.Build), Name: name(latest.Build), Channel: "release", Published: latest.Time,
		File: File{
			URL:  base + url.PathEscape(latest.Version) + "/builds/" + strconv.Itoa(latest.Build) + "/downloads/spigot",
			Name: d.Name, SHA256: strings.ToLower(d.SHA256),
		},
	}}
	// Older builds still work; list them so an installed one is recognised.
	var all struct {
		Builds []int `json:"builds"`
	}
	if err := s.c.get(ctx, base+url.PathEscape(latest.Version), &all); err != nil {
		return nil, err
	}
	for _, b := range slices.Backward(all.Builds) {
		if b != latest.Build {
			out = append(out, Version{Source: GeyserMC, ProjectID: projectID, ID: name(b), Name: name(b), Channel: "release", Unavailable: "a newer build replaces it"})
		}
	}
	return out, nil
}

// fits asks Hangar whether the project is listed for a Minecraft version.
func (s *GeyserMCSource) fits(ctx context.Context, slug, game string) (bool, error) {
	if game == "" {
		return true, nil
	}
	var out struct {
		Result []struct {
			Platforms map[string][]string `json:"platformDependencies"`
		} `json:"result"`
	}
	if err := s.c.get(ctx, s.Hangar+"/api/v1/projects/"+url.PathEscape(slug)+"/versions?limit=5&platform=PAPER", &out); err != nil {
		return false, err
	}
	for _, r := range out.Result {
		if slices.Contains(r.Platforms["PAPER"], game) {
			return true, nil
		}
	}
	return false, nil
}
