// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// ModView is a mod or plugin file on a server.
type ModView struct {
	File      string `json:"file" doc:"File name when turned on (ending in .jar)."`
	Name      string `json:"name"`
	Source    string `json:"source,omitempty" enum:"modrinth,hangar,curseforge" doc:"Empty for files put there by hand."`
	ProjectID string `json:"projectId,omitempty"`
	PageURL   string `json:"pageUrl,omitempty"`
	VersionID string `json:"versionId,omitempty"`
	Version   string `json:"version,omitempty"`
	Enabled   bool   `json:"enabled"`
	// Missing: the panel installed it, but the file is gone.
	Missing     bool       `json:"missing"`
	Dependency  bool       `json:"dependency" doc:"Installed because another mod needs it."`
	InstalledAt *time.Time `json:"installedAt,omitempty"`
	InstalledBy string     `json:"installedBy,omitempty"`
	Pack        bool       `json:"pack" doc:"Came with the server's modpack, which also updates it"`
}

func modView(m instances.InstalledMod) ModView {
	v := ModView{
		File: m.File, Name: m.Name, Source: m.Source, Pack: m.Pack, ProjectID: m.ProjectID, PageURL: m.PageURL,
		VersionID: m.VersionID, Version: m.Version, Enabled: m.Enabled, Missing: m.Missing,
		Dependency: m.Dependency, InstalledBy: m.InstalledBy,
	}
	if !m.InstalledAt.IsZero() {
		t := m.InstalledAt
		v.InstalledAt = &t
	}
	return v
}

type modsOutput struct {
	Body struct {
		Available bool   `json:"available" doc:"False when the server type takes no mods; message says why."`
		Message   string `json:"message,omitempty"`
		Label     string `json:"label,omitempty" doc:"Mods or Plugins."`
		Dir       string `json:"dir,omitempty"`
		// GameVersion is the Minecraft version mods must fit.
		GameVersion   string    `json:"gameVersion,omitempty"`
		Sources       []string  `json:"sources"`
		CurseForgeKey bool      `json:"curseforgeKey" doc:"Whether the panel has a CurseForge API key."`
		Mods          []ModView `json:"mods"`
	}
}

type modSearchInput struct {
	ID     string `path:"id"`
	Source string `query:"source" enum:"modrinth,hangar,curseforge" required:"true"`
	Query  string `query:"query" maxLength:"100"`
	Offset int    `query:"offset" minimum:"0" maximum:"10000"`
	Limit  int    `query:"limit" minimum:"0" maximum:"50" default:"20"`
}

type modSearchOutput struct {
	Body struct {
		Projects []mods.Project `json:"projects"`
		Total    int            `json:"total"`
	}
}

type modVersionsInput struct {
	ID      string `path:"id"`
	Source  string `query:"source" enum:"modrinth,hangar,curseforge" required:"true"`
	Project string `query:"project" required:"true" minLength:"1" maxLength:"64"`
}

type modVersionsOutput struct {
	Body struct {
		Versions []mods.Version `json:"versions"`
	}
}

type modInstallInput struct {
	ID   string `path:"id"`
	Body struct {
		Source    string `json:"source" enum:"modrinth,hangar,curseforge"`
		ProjectID string `json:"projectId" minLength:"1" maxLength:"64"`
		VersionID string `json:"versionId,omitempty" maxLength:"64" doc:"Empty installs the newest version that fits."`
	}
}

type modInstallOutput struct {
	Body struct {
		Installed []ModView `json:"installed" doc:"The mod and any mods it needed."`
	}
}

type modFileInput struct {
	ID   string `path:"id"`
	File string `path:"file" maxLength:"200"`
}

type modEnabledInput struct {
	ID   string `path:"id"`
	File string `path:"file" maxLength:"200"`
	Body struct {
		Enabled bool `json:"enabled"`
	}
}

// ModUpdateView is a newer version of an installed mod.
type ModUpdateView struct {
	File         string        `json:"file"`
	Current      string        `json:"current"`
	Latest       *mods.Version `json:"latest,omitempty"`
	Incompatible bool          `json:"incompatible" doc:"The installed version is not listed for this server's game version."`
}

type modUpdatesInput struct {
	ID      string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Refresh bool   `query:"refresh" doc:"Ask the sites again now"`
}

type modUpdateAllOutput struct {
	Body struct {
		Installed []ModView         `json:"installed"`
		Failed    map[string]string `json:"failed" doc:"Why a mod could not be checked or updated, by file"`
	}
}

type modUpdatesOutput struct {
	Body struct {
		Updates   []ModUpdateView   `json:"updates"`
		Errors    map[string]string `json:"errors" doc:"Mods that could not be checked, by file."`
		CheckedAt time.Time         `json:"checkedAt"`
	}
}

type integrationsOutput struct {
	Body struct {
		CurseForgeKey bool `json:"curseforgeKey"`
	}
}

type curseForgeKeyInput struct {
	Body struct {
		Key string `json:"key" minLength:"1" maxLength:"200" doc:"Stored encrypted; never shown again."`
	}
}

type curseForgeModsInput struct {
	IDs string `query:"ids" required:"true" pattern:"^[0-9]+(,[0-9]+){0,49}$" doc:"Up to 50 CurseForge project IDs, comma-separated."`
}

type curseForgeModsOutput struct {
	Body struct {
		Projects []mods.Project `json:"projects"`
	}
}

func (s *Server) modErr(err error) error {
	switch {
	case errors.Is(err, instances.ErrModNotFound), errors.Is(err, mods.ErrNotFound):
		return problem(404, err)
	case errors.Is(err, instances.ErrNoMods), errors.Is(err, instances.ErrNoSource), errors.Is(err, mods.ErrNoKey):
		return problem(422, err)
	case errors.Is(err, instances.ErrInvalid), errors.Is(err, instances.ErrNotFound), errors.Is(err, instances.ErrFileMissing),
		errors.Is(err, instances.ErrBusy), errors.Is(err, instances.ErrState), errors.Is(err, instances.ErrPortConflict),
		errors.Is(err, instances.ErrSite), errors.Is(err, instances.ErrAgent), errors.Is(err, context.Canceled):
		return s.instErr(err)
	case err != nil:
		// The site could not be reached or answered something odd.
		s.d.Log.Warn("mod site error", "err", err)
		return problem(502, err)
	}
	return nil
}

// curseForgeKey returns the panel's CurseForge API key, or "".
func (s *Server) curseForgeKey(ctx context.Context) (string, error) {
	if s.d.Box == nil {
		return "", nil
	}
	return s.d.Store.SecretSetting(ctx, s.d.Box, store.CurseForgeKeySetting)
}

func (s *Server) registerMods(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security = sessionSecurity
		if op.Tags == nil {
			op.Tags = []string{"Mods"}
		}
		return op
	}

	huma.Register(api, reg(huma.Operation{
		OperationID: "listMods", Method: http.MethodGet, Path: "/instances/{id}/mods",
		Summary: "List a server's mods or plugins", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *idPath) (*modsOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesRead); err != nil {
			return nil, err
		}
		out := &modsOutput{}
		out.Body.Sources, out.Body.Mods = []string{}, []ModView{}
		info, list, err := s.d.Instances.Mods(ctx, in.ID)
		if errors.Is(err, instances.ErrNoMods) {
			out.Body.Message = err.Error()
			return out, nil
		}
		if err != nil {
			return nil, s.modErr(err)
		}
		out.Body.Available = true
		out.Body.Label, out.Body.Dir, out.Body.GameVersion = info.Label, info.Dir, info.GameVersion
		out.Body.Sources = info.Sources
		out.Body.CurseForgeKey = info.CurseForgeKey
		for _, m := range list {
			out.Body.Mods = append(out.Body.Mods, modView(m))
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "searchMods", Method: http.MethodGet, Path: "/instances/{id}/mods/search",
		Summary:     "Search a site for mods or plugins that fit the server",
		Description: "An empty query lists the most downloaded.", Errors: []int{401, 403, 404, 422, 502},
	}), func(ctx context.Context, in *modSearchInput) (*modSearchOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesRead); err != nil {
			return nil, err
		}
		limit := in.Limit
		if limit == 0 {
			limit = 20
		}
		ps, total, err := s.d.Instances.SearchMods(ctx, in.ID, in.Source, strings.TrimSpace(in.Query), in.Offset, limit)
		if err != nil {
			return nil, s.modErr(err)
		}
		out := &modSearchOutput{}
		out.Body.Projects, out.Body.Total = ps, total
		if out.Body.Projects == nil {
			out.Body.Projects = []mods.Project{}
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "listModVersions", Method: http.MethodGet, Path: "/instances/{id}/mods/versions",
		Summary: "List a project's versions that fit the server, newest first", Errors: []int{401, 403, 404, 422, 502},
	}), func(ctx context.Context, in *modVersionsInput) (*modVersionsOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesRead); err != nil {
			return nil, err
		}
		vs, err := s.d.Instances.ModVersions(ctx, in.ID, in.Source, in.Project)
		if err != nil {
			return nil, s.modErr(err)
		}
		out := &modVersionsOutput{}
		out.Body.Versions = vs
		if vs == nil {
			out.Body.Versions = []mods.Version{}
		}
		return out, nil
	})

	installed := func(es []instances.ModEntry) *modInstallOutput {
		out := &modInstallOutput{}
		out.Body.Installed = []ModView{}
		for _, e := range es {
			out.Body.Installed = append(out.Body.Installed, modView(instances.InstalledMod{ModEntry: e, Enabled: true}))
		}
		return out
	}

	huma.Register(api, reg(huma.Operation{
		OperationID: "installMod", Method: http.MethodPost, Path: "/instances/{id}/mods",
		Summary:     "Install a mod or plugin",
		Description: "Downloads the file from the site, checks its checksum, and installs the mods it needs. A mod already installed is replaced. Restart the server to load it.",
		Errors:      []int{401, 403, 404, 422, 502},
	}), func(ctx context.Context, in *modInstallInput) (*modInstallOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite)
		if err != nil {
			return nil, err
		}
		es, err := s.d.Instances.InstallMod(ctx, in.ID, in.Body.Source, in.Body.ProjectID, in.Body.VersionID, cur.User.Username)
		for _, e := range es {
			s.audit(ctx, "mod.install", "instance:"+in.ID, map[string]any{"source": e.Source, "project": e.ProjectID, "name": e.Name, "version": e.Version, "file": e.File})
		}
		if err != nil {
			return nil, s.modErr(err)
		}
		return installed(es), nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "setModEnabled", Method: http.MethodPut, Path: "/instances/{id}/mods/{file}/enabled", DefaultStatus: http.StatusNoContent,
		Summary: "Turn a mod on or off", Description: "Renames the file. Restart the server to apply.", Errors: []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *modEnabledInput) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		if err := s.d.Instances.SetModEnabled(ctx, in.ID, in.File, in.Body.Enabled); err != nil {
			return nil, s.modErr(err)
		}
		s.audit(ctx, "mod.enable", "instance:"+in.ID, map[string]any{"file": in.File, "enabled": in.Body.Enabled})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "removeMod", Method: http.MethodDelete, Path: "/instances/{id}/mods/{file}", DefaultStatus: http.StatusNoContent,
		Summary: "Remove a mod", Errors: []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *modFileInput) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		if err := s.d.Instances.RemoveMod(ctx, in.ID, in.File); err != nil {
			return nil, s.modErr(err)
		}
		s.audit(ctx, "mod.remove", "instance:"+in.ID, map[string]any{"file": in.File})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "checkModUpdates", Method: http.MethodGet, Path: "/instances/{id}/mods/updates",
		Summary: "Check the sites for newer versions of the server's mods", Errors: []int{401, 403, 404, 422},
		Description: "Only versions that fit the server's game version. The answer is remembered for up to six hours unless refresh is set.",
	}), func(ctx context.Context, in *modUpdatesInput) (*modUpdatesOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesRead); err != nil {
			return nil, err
		}
		list, err := s.d.Instances.ModUpdates(ctx, in.ID, in.Refresh)
		if err != nil {
			return nil, s.modErr(err)
		}
		out := &modUpdatesOutput{}
		out.Body.Updates, out.Body.Errors, out.Body.CheckedAt = []ModUpdateView{}, list.Errs, list.CheckedAt
		for _, u := range list.Updates {
			v := ModUpdateView{File: u.File, Current: u.Current, Incompatible: u.Incompatible}
			if u.Latest.ID != "" {
				l := u.Latest
				v.Latest = &l
			}
			out.Body.Updates = append(out.Body.Updates, v)
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "updateMod", Method: http.MethodPost, Path: "/instances/{id}/mods/{file}/update",
		Summary: "Install the newest version of a mod that fits the server", Errors: []int{401, 403, 404, 422, 502},
	}), func(ctx context.Context, in *modFileInput) (*modInstallOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite)
		if err != nil {
			return nil, err
		}
		es, err := s.d.Instances.UpdateMod(ctx, in.ID, in.File, cur.User.Username)
		for _, e := range es {
			s.audit(ctx, "mod.install", "instance:"+in.ID, map[string]any{"source": e.Source, "project": e.ProjectID, "name": e.Name, "version": e.Version, "file": e.File})
		}
		if err != nil {
			return nil, s.modErr(err)
		}
		return installed(es), nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "updateAllMods", Method: http.MethodPost, Path: "/instances/{id}/mods/updates",
		Summary: "Install every update that fits the server", Errors: []int{401, 403, 404, 409, 422, 502},
		Description: "One that fails does not stop the others. Mods that are turned off are updated and stay off. Restart the server to load them.",
	}), func(ctx context.Context, in *idPath) (*modUpdateAllOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite)
		if err != nil {
			return nil, err
		}
		es, failed, err := s.d.Instances.UpdateAllMods(ctx, in.ID, cur.User.Username)
		for _, e := range es {
			s.audit(ctx, "mod.install", "instance:"+in.ID, map[string]any{"source": e.Source, "project": e.ProjectID, "name": e.Name, "version": e.Version, "file": e.File})
		}
		if err != nil {
			return nil, s.modErr(err)
		}
		out := &modUpdateAllOutput{}
		out.Body.Installed, out.Body.Failed = installed(es).Body.Installed, failed
		return out, nil
	})

	// ---- panel-wide: the CurseForge key and lookups ----

	sys := []string{"System"}
	huma.Register(api, reg(huma.Operation{
		OperationID: "getIntegrations", Method: http.MethodGet, Path: "/integrations", Tags: sys,
		Summary: "Which outside services the panel has keys for", Errors: []int{401},
	}), func(ctx context.Context, _ *struct{}) (*integrationsOutput, error) {
		if _, err := requireUser(ctx); err != nil {
			return nil, err
		}
		k, err := s.curseForgeKey(ctx)
		if err != nil {
			return nil, err
		}
		out := &integrationsOutput{}
		out.Body.CurseForgeKey = k != ""
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "setCurseForgeKey", Method: http.MethodPut, Path: "/integrations/curseforge-key", DefaultStatus: http.StatusNoContent, Tags: sys,
		Summary:     "Save the CurseForge API key (admins)",
		Description: "Get a key at console.curseforge.com. It is stored encrypted and never shown again.",
		Errors:      []int{401, 403},
	}), func(ctx context.Context, in *curseForgeKeyInput) (*struct{}, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if s.d.Box == nil {
			return nil, huma.Error500InternalServerError("secrets are not available")
		}
		if err := s.d.Store.SetSecretSetting(ctx, s.d.Box, store.CurseForgeKeySetting, strings.TrimSpace(in.Body.Key)); err != nil {
			return nil, err
		}
		s.audit(ctx, "integration.curseforge_key", "system", map[string]any{"set": true})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteCurseForgeKey", Method: http.MethodDelete, Path: "/integrations/curseforge-key", DefaultStatus: http.StatusNoContent, Tags: sys,
		Summary: "Remove the CurseForge API key (admins)", Errors: []int{401, 403},
	}), func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if s.d.Box == nil {
			return nil, huma.Error500InternalServerError("secrets are not available")
		}
		if err := s.d.Store.SetSecretSetting(ctx, s.d.Box, store.CurseForgeKeySetting, ""); err != nil {
			return nil, err
		}
		s.audit(ctx, "integration.curseforge_key", "system", map[string]any{"set": false})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "lookupCurseForgeMods", Method: http.MethodGet, Path: "/curseforge/mods",
		Summary:     "Look CurseForge projects up by ID",
		Description: "For showing the names in a server's mod list (ARK). Needs the panel's CurseForge key.",
		Errors:      []int{401, 422, 502},
	}), func(ctx context.Context, in *curseForgeModsInput) (*curseForgeModsOutput, error) {
		if _, err := requireUser(ctx); err != nil {
			return nil, err
		}
		cf, ok := s.d.Mods[mods.CurseForge].(*mods.CurseForgeSource)
		if !ok {
			return nil, problem(422, mods.ErrNoKey)
		}
		var ids []int64
		for _, p := range strings.Split(in.IDs, ",") {
			n, err := strconv.ParseInt(p, 10, 64)
			if err != nil {
				return nil, problem(422, say.Errorf("invalid ID %s", p))
			}
			ids = append(ids, n)
		}
		ps, err := cf.Projects(ctx, ids)
		if err != nil {
			return nil, s.modErr(err)
		}
		out := &curseForgeModsOutput{}
		out.Body.Projects = ps
		if ps == nil {
			out.Body.Projects = []mods.Project{}
		}
		return out, nil
	})
}
