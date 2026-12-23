// SPDX-License-Identifier: AGPL-3.0-or-later

package mods

// Modpacks on Modrinth and CurseForge. Beyond what the sources already use:
//   - Modrinth search hits carry versions (Minecraft versions), categories
//     (loaders among them) and latest_version, a version ID.
//   - GET /v2/versions?ids=[..] answers a list of versions; a modpack's
//     dependencies name every mod in it.
//   - GET /v2/projects?ids=[..] answers projects with server_side:
//     required, optional, unsupported or unknown.
//   - POST /v2/version_files {hashes, algorithm} answers {hash: version}.
// All checked against live answers in December 2026.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"
)

// PackLoaders are the mod loaders the panel installs, as sites name them.
var PackLoaders = []string{"fabric", "forge", "neoforge"}

// PackProject is a modpack as a site lists it.
type PackProject struct {
	Project
	// GameVersions are the Minecraft versions it was made for, oldest first.
	GameVersions []string
	Loaders      []string
	// Mods is how many projects the newest version names, 0 when unknown.
	// Some are only for players, so it is an upper bound.
	Mods int
}

// PackVersion is a version of a modpack.
type PackVersion struct {
	Version
	GameVersions []string
	Loaders      []string
}

// Info is what a mod's page says about it.
type Info struct {
	ID         string
	Name       string
	PageURL    string
	ServerSide string
}

// FileInfo names the project and version a file belongs to.
type FileInfo struct {
	ProjectID string
	VersionID string
	Version   string
}

// PackSource is a site with modpacks.
type PackSource interface {
	SearchPacks(ctx context.Context, query, gameVersion, loader string, offset, limit int) (packs []PackProject, total int, err error)
	PackVersions(ctx context.Context, projectID string) ([]PackVersion, error)
	Project(ctx context.Context, id string) (Project, error)
}

var (
	_ PackSource = (*ModrinthSource)(nil)
	_ PackSource = (*CurseForgeSource)(nil)
)

func knownLoaders(all []string) []string {
	out := []string{}
	for _, l := range PackLoaders {
		if slices.Contains(all, l) {
			out = append(out, l)
		}
	}
	return out
}

// SearchPacks implements PackSource.
func (s *ModrinthSource) SearchPacks(ctx context.Context, query, gameVersion, loader string, offset, limit int) ([]PackProject, int, error) {
	loaders := PackLoaders
	if loader != "" {
		loaders = []string{loader}
	}
	var byLoader []string
	for _, l := range loaders {
		byLoader = append(byLoader, "categories:"+l)
	}
	// Packs that only change how the game looks are left out.
	facets := [][]string{{"project_type:modpack"}, byLoader, {"server_side:required", "server_side:optional"}}
	if gameVersion != "" {
		facets = append(facets, []string{"versions:" + gameVersion})
	}
	fb, _ := json.Marshal(facets)
	q := url.Values{"query": {query}, "facets": {string(fb)}, "offset": {strconv.Itoa(offset)}, "limit": {strconv.Itoa(limit)}}
	if query == "" {
		q.Set("index", "downloads")
	}
	var out struct {
		Hits []struct {
			ProjectID     string   `json:"project_id"`
			Slug          string   `json:"slug"`
			Title         string   `json:"title"`
			Description   string   `json:"description"`
			Author        string   `json:"author"`
			IconURL       string   `json:"icon_url"`
			Downloads     int64    `json:"downloads"`
			Categories    []string `json:"categories"`
			Versions      []string `json:"versions"`
			LatestVersion string   `json:"latest_version"`
		} `json:"hits"`
		Total int `json:"total_hits"`
	}
	if err := s.c.get(ctx, s.Base+"/v2/search?"+q.Encode(), &out); err != nil {
		return nil, 0, err
	}
	var ids []string
	for _, h := range out.Hits {
		if h.LatestVersion != "" {
			ids = append(ids, h.LatestVersion)
		}
	}
	// How big each pack is. The list is still useful without it.
	count := map[string]int{}
	if len(ids) > 0 {
		var vs []struct {
			ProjectID    string            `json:"project_id"`
			Dependencies []json.RawMessage `json:"dependencies"`
		}
		if err := s.c.get(ctx, s.Base+"/v2/versions?"+url.Values{"ids": {jsonList(ids)}}.Encode(), &vs); err == nil {
			for _, v := range vs {
				count[v.ProjectID] = len(v.Dependencies)
			}
		}
	}
	ps := make([]PackProject, 0, len(out.Hits))
	for _, h := range out.Hits {
		ps = append(ps, PackProject{
			Project: Project{
				Source: Modrinth, ID: h.ProjectID, Slug: h.Slug, Name: h.Title, Summary: h.Description, Author: h.Author,
				IconURL: h.IconURL, Downloads: h.Downloads, PageURL: "https://modrinth.com/modpack/" + h.Slug,
			},
			GameVersions: h.Versions, Loaders: knownLoaders(h.Categories), Mods: count[h.ProjectID],
		})
	}
	return ps, out.Total, nil
}

// PackVersions implements PackSource.
func (s *ModrinthSource) PackVersions(ctx context.Context, projectID string) ([]PackVersion, error) {
	var raw []modrinthVersion
	if err := s.c.get(ctx, s.Base+"/v2/project/"+url.PathEscape(projectID)+"/version", &raw); err != nil {
		return nil, err
	}
	out := make([]PackVersion, 0, len(raw))
	for _, r := range raw {
		if len(r.Files) == 0 {
			continue
		}
		pv := PackVersion{Version: r.version(), GameVersions: r.GameVersions, Loaders: r.Loaders}
		if len(knownLoaders(pv.Loaders)) == 0 && slices.Contains(pv.Loaders, "quilt") {
			pv.Unavailable = "it needs Quilt, which this panel cannot install"
		}
		out = append(out, pv)
	}
	slices.SortStableFunc(out, func(a, b PackVersion) int { return b.Published.Compare(a.Published) })
	return out, nil
}

// chunk is how many IDs or hashes are asked for at once.
const chunk = 100

// Infos looks projects up by ID. Unknown ones are left out.
func (s *ModrinthSource) Infos(ctx context.Context, ids []string) (map[string]Info, error) {
	out := map[string]Info{}
	for part := range slices.Chunk(ids, chunk) {
		var ps []struct {
			ID         string `json:"id"`
			Slug       string `json:"slug"`
			Title      string `json:"title"`
			ServerSide string `json:"server_side"`
		}
		if err := s.c.get(ctx, s.Base+"/v2/projects?"+url.Values{"ids": {jsonList(part)}}.Encode(), &ps); err != nil {
			return nil, err
		}
		for _, p := range ps {
			out[p.ID] = Info{ID: p.ID, Name: p.Title, PageURL: "https://modrinth.com/project/" + p.Slug, ServerSide: p.ServerSide}
		}
	}
	return out, nil
}

// VersionInfo is a version's number and the projects it cannot run without.
type VersionInfo struct {
	Name     string
	Requires []string
}

// VersionInfos looks versions up by ID.
func (s *ModrinthSource) VersionInfos(ctx context.Context, ids []string) (map[string]VersionInfo, error) {
	out := map[string]VersionInfo{}
	for part := range slices.Chunk(ids, chunk) {
		var vs []struct {
			ID            string `json:"id"`
			VersionNumber string `json:"version_number"`
			Dependencies  []struct {
				ProjectID      string `json:"project_id"`
				DependencyType string `json:"dependency_type"`
			} `json:"dependencies"`
		}
		if err := s.c.get(ctx, s.Base+"/v2/versions?"+url.Values{"ids": {jsonList(part)}}.Encode(), &vs); err != nil {
			return nil, err
		}
		for _, v := range vs {
			vi := VersionInfo{Name: v.VersionNumber}
			for _, d := range v.Dependencies {
				if d.DependencyType == "required" && d.ProjectID != "" {
					vi.Requires = append(vi.Requires, d.ProjectID)
				}
			}
			out[v.ID] = vi
		}
	}
	return out, nil
}

// ByHash finds which projects files belong to, by SHA-1.
func (s *ModrinthSource) ByHash(ctx context.Context, sha1s []string) (map[string]FileInfo, error) {
	out := map[string]FileInfo{}
	for part := range slices.Chunk(sha1s, chunk) {
		body, err := json.Marshal(map[string]any{"hashes": part, "algorithm": "sha1"})
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Base+"/v2/version_files", bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		var res map[string]struct {
			ID            string `json:"id"`
			ProjectID     string `json:"project_id"`
			VersionNumber string `json:"version_number"`
		}
		if err := s.c.do(req, &res); err != nil {
			return nil, err
		}
		for h, v := range res {
			out[strings.ToLower(h)] = FileInfo{ProjectID: v.ProjectID, VersionID: v.ID, Version: v.VersionNumber}
		}
	}
	return out, nil
}

// CurseForge classes and loaders.
// UNVERIFIED like the rest of the CurseForge client: 4471 is the class of
// modpacks, 12 of resource packs, 6552 of shaders.
const (
	CurseForgeClassPacks   = 4471
	curseClassResourcePack = 12
	curseClassShaders      = 6552
)

var curseLoaders = map[string]int{"forge": 1, "fabric": 4, "neoforge": 6}

// SearchPacks implements PackSource.
func (s *CurseForgeSource) SearchPacks(ctx context.Context, query, gameVersion, loader string, offset, limit int) ([]PackProject, int, error) {
	ps, total, err := s.Search(ctx, query, Target{
		GameVersion: gameVersion, CurseForgeClass: CurseForgeClassPacks, CurseForgeLoader: curseLoaders[loader],
	}, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	out := make([]PackProject, len(ps))
	for i, p := range ps {
		out[i] = PackProject{Project: p, GameVersions: []string{}, Loaders: []string{}}
	}
	return out, total, nil
}

// PackVersions implements PackSource.
func (s *CurseForgeSource) PackVersions(ctx context.Context, projectID string) ([]PackVersion, error) {
	vs, err := s.Versions(ctx, projectID, Target{})
	if err != nil {
		return nil, err
	}
	out := make([]PackVersion, len(vs))
	for i, v := range vs {
		out[i] = PackVersion{Version: v, GameVersions: []string{}, Loaders: []string{}}
	}
	return out, nil
}

// PackFile is a file of a CurseForge pack.
type PackFile struct {
	ProjectID, FileID int64
	Name              string
	URL, SHA1         string
	Size              int64
	PageURL           string
	// Dir is where it goes: mods, resourcepacks or shaderpacks.
	Dir string
}

// PackFiles looks up the files a pack names. A file without a URL may not
// be downloaded by other programs.
func (s *CurseForgeSource) PackFiles(ctx context.Context, fileIDs []int64) ([]PackFile, error) {
	var out []PackFile
	for part := range slices.Chunk(fileIDs, chunk) {
		var res struct {
			Data []struct {
				ID          int64     `json:"id"`
				ModID       int64     `json:"modId"`
				FileName    string    `json:"fileName"`
				FileDate    time.Time `json:"fileDate"`
				FileLength  int64     `json:"fileLength"`
				DownloadURL *string   `json:"downloadUrl"`
				Hashes      []struct {
					Value string `json:"value"`
					Algo  int    `json:"algo"`
				} `json:"hashes"`
			} `json:"data"`
		}
		if err := s.send(ctx, http.MethodPost, "/v1/mods/files", map[string]any{"fileIds": part}, &res); err != nil {
			return nil, err
		}
		var ids []int64
		for _, f := range res.Data {
			ids = append(ids, f.ModID)
		}
		var projects struct {
			Data []struct {
				ID      int64 `json:"id"`
				ClassID int   `json:"classId"`
				Links   struct {
					WebsiteURL string `json:"websiteUrl"`
				} `json:"links"`
			} `json:"data"`
		}
		if err := s.send(ctx, http.MethodPost, "/v1/mods", map[string]any{"modIds": ids}, &projects); err != nil {
			return nil, err
		}
		for _, f := range res.Data {
			pf := PackFile{ProjectID: f.ModID, FileID: f.ID, Name: f.FileName, Size: f.FileLength, Dir: "mods"}
			if f.DownloadURL != nil {
				pf.URL = *f.DownloadURL
			}
			for _, h := range f.Hashes {
				if h.Algo == 1 {
					pf.SHA1 = strings.ToLower(h.Value)
				}
			}
			for _, p := range projects.Data {
				if p.ID != f.ModID {
					continue
				}
				pf.PageURL = p.Links.WebsiteURL
				switch p.ClassID {
				case curseClassResourcePack:
					pf.Dir = "resourcepacks"
				case curseClassShaders:
					pf.Dir = "shaderpacks"
				}
			}
			out = append(out, pf)
		}
	}
	if len(out) < len(fileIDs) {
		return nil, say.Errorf("CurseForge no longer has %d of this pack's files", len(fileIDs)-len(out))
	}
	return out, nil
}
