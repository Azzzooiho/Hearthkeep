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
// is for, and GeyserMC's Hangar page lags behind (checked 2026-12-21: it
// stopped at 26.2 while the build ran on 26.3). Geyser itself, whose list on
// Modrinth is kept up to date, decides which versions work.
type GeyserMCSource struct {
	Base string
	c    client
}

// NewGeyserMC returns a source; empty addresses mean the public sites.
func NewGeyserMC(base string, c *http.Client) *GeyserMCSource {
	if base == "" {
		base = "https://download.geysermc.org"
	}
	return &GeyserMCSource{Base: strings.TrimRight(base, "/"), c: newClient(c)}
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
	if _, err := s.Project(ctx, projectID); err != nil {
		return nil, err
	}
	if !slices.Contains(t.ModrinthLoaders, "spigot") {
		return []Version{}, nil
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
