// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
)

// ModpackHitView is a modpack in the search.
type ModpackHitView struct {
	mods.Project
	GameVersions []string `json:"gameVersions" doc:"Minecraft versions, oldest first; empty when the site does not say"`
	Loaders      []string `json:"loaders"`
	MemoryMiB    int      `json:"memoryMib,omitempty" doc:"About how much memory it needs"`
}

// ModpackVersionView is a version of a modpack.
type ModpackVersionView struct {
	mods.Version
	GameVersions []string `json:"gameVersions"`
	Loaders      []string `json:"loaders"`
}

// ModpackLeftView is a file that is not put on the server.
type ModpackLeftView struct {
	Path string `json:"path"`
	Why  string `json:"why" enum:"client,looks,site,blocked" doc:"client: the pack says it is for players only. looks: shaders and resource packs. site: its page says it does not run on servers. blocked: its author does not allow the panel to download it"`
	Page string `json:"page,omitempty" doc:"Where to get a blocked file"`
}

// ModpackPreviewView is what a modpack would put on a new server.
type ModpackPreviewView struct {
	Name       string            `json:"name"`
	Version    string            `json:"version"`
	Minecraft  string            `json:"minecraft"`
	Flavor     string            `json:"flavor"`
	FlavorName string            `json:"flavorName"`
	Loader     string            `json:"loader,omitempty"`
	Mods       int               `json:"mods" doc:"Mods for the server"`
	SizeBytes  int64             `json:"sizeBytes"`
	DiskFree   int64             `json:"diskFree,omitempty"`
	DiskShort  bool              `json:"diskShort" doc:"It does not fit on the disk"`
	Memory     MemoryDefaults    `json:"memory"`
	Left       []ModpackLeftView `json:"left"`
}

// ModpackView is the modpack a server runs.
type ModpackView struct {
	Source     string            `json:"source" enum:"modrinth,curseforge,upload"`
	ProjectID  string            `json:"projectId,omitempty"`
	VersionID  string            `json:"versionId"`
	Name       string            `json:"name"`
	Version    string            `json:"version"`
	PageURL    string            `json:"pageUrl,omitempty"`
	Minecraft  string            `json:"minecraft"`
	FlavorName string            `json:"flavorName"`
	Pending    bool              `json:"pending" doc:"Not installed yet"`
	Installed  time.Time         `json:"installedAt"`
	Left       []ModpackLeftView `json:"left"`
	Update     *ModpackNext      `json:"update,omitempty" doc:"A newer version"`
	UpdateErr  string            `json:"updateError,omitempty" doc:"Why the site could not be asked"`
}

// ModpackNext is a newer version of a pack.
type ModpackNext struct {
	VersionID string `json:"versionId"`
	Version   string `json:"version"`
}

// ModpackCheckView is what an update would do.
type ModpackCheckView struct {
	From          string                    `json:"from"`
	To            string                    `json:"to"`
	FromMinecraft string                    `json:"fromMinecraft"`
	ToMinecraft   string                    `json:"toMinecraft"`
	NewGame       bool                      `json:"newGame" doc:"The Minecraft version or server type changes too"`
	Added         []instances.ModpackChange `json:"added"`
	Updated       []instances.ModpackChange `json:"updated"`
	Removed       []instances.ModpackChange `json:"removed"`
	Files         int                       `json:"files" doc:"Settings and other files that change"`
	Kept          []string                  `json:"kept" doc:"What was changed by hand and stays as it is"`
	Conflicts     []string                  `json:"conflicts" doc:"Files that were edited here and changed in the pack too"`
	Own           []string                  `json:"own" doc:"Mods that did not come with the pack; they stay"`
	NeedsMiB      int                       `json:"needsMib"`
	HasMiB        int                       `json:"hasMib"`
	Confirm       string                    `json:"confirm" doc:"Send this back to update exactly as described"`
}

// JoinPackView tells players which modpack they need.
type JoinPackView struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Minecraft string `json:"minecraft"`
	URL       string `json:"url,omitempty" doc:"The page of exactly this version; empty when the pack was uploaded"`
	Download  bool   `json:"download" doc:"The page offers the pack file itself"`
}

type modpackSearchInput struct {
	Source string `query:"source" enum:"modrinth,curseforge" default:"modrinth"`
	Query  string `query:"query" maxLength:"100"`
	Game   string `query:"gameVersion" maxLength:"32" pattern:"^[0-9A-Za-z.\\-]*$"`
	Loader string `query:"loader" enum:"fabric,forge,neoforge,"`
	Offset int    `query:"offset" minimum:"0" maximum:"10000"`
	Limit  int    `query:"limit" minimum:"1" maximum:"50" default:"20"`
}

// ModpackProject names a pack on a site.
type ModpackProject struct {
	Source  string `path:"source" enum:"modrinth,curseforge"`
	Project string `path:"project" pattern:"^[A-Za-z0-9_-]{1,64}$"`
}

// ModpackChoice names a pack version or an uploaded pack.
type ModpackChoice struct {
	Source    string `json:"source" enum:"modrinth,curseforge,upload"`
	ProjectID string `json:"projectId,omitempty" pattern:"^[A-Za-z0-9_-]{0,64}$"`
	VersionID string `json:"versionId,omitempty" pattern:"^[A-Za-z0-9_-]{0,64}$"`
	Upload    string `json:"upload,omitempty" pattern:"^[a-z0-9]{0,40}$" doc:"The ID uploadModpack gave"`
}

func (c ModpackChoice) ref() instances.ModpackRef {
	if c.Source == instances.SourceUpload {
		return instances.ModpackRef{Source: c.Source, Upload: c.Upload}
	}
	return instances.ModpackRef{Source: c.Source, ProjectID: c.ProjectID, VersionID: c.VersionID}
}

func leftViews(p instances.Modpack) []ModpackLeftView {
	out := make([]ModpackLeftView, len(p.Left))
	for i, l := range p.Left {
		out[i] = ModpackLeftView{Path: l.Path, Why: l.Why, Page: webURL(l.Page)}
	}
	return out
}

// webURL keeps an address from a site only when it is a normal web address.
func webURL(raw string) string {
	if u, err := url.Parse(raw); err != nil || u.Scheme != "https" {
		return ""
	}
	return raw
}

// packErr answers for packs, which have a few errors of their own.
func (s *Server) packErr(err error) error {
	switch {
	case errors.Is(err, instances.ErrNoModpack):
		return problem(404, err)
	case errors.Is(err, instances.ErrNoSource):
		return problem(422, err)
	}
	return s.instErr(err)
}

func (s *Server) registerModpacks(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security, op.Tags = sessionSecurity, []string{"Modpacks"}
		return op
	}
	m := s.d.Instances

	huma.Register(api, reg(huma.Operation{
		OperationID: "searchModpacks", Method: http.MethodGet, Path: "/modpacks",
		Summary: "Search modpacks that run on a server", Errors: []int{401, 403, 422, 502},
	}), func(ctx context.Context, in *modpackSearchInput) (*struct {
		Body struct {
			Packs []ModpackHitView `json:"packs"`
			Total int              `json:"total"`
		}
	}, error) {
		if _, _, err := s.authorizeGlobal(ctx, rbac.CreateInstances); err != nil {
			return nil, err
		}
		ps, total, err := m.SearchModpacks(ctx, in.Source, strings.TrimSpace(in.Query), in.Game, in.Loader, in.Offset, in.Limit)
		if err != nil {
			return nil, s.packErr(err)
		}
		out := &struct {
			Body struct {
				Packs []ModpackHitView `json:"packs"`
				Total int              `json:"total"`
			}
		}{}
		out.Body.Total = total
		out.Body.Packs = []ModpackHitView{}
		for _, p := range ps {
			out.Body.Packs = append(out.Body.Packs, ModpackHitView{Project: p.Project, GameVersions: p.GameVersions, Loaders: p.Loaders, MemoryMiB: p.MemoryMiB})
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "listModpackVersions", Method: http.MethodGet, Path: "/modpacks/{source}/{project}/versions",
		Summary: "A modpack's versions, newest first", Errors: []int{401, 403, 422, 502},
	}), func(ctx context.Context, in *ModpackProject) (*struct {
		Body struct {
			Versions []ModpackVersionView `json:"versions"`
		}
	}, error) {
		if err := s.anyPackRight(ctx); err != nil {
			return nil, err
		}
		vs, err := m.ModpackVersions(ctx, in.Source, in.Project)
		if err != nil {
			return nil, s.packErr(err)
		}
		out := &struct {
			Body struct {
				Versions []ModpackVersionView `json:"versions"`
			}
		}{}
		out.Body.Versions = []ModpackVersionView{}
		for _, v := range vs {
			out.Body.Versions = append(out.Body.Versions, ModpackVersionView{Version: v.Version, GameVersions: v.GameVersions, Loaders: v.Loaders})
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "uploadModpack", Method: http.MethodPut, Path: "/modpacks/upload",
		Summary: "Upload a modpack file (.mrpack) in chunks of up to 8 MiB", MaxBodyBytes: instances.MaxUploadChunk,
		Description: "The first chunk has no upload ID and gets one; send it with the others. The file is kept for a day.",
		Errors:      []int{401, 403, 409, 413, 422},
	}), func(ctx context.Context, in *struct {
		Upload  string `query:"upload" pattern:"^[a-z0-9]{0,40}$"`
		Offset  int64  `query:"offset" minimum:"0"`
		RawBody []byte `contentType:"application/octet-stream"`
	}) (*struct {
		Body struct {
			Upload string `json:"upload"`
			Size   int64  `json:"size"`
		}
	}, error) {
		if err := s.anyPackRight(ctx); err != nil {
			return nil, err
		}
		id, size, err := m.UploadModpack(in.Upload, in.Offset, in.RawBody)
		if err != nil {
			return nil, s.packErr(err)
		}
		out := &struct {
			Body struct {
				Upload string `json:"upload"`
				Size   int64  `json:"size"`
			}
		}{}
		out.Body.Upload, out.Body.Size = id, size
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "previewModpack", Method: http.MethodPost, Path: "/modpacks/preview",
		Summary:     "Read a modpack and say what a new server with it would need",
		Description: "Downloads the pack file, which can take a minute, but installs nothing.",
		Errors:      []int{401, 403, 409, 422, 502},
	}), func(ctx context.Context, in *struct{ Body ModpackChoice }) (*struct{ Body ModpackPreviewView }, error) {
		if _, _, err := s.authorizeGlobal(ctx, rbac.CreateInstances); err != nil {
			return nil, err
		}
		p, err := m.PreviewModpack(ctx, in.Body.ref())
		if err != nil {
			return nil, s.packErr(err)
		}
		mem := p.Memory
		return &struct{ Body ModpackPreviewView }{ModpackPreviewView{
			Name: p.Name, Version: p.Version, Minecraft: p.Minecraft, Flavor: p.Flavor, FlavorName: minecraft.FlavorName(p.Flavor), Loader: p.Loader,
			Mods: p.Mods, SizeBytes: p.Size, DiskFree: p.DiskFree, DiskShort: p.DiskShort, Left: leftViews(p.Modpack),
			Memory: MemoryDefaults{Setting: mem.Setting, MiB: mem.MiB, Reason: mem.Reason, Recommended: mem.RecommendedMiB, Free: mem.FreeMiB},
		}}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "getInstanceModpack", Method: http.MethodGet, Path: "/instances/{id}/modpack",
		Summary: "The modpack a server runs, and whether there is a newer version", Errors: []int{401, 403, 404, 502},
	}), func(ctx context.Context, in *idPath) (*struct{ Body ModpackView }, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		p, err := m.Modpack(ctx, in.ID)
		if err != nil {
			return nil, s.packErr(err)
		}
		v := ModpackView{
			Source: p.Source, ProjectID: p.ProjectID, VersionID: p.VersionID, Name: p.Name, Version: p.Version, PageURL: webURL(p.PageURL),
			Minecraft: p.Minecraft, FlavorName: minecraft.FlavorName(p.Flavor), Pending: p.Pending, Installed: p.At, Left: leftViews(*p),
		}
		if !p.Pending {
			id, name, err := m.ModpackUpdate(ctx, p)
			switch {
			case err != nil:
				v.UpdateErr = plain(err)
			case id != "":
				v.Update = &ModpackNext{VersionID: id, Version: name}
			}
		}
		return &struct{ Body ModpackView }{v}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "checkInstanceModpack", Method: http.MethodPost, Path: "/instances/{id}/modpack/check",
		Summary: "What moving a server to another version of its modpack would do", Description: "Changes nothing.",
		Errors: []int{401, 403, 404, 409, 422, 502},
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
		Body ModpackChoice
	}) (*struct{ Body ModpackCheckView }, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.InstanceManage); err != nil {
			return nil, err
		}
		c, err := m.CheckModpack(ctx, in.ID, in.Body.ref())
		if err != nil {
			return nil, s.packErr(err)
		}
		return &struct{ Body ModpackCheckView }{ModpackCheckView{
			From: c.From.Version, To: c.To.Version, FromMinecraft: c.From.Minecraft, ToMinecraft: c.To.Minecraft, NewGame: c.NewGame,
			Added: c.Added, Updated: c.Updated, Removed: c.Removed, Files: c.Files, Kept: c.Kept, Conflicts: c.Conflicts, Own: c.Own,
			NeedsMiB: c.Memory, HasMiB: c.Has, Confirm: c.Confirm,
		}}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "updateInstanceModpack", Method: http.MethodPost, Path: "/instances/{id}/modpack", DefaultStatus: http.StatusAccepted,
		Summary: "Move a stopped server to another version of its modpack",
		Description: "Does what the check described, after a backup. Files edited by hand stay, except those in take. " +
			"If a step fails, everything goes back to how it was. Continues in the background.",
		Errors: []int{401, 403, 404, 409, 422, 502},
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
		Body struct {
			Pack    ModpackChoice `json:"pack"`
			Confirm string        `json:"confirm"`
			Take    []string      `json:"take,omitempty" maxItems:"5000" doc:"Conflicting files to replace with the pack's version"`
		}
	}) (*instanceOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.InstanceManage)
		if err != nil {
			return nil, err
		}
		err = m.UpdateModpack(ctx, in.ID, instances.ModpackUpdateRequest{
			Ref: in.Body.Pack.ref(), Confirm: in.Body.Confirm, Take: in.Body.Take, By: cur.User.Username,
		})
		if err != nil {
			return nil, s.packErr(err)
		}
		s.audit(ctx, "instance.modpack", "instance:"+in.ID, map[string]any{"version": in.Body.Pack.VersionID, "replaced": len(in.Body.Take)})
		inst, err := m.Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		return &instanceOutput{Body: s.instanceView(ctx, inst)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "downloadJoinModpack", Method: http.MethodGet, Path: "/join/{token}/modpack",
		Summary: "The uploaded modpack file, for players with the link", Tags: []string{"Players"}, Errors: []int{404, 429},
		Responses: map[string]*huma.Response{"200": {Description: "The .mrpack file", Content: map[string]*huma.MediaType{"application/octet-stream": {}}}},
	}, func(ctx context.Context, in *struct {
		Token string `path:"token" pattern:"^[A-Za-z0-9_-]{20,100}$"`
	}) (*huma.StreamResponse, error) {
		inst, _, err := s.joinPage(ctx, in.Token)
		if err != nil {
			return nil, err
		}
		p, err := m.Modpack(ctx, inst.ID)
		if err != nil || p.Source != instances.SourceUpload {
			return nil, errBadJoinLink
		}
		name := strings.Map(func(r rune) rune {
			if strings.ContainsRune(`/\:*?"<>|`, r) || r < ' ' {
				return '-'
			}
			return r
		}, p.Name+" "+p.Version) + ".mrpack"
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			hc.SetHeader("Content-Type", "application/octet-stream")
			hc.SetHeader("X-Content-Type-Options", "nosniff")
			hc.SetHeader("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
			if err := m.ModpackDownload(ctx, inst.ID, hc.BodyWriter()); err != nil {
				s.d.Log.Warn("send a modpack to a player", "instance", inst.ID, "err", err)
			}
		}}, nil
	})
}

// anyPackRight allows whoever may make servers or manage one: both need to
// see a pack's versions and to upload one.
func (s *Server) anyPackRight(ctx context.Context) error {
	_, _, err := s.authorizeGlobal(ctx, rbac.CreateInstances)
	if err == nil {
		return nil
	}
	list, lerr := s.d.Store.Instances(ctx)
	if lerr != nil {
		return lerr
	}
	for _, in := range list {
		if _, _, aerr := s.authorize(ctx, in.ID, rbac.InstanceManage); aerr == nil {
			return nil
		}
	}
	return err
}

// joinPack is the pack players need to join a server, or nil.
func (s *Server) joinPack(ctx context.Context, id string) *JoinPackView {
	p, err := s.d.Instances.Modpack(ctx, id)
	if err != nil {
		if !errors.Is(err, instances.ErrNoModpack) {
			s.d.Log.Warn("read a server's modpack", "instance", id, "err", err)
		}
		return nil
	}
	v := &JoinPackView{Name: p.Name, Version: p.Version, Minecraft: p.Minecraft, Download: p.Source == instances.SourceUpload}
	if page := webURL(p.PageURL); page != "" {
		switch p.Source {
		case mods.Modrinth:
			v.URL = page + "/version/" + url.PathEscape(p.VersionID)
		case mods.CurseForge:
			v.URL = page + "/files/" + url.PathEscape(p.VersionID)
		}
	}
	return v
}
