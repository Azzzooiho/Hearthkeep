// SPDX-License-Identifier: AGPL-3.0-or-later

package mods

// CurseForge's API for third parties (https://docs.curseforge.com/rest-api/).
// UNVERIFIED: the API needs a key, which this project's developers did not
// have, so none of the shapes below were checked against a live answer
// (December 2026). Without a key the API answers HTTP 403, which was
// checked. What the code relies on, from the documentation:
//   - Header x-api-key.
//   - GET /v1/mods/search?gameId=&classId=&searchFilter=&gameVersion=
//     &modLoaderType=&sortField=2&sortOrder=desc&index=&pageSize= answers
//     {data: [{id, name, slug, summary, downloadCount, logo: {thumbnailUrl},
//     authors: [{name}], links: {websiteUrl}}], pagination: {totalCount}}.
//     gameId 432 is Minecraft; classId 6 is mods, 5 Bukkit plugins.
//     modLoaderType: 1 Forge, 4 Fabric, 5 Quilt, 6 NeoForge.
//   - GET /v1/mods/{id} answers {data: {...same as above}}.
//   - POST /v1/mods {modIds: [..]} answers {data: [..]}.
//   - GET /v1/mods/{id}/files?gameVersion=&modLoaderType= answers {data:
//     [{id, modId, displayName, fileName, fileDate, releaseType (1 release,
//     2 beta, 3 alpha), fileLength, downloadUrl (null when the author does
//     not allow other programs to download it), hashes: [{value, algo (1
//     SHA-1, 2 MD5)}], dependencies: [{modId, relationType (3 required,
//     2 optional)}]}]}.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// CurseForge game IDs and classes.
const (
	CurseForgeMinecraft    = 432
	CurseForgeClassMods    = 6
	CurseForgeClassPlugins = 5
)

// CurseForgeSource is CurseForge. Key returns the API key, or "" when
// none is set.
type CurseForgeSource struct {
	Base string // https://api.curseforge.com
	Key  func(ctx context.Context) (string, error)
	c    client
}

// NewCurseForge returns a source for base (empty means the public API).
func NewCurseForge(base string, c *http.Client, key func(ctx context.Context) (string, error)) *CurseForgeSource {
	if base == "" {
		base = "https://api.curseforge.com"
	}
	return &CurseForgeSource{Base: strings.TrimRight(base, "/"), Key: key, c: newClient(c)}
}

// Name implements Source.
func (s *CurseForgeSource) Name() string { return CurseForge }

func (s *CurseForgeSource) send(ctx context.Context, method, path string, body any, out any) error {
	key, err := s.Key(ctx)
	if err != nil {
		return err
	}
	if key == "" {
		return ErrNoKey
	}
	var rd *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.Base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("x-api-key", key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return s.c.do(req, out)
}

type cfMod struct {
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	Slug          string  `json:"slug"`
	Summary       string  `json:"summary"`
	DownloadCount float64 `json:"downloadCount"`
	Logo          *struct {
		ThumbnailURL string `json:"thumbnailUrl"`
	} `json:"logo"`
	Authors []struct {
		Name string `json:"name"`
	} `json:"authors"`
	Links struct {
		WebsiteURL string `json:"websiteUrl"`
	} `json:"links"`
}

func (m cfMod) project() Project {
	p := Project{
		Source: CurseForge, ID: strconv.FormatInt(m.ID, 10), Slug: m.Slug, Name: m.Name, Summary: m.Summary,
		Downloads: int64(m.DownloadCount), PageURL: m.Links.WebsiteURL,
	}
	if m.Logo != nil {
		p.IconURL = m.Logo.ThumbnailURL
	}
	if len(m.Authors) > 0 {
		p.Author = m.Authors[0].Name
	}
	return p
}

// Search implements Source.
func (s *CurseForgeSource) Search(ctx context.Context, query string, t Target, offset, limit int) ([]Project, int, error) {
	game := t.CurseForgeGame
	if game == 0 {
		game = CurseForgeMinecraft
	}
	q := url.Values{
		"gameId":       {strconv.Itoa(game)},
		"searchFilter": {query},
		"sortField":    {"2"}, // popularity
		"sortOrder":    {"desc"},
		"index":        {strconv.Itoa(offset)},
		"pageSize":     {strconv.Itoa(limit)},
	}
	if t.CurseForgeClass != 0 {
		q.Set("classId", strconv.Itoa(t.CurseForgeClass))
	}
	if t.GameVersion != "" {
		q.Set("gameVersion", t.GameVersion)
	}
	if t.CurseForgeLoader != 0 {
		q.Set("modLoaderType", strconv.Itoa(t.CurseForgeLoader))
	}
	var out struct {
		Data       []cfMod `json:"data"`
		Pagination struct {
			TotalCount int `json:"totalCount"`
		} `json:"pagination"`
	}
	if err := s.send(ctx, http.MethodGet, "/v1/mods/search?"+q.Encode(), nil, &out); err != nil {
		return nil, 0, err
	}
	ps := make([]Project, 0, len(out.Data))
	for _, m := range out.Data {
		ps = append(ps, m.project())
	}
	return ps, out.Pagination.TotalCount, nil
}

// Project implements Source.
func (s *CurseForgeSource) Project(ctx context.Context, id string) (Project, error) {
	var out struct {
		Data cfMod `json:"data"`
	}
	if err := s.send(ctx, http.MethodGet, "/v1/mods/"+url.PathEscape(id), nil, &out); err != nil {
		return Project{}, err
	}
	return out.Data.project(), nil
}

// Projects looks several projects up at once, e.g. the names of an ARK
// server's mod list. Unknown IDs are left out.
func (s *CurseForgeSource) Projects(ctx context.Context, ids []int64) ([]Project, error) {
	var out struct {
		Data []cfMod `json:"data"`
	}
	if err := s.send(ctx, http.MethodPost, "/v1/mods", map[string]any{"modIds": ids}, &out); err != nil {
		return nil, err
	}
	ps := make([]Project, 0, len(out.Data))
	for _, m := range out.Data {
		ps = append(ps, m.project())
	}
	return ps, nil
}

// Versions implements Source.
func (s *CurseForgeSource) Versions(ctx context.Context, projectID string, t Target) ([]Version, error) {
	q := url.Values{"pageSize": {"50"}}
	if t.GameVersion != "" {
		q.Set("gameVersion", t.GameVersion)
	}
	if t.CurseForgeLoader != 0 {
		q.Set("modLoaderType", strconv.Itoa(t.CurseForgeLoader))
	}
	var out struct {
		Data []struct {
			ID          int64     `json:"id"`
			ModID       int64     `json:"modId"`
			DisplayName string    `json:"displayName"`
			FileName    string    `json:"fileName"`
			FileDate    time.Time `json:"fileDate"`
			ReleaseType int       `json:"releaseType"`
			FileLength  int64     `json:"fileLength"`
			DownloadURL *string   `json:"downloadUrl"`
			Hashes      []struct {
				Value string `json:"value"`
				Algo  int    `json:"algo"`
			} `json:"hashes"`
			Dependencies []struct {
				ModID        int64 `json:"modId"`
				RelationType int   `json:"relationType"`
			} `json:"dependencies"`
		} `json:"data"`
	}
	if err := s.send(ctx, http.MethodGet, "/v1/mods/"+url.PathEscape(projectID)+"/files?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	vs := make([]Version, 0, len(out.Data))
	for _, f := range out.Data {
		v := Version{
			Source: CurseForge, ProjectID: strconv.FormatInt(f.ModID, 10), ID: strconv.FormatInt(f.ID, 10),
			Name: f.DisplayName, Channel: cfChannel(f.ReleaseType), Published: f.FileDate,
			File: File{Name: f.FileName, Size: f.FileLength},
		}
		for _, h := range f.Hashes {
			if h.Algo == 1 {
				v.File.SHA1 = h.Value
			}
		}
		switch {
		case f.DownloadURL == nil || *f.DownloadURL == "":
			v.Unavailable = "the author does not allow other programs to download this file; download it from CurseForge and upload it in Files"
		case v.File.SHA1 == "":
			v.Unavailable = "CurseForge gives no checksum for this file"
		default:
			v.File.URL = *f.DownloadURL
		}
		for _, d := range f.Dependencies {
			if d.RelationType == 3 || d.RelationType == 2 {
				v.Deps = append(v.Deps, Dependency{ProjectID: strconv.FormatInt(d.ModID, 10), Required: d.RelationType == 3})
			}
		}
		vs = append(vs, v)
	}
	newestFirst(vs)
	return vs, nil
}

func cfChannel(t int) string {
	switch t {
	case 1:
		return "release"
	case 3:
		return "alpha"
	default:
		return "beta"
	}
}
