// SPDX-License-Identifier: AGPL-3.0-or-later

// Package mods finds mods and plugins on Modrinth, Hangar and CurseForge.
// It only talks to those sites; the instances package downloads the files
// into a server and keeps track of what is installed.
package mods

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/version"
)

// Source names.
const (
	Modrinth   = "modrinth"
	Hangar     = "hangar"
	CurseForge = "curseforge"
)

// ErrNoKey means CurseForge was asked for without an API key.
var ErrNoKey = say.New("CurseForge needs an API key: an administrator can add one under Settings")

// ErrNotFound means the site does not know the project or version.
var ErrNotFound = say.New("not found")

// Project is a mod or plugin as a site lists it.
type Project struct {
	Source    string `json:"source"`
	ID        string `json:"id"`
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	Summary   string `json:"summary"`
	Author    string `json:"author,omitempty"`
	IconURL   string `json:"iconUrl,omitempty"`
	PageURL   string `json:"pageUrl,omitempty"`
	Downloads int64  `json:"downloads"`
}

// File is a version's downloadable file. At least one checksum is set
// for files the panel downloads.
type File struct {
	URL    string `json:"-"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA1   string `json:"-"`
	SHA256 string `json:"-"`
	SHA512 string `json:"-"`
}

// Dependency is another project a version needs.
type Dependency struct {
	ProjectID string `json:"projectId"`
	Required  bool   `json:"required"`
}

// Version is one release of a project.
type Version struct {
	Source    string       `json:"source"`
	ProjectID string       `json:"projectId"`
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Channel   string       `json:"channel"` // release, beta or alpha
	Published time.Time    `json:"published"`
	File      File         `json:"file"`
	Deps      []Dependency `json:"dependencies,omitempty"`
	// Unavailable says why the panel cannot download this version, e.g.
	// a CurseForge author who does not allow downloads by other programs.
	Unavailable string `json:"unavailable,omitempty"`
}

// Target is what a server can load: the game version and, per site, the
// kind of project and loader. It comes from the template's mods section
// and what is installed.
type Target struct {
	GameVersion string
	// Modrinth: project type (mod, plugin, datapack) and loaders.
	ModrinthType    string
	ModrinthLoaders []string
	// Hangar: the platform, e.g. PAPER.
	HangarPlatform string
	// CurseForge: class (6 mods, 5 Bukkit plugins) and mod loader type.
	CurseForgeGame   int
	CurseForgeClass  int
	CurseForgeLoader int
}

// Source is one site.
type Source interface {
	Name() string
	// Search finds projects that fit t; total is the number of matches.
	Search(ctx context.Context, query string, t Target, offset, limit int) (projects []Project, total int, err error)
	// Project looks one project up by ID.
	Project(ctx context.Context, id string) (Project, error)
	// Versions lists the project's versions that fit t, newest first.
	Versions(ctx context.Context, projectID string, t Target) ([]Version, error)
}

// client does the HTTP work for every source.
type client struct {
	http *http.Client
}

func newClient(c *http.Client) client {
	if c == nil {
		c = &http.Client{Timeout: 30 * time.Second}
	}
	return client{http: c}
}

// userAgent names the panel, as Modrinth asks of API users.
func userAgent() string { return version.UserAgent() + " (self-hosted game server panel)" }

// maxResponse bounds an API response.
const maxResponse = 8 << 20

// getJSON sends req and decodes a JSON answer into out. 404 is ErrNotFound.
func (c client) do(req *http.Request, out any) error {
	req.Header.Set("User-Agent", userAgent())
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return err
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized:
		return say.Errorf("%s refused the request (HTTP %d); for CurseForge, check the API key", req.URL.Host, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("%s answered HTTP %d", req.URL.Host, resp.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return say.Errorf("unexpected answer from %s: %w", req.URL.Host, err)
	}
	return nil
}

func (c client) get(ctx context.Context, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	return c.do(req, out)
}

// newestFirst sorts versions by publication date, newest first.
func newestFirst(vs []Version) {
	sort.SliceStable(vs, func(i, j int) bool { return vs[i].Published.After(vs[j].Published) })
}

// Latest returns the newest release in vs, or the newest of any channel
// when there is no release.
func Latest(vs []Version) (Version, bool) {
	for _, v := range vs {
		if v.Channel == "release" && v.Unavailable == "" {
			return v, true
		}
	}
	for _, v := range vs {
		if v.Unavailable == "" {
			return v, true
		}
	}
	return Version{}, false
}
