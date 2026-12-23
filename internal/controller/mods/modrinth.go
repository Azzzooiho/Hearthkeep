// SPDX-License-Identifier: AGPL-3.0-or-later

package mods

// Modrinth's API v2 (https://docs.modrinth.com/api/), checked against
// live answers in December 2026:
//   - GET /v2/search?query=&facets=&offset=&limit= answers {hits: [{project_id,
//     slug, title, description, author, icon_url, downloads}], total_hits}.
//     facets is a JSON array of OR-groups, e.g. [["project_type:mod"],
//     ["categories:fabric"],["versions:1.21.1"]]; loaders are categories.
//   - GET /v2/project/{id} answers {id, slug, title, description, icon_url,
//     downloads, project_type}.
//   - GET /v2/project/{id}/version?loaders=[..]&game_versions=[..] answers
//     [{id, project_id, name, version_number, version_type, date_published,
//     files: [{url, filename, size, primary, hashes: {sha1, sha512}}],
//     dependencies: [{project_id, version_id, dependency_type}]}].
//   - Loader names (GET /v2/tag/loader): fabric, forge, neoforge, quilt for
//     mods; paper, purpur, spigot, bukkit, folia for plugins.
//   - Modrinth asks API users for a User-Agent that names the program.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ModrinthSource is Modrinth.
type ModrinthSource struct {
	Base string // https://api.modrinth.com
	c    client
}

// NewModrinth returns a source for base (empty means the public API).
func NewModrinth(base string, c *http.Client) *ModrinthSource {
	if base == "" {
		base = "https://api.modrinth.com"
	}
	return &ModrinthSource{Base: strings.TrimRight(base, "/"), c: newClient(c)}
}

// Name implements Source.
func (s *ModrinthSource) Name() string { return Modrinth }

func jsonList(vals []string) string {
	b, _ := json.Marshal(vals)
	return string(b)
}

// Search implements Source.
func (s *ModrinthSource) Search(ctx context.Context, query string, t Target, offset, limit int) ([]Project, int, error) {
	facets := [][]string{{"project_type:" + t.ModrinthType}}
	if len(t.ModrinthLoaders) > 0 {
		var g []string
		for _, l := range t.ModrinthLoaders {
			g = append(g, "categories:"+l)
		}
		facets = append(facets, g)
	}
	if t.GameVersion != "" {
		facets = append(facets, []string{"versions:" + t.GameVersion})
	}
	// Leave out mods that only run in the game, not on a server.
	facets = append(facets, []string{"server_side:required", "server_side:optional"})
	fb, _ := json.Marshal(facets)
	q := url.Values{
		"query":  {query},
		"facets": {string(fb)},
		"offset": {strconv.Itoa(offset)},
		"limit":  {strconv.Itoa(limit)},
	}
	if query == "" {
		q.Set("index", "downloads")
	}
	var out struct {
		Hits []struct {
			ProjectID   string `json:"project_id"`
			Slug        string `json:"slug"`
			Title       string `json:"title"`
			Description string `json:"description"`
			Author      string `json:"author"`
			IconURL     string `json:"icon_url"`
			Downloads   int64  `json:"downloads"`
			ProjectType string `json:"project_type"`
		} `json:"hits"`
		Total int `json:"total_hits"`
	}
	if err := s.c.get(ctx, s.Base+"/v2/search?"+q.Encode(), &out); err != nil {
		return nil, 0, err
	}
	ps := make([]Project, 0, len(out.Hits))
	for _, h := range out.Hits {
		ps = append(ps, Project{
			Source: Modrinth, ID: h.ProjectID, Slug: h.Slug, Name: h.Title, Summary: h.Description,
			Author: h.Author, IconURL: h.IconURL, Downloads: h.Downloads,
			PageURL: "https://modrinth.com/" + h.ProjectType + "/" + h.Slug,
		})
	}
	return ps, out.Total, nil
}

// Project implements Source.
func (s *ModrinthSource) Project(ctx context.Context, id string) (Project, error) {
	var p struct {
		ID          string `json:"id"`
		Slug        string `json:"slug"`
		Title       string `json:"title"`
		Description string `json:"description"`
		IconURL     string `json:"icon_url"`
		Downloads   int64  `json:"downloads"`
		ProjectType string `json:"project_type"`
	}
	if err := s.c.get(ctx, s.Base+"/v2/project/"+url.PathEscape(id), &p); err != nil {
		return Project{}, err
	}
	return Project{
		Source: Modrinth, ID: p.ID, Slug: p.Slug, Name: p.Title, Summary: p.Description,
		IconURL: p.IconURL, Downloads: p.Downloads, PageURL: "https://modrinth.com/" + p.ProjectType + "/" + p.Slug,
	}, nil
}

// Versions implements Source.
func (s *ModrinthSource) Versions(ctx context.Context, projectID string, t Target) ([]Version, error) {
	q := url.Values{}
	if len(t.ModrinthLoaders) > 0 {
		q.Set("loaders", jsonList(t.ModrinthLoaders))
	}
	if t.GameVersion != "" {
		q.Set("game_versions", jsonList([]string{t.GameVersion}))
	}
	var raw []modrinthVersion
	if err := s.c.get(ctx, s.Base+"/v2/project/"+url.PathEscape(projectID)+"/version?"+q.Encode(), &raw); err != nil {
		return nil, err
	}
	vs, rank := make([]Version, 0, len(raw)), map[string]int{}
	for _, r := range raw {
		if len(r.Files) == 0 {
			continue
		}
		vs = append(vs, r.version())
		rank[r.ID] = len(t.ModrinthLoaders)
		for i, l := range t.ModrinthLoaders {
			if slices.Contains(r.Loaders, l) {
				rank[r.ID] = i
				break
			}
		}
	}
	newestFirst(vs)
	bestLoaderFirst(vs, rank)
	return vs, nil
}

// sameRelease is how far apart the builds of one release are uploaded.
const sameRelease = time.Hour

// bestLoaderFirst puts the builds of one release in the order of the server's
// loaders. Many authors upload a build per loader, minutes apart; without
// this, Paper would get the Spigot build whenever that came last.
func bestLoaderFirst(vs []Version, rank map[string]int) {
	for i := 0; i < len(vs); {
		n := i + 1
		for n < len(vs) && vs[n].Channel == vs[i].Channel && vs[i].Published.Sub(vs[n].Published) < sameRelease {
			n++
		}
		slices.SortStableFunc(vs[i:n], func(a, b Version) int { return rank[a.ID] - rank[b.ID] })
		i = n
	}
}

type modrinthVersion struct {
	ID            string    `json:"id"`
	ProjectID     string    `json:"project_id"`
	Name          string    `json:"name"`
	VersionNumber string    `json:"version_number"`
	VersionType   string    `json:"version_type"`
	DatePublished time.Time `json:"date_published"`
	GameVersions  []string  `json:"game_versions"`
	Loaders       []string  `json:"loaders"`
	Files         []struct {
		URL      string `json:"url"`
		Filename string `json:"filename"`
		Size     int64  `json:"size"`
		Primary  bool   `json:"primary"`
		Hashes   struct {
			SHA1   string `json:"sha1"`
			SHA512 string `json:"sha512"`
		} `json:"hashes"`
	} `json:"files"`
	Dependencies []struct {
		ProjectID      string `json:"project_id"`
		DependencyType string `json:"dependency_type"`
	} `json:"dependencies"`
}

// version is a version as every site gives it. r has at least one file.
func (r modrinthVersion) version() Version {
	f := r.Files[0]
	for _, c := range r.Files {
		if c.Primary {
			f = c
			break
		}
	}
	v := Version{
		Source: Modrinth, ProjectID: r.ProjectID, ID: r.ID, Name: r.VersionNumber,
		Channel: r.VersionType, Published: r.DatePublished,
		File: File{URL: f.URL, Name: f.Filename, Size: f.Size, SHA1: f.Hashes.SHA1, SHA512: f.Hashes.SHA512},
	}
	if v.Name == "" {
		v.Name = r.Name
	}
	for _, d := range r.Dependencies {
		if d.ProjectID == "" || (d.DependencyType != "required" && d.DependencyType != "optional") {
			continue // embedded, incompatible, or a version-only reference
		}
		v.Deps = append(v.Deps, Dependency{ProjectID: d.ProjectID, Required: d.DependencyType == "required"})
	}
	if v.File.SHA512 == "" && v.File.SHA1 == "" {
		v.Unavailable = "Modrinth gives no checksum for this file"
	}
	return v
}
