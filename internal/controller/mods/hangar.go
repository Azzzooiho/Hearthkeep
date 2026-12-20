// SPDX-License-Identifier: AGPL-3.0-or-later

package mods

// Hangar, PaperMC's plugin site (https://hangar.papermc.io/api-docs),
// checked against live answers in December 2026:
//   - GET /api/v1/projects?query=&platform=PAPER&offset=&limit= answers
//     {pagination: {count}, result: [{id, name, namespace: {owner, slug},
//     description, stats: {downloads}, avatarUrl}]}.
//   - GET /api/v1/projects/{id} accepts the numeric ID.
//   - GET /api/v1/projects/{id}/versions?platform=PAPER&platformVersion=
//     1.21.4&channel=Release&limit= answers {result: [{id, name, createdAt,
//     channel: {name}, downloads: {PAPER: {fileInfo: {name, sizeBytes,
//     sha256Hash}, downloadUrl, externalUrl}}, pluginDependencies: {PAPER:
//     [{name, projectId, required, externalUrl}]}}]}. Files hosted
//     elsewhere have externalUrl and no checksum.

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// HangarSource is Hangar.
type HangarSource struct {
	Base string // https://hangar.papermc.io
	c    client
}

// NewHangar returns a source for base (empty means the public site).
func NewHangar(base string, c *http.Client) *HangarSource {
	if base == "" {
		base = "https://hangar.papermc.io"
	}
	return &HangarSource{Base: strings.TrimRight(base, "/"), c: newClient(c)}
}

// Name implements Source.
func (s *HangarSource) Name() string { return Hangar }

type hangarProject struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Namespace struct {
		Owner string `json:"owner"`
		Slug  string `json:"slug"`
	} `json:"namespace"`
	Description string `json:"description"`
	AvatarURL   string `json:"avatarUrl"`
	Stats       struct {
		Downloads int64 `json:"downloads"`
	} `json:"stats"`
}

func (p hangarProject) project() Project {
	return Project{
		Source: Hangar, ID: strconv.FormatInt(p.ID, 10), Slug: p.Namespace.Slug, Name: p.Name,
		Summary: p.Description, Author: p.Namespace.Owner, IconURL: p.AvatarURL, Downloads: p.Stats.Downloads,
		PageURL: "https://hangar.papermc.io/" + url.PathEscape(p.Namespace.Owner) + "/" + url.PathEscape(p.Namespace.Slug),
	}
}

// Search implements Source.
func (s *HangarSource) Search(ctx context.Context, query string, t Target, offset, limit int) ([]Project, int, error) {
	q := url.Values{
		"query":  {query},
		"offset": {strconv.Itoa(offset)},
		"limit":  {strconv.Itoa(limit)},
	}
	if t.HangarPlatform != "" {
		q.Set("platform", t.HangarPlatform)
	}
	if query == "" {
		q.Set("sort", "-downloads")
	}
	var out struct {
		Pagination struct {
			Count int `json:"count"`
		} `json:"pagination"`
		Result []hangarProject `json:"result"`
	}
	if err := s.c.get(ctx, s.Base+"/api/v1/projects?"+q.Encode(), &out); err != nil {
		return nil, 0, err
	}
	ps := make([]Project, 0, len(out.Result))
	for _, p := range out.Result {
		ps = append(ps, p.project())
	}
	return ps, out.Pagination.Count, nil
}

// Project implements Source.
func (s *HangarSource) Project(ctx context.Context, id string) (Project, error) {
	var p hangarProject
	if err := s.c.get(ctx, s.Base+"/api/v1/projects/"+url.PathEscape(id), &p); err != nil {
		return Project{}, err
	}
	return p.project(), nil
}

// Versions implements Source.
func (s *HangarSource) Versions(ctx context.Context, projectID string, t Target) ([]Version, error) {
	platform := t.HangarPlatform
	if platform == "" {
		platform = "PAPER"
	}
	q := url.Values{"platform": {platform}, "limit": {"25"}}
	if t.GameVersion != "" {
		q.Set("platformVersion", t.GameVersion)
	}
	type download struct {
		FileInfo *struct {
			Name      string `json:"name"`
			SizeBytes int64  `json:"sizeBytes"`
			SHA256    string `json:"sha256Hash"`
		} `json:"fileInfo"`
		DownloadURL string `json:"downloadUrl"`
		ExternalURL string `json:"externalUrl"`
	}
	type dep struct {
		Name      string `json:"name"`
		ProjectID *int64 `json:"projectId"`
		Required  bool   `json:"required"`
	}
	var out struct {
		Result []struct {
			ID        int64     `json:"id"`
			ProjectID int64     `json:"projectId"`
			Name      string    `json:"name"`
			CreatedAt time.Time `json:"createdAt"`
			Channel   struct {
				Name string `json:"name"`
			} `json:"channel"`
			Downloads map[string]download `json:"downloads"`
			Deps      map[string][]dep    `json:"pluginDependencies"`
		} `json:"result"`
	}
	if err := s.c.get(ctx, s.Base+"/api/v1/projects/"+url.PathEscape(projectID)+"/versions?"+q.Encode(), &out); err != nil {
		return nil, err
	}
	vs := make([]Version, 0, len(out.Result))
	for _, r := range out.Result {
		d, ok := r.Downloads[platform]
		if !ok {
			continue
		}
		v := Version{
			Source: Hangar, ProjectID: strconv.FormatInt(r.ProjectID, 10), ID: strconv.FormatInt(r.ID, 10),
			Name: r.Name, Channel: hangarChannel(r.Channel.Name), Published: r.CreatedAt,
		}
		switch {
		case d.FileInfo != nil && d.DownloadURL != "" && d.FileInfo.SHA256 != "":
			v.File = File{URL: d.DownloadURL, Name: d.FileInfo.Name, Size: d.FileInfo.SizeBytes, SHA256: d.FileInfo.SHA256}
		case d.ExternalURL != "":
			v.Unavailable = "this version is hosted outside Hangar; download it from " + d.ExternalURL + " and upload it in Files"
		default:
			v.Unavailable = "Hangar gives no file for this version"
		}
		for _, dp := range r.Deps[platform] {
			if dp.ProjectID == nil {
				continue // a plugin hosted elsewhere
			}
			v.Deps = append(v.Deps, Dependency{ProjectID: strconv.FormatInt(*dp.ProjectID, 10), Required: dp.Required})
		}
		vs = append(vs, v)
	}
	newestFirst(vs)
	return vs, nil
}

// hangarChannel maps Hangar's channel names (Release, Snapshot, Beta,
// Alpha, or an author's own) onto release, beta and alpha.
func hangarChannel(name string) string {
	switch strings.ToLower(name) {
	case "release":
		return "release"
	case "alpha":
		return "alpha"
	default:
		return "beta"
	}
}
