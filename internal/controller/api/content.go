// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/textdiff"
)

// FileVersionView is an earlier or the current version of a text file.
type FileVersionView struct {
	ID      int64     `json:"id"`
	Path    string    `json:"path"`
	At      time.Time `json:"at"`
	By      string    `json:"by,omitempty" doc:"The user who made the change in the panel"`
	Source  string    `json:"source" enum:"before,form,editor,undo,panel,outside" doc:"How it changed: before is the file before its first known change; outside is the game, SFTP or a change by hand"`
	Current bool      `json:"current" doc:"The newest version the panel knows"`
}

type historyInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Path string `query:"path" required:"true" minLength:"1" maxLength:"4096"`
}

type historyOutput struct {
	Body struct {
		Versions []FileVersionView `json:"versions"`
	}
}

type versionInput struct {
	ID      string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Version int64  `path:"version" minimum:"1"`
}

type diffOutput struct {
	Body struct {
		Lines []textdiff.Line `json:"lines" doc:"Changes since the version before; passwords are hidden"`
	}
}

// WorldView is a world on a server or in an uploaded file.
type WorldView struct {
	Folder  string    `json:"folder"`
	Name    string    `json:"name"`
	Version string    `json:"version,omitempty" doc:"The game version that last saved it"`
	Active  bool      `json:"active" doc:"The world the server uses"`
	Newer   bool      `json:"newer" doc:"Last saved by a newer game version than the server's"`
	SavedAt time.Time `json:"savedAt"`
}

func worldViews(ws []instances.World) []WorldView {
	out := []WorldView{}
	for _, w := range ws {
		out = append(out, WorldView{Folder: w.Folder, Name: w.Name, Version: w.Version, Active: w.Active, Newer: w.Newer, SavedAt: w.SavedAt})
	}
	return out
}

type worldsOutput struct {
	Body struct {
		Worlds []WorldView `json:"worlds"`
	}
}

type worldUploadInput struct {
	ID      string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Name    string `query:"name" required:"true" minLength:"1" maxLength:"255" doc:"The file's name; its ending says what it is"`
	Offset  int64  `query:"offset" minimum:"0"`
	Final   bool   `query:"final"`
	RawBody []byte `contentType:"application/octet-stream"`
}

type worldCheckInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Name string `json:"name" minLength:"1" maxLength:"255" doc:"The name of the uploaded file"`
	}
}

type worldImportInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Folder      string `json:"folder" maxLength:"4096" doc:"The folder of one of the worlds the check found"`
		AcceptNewer bool   `json:"acceptNewer,omitempty" doc:"Import a world from a newer game version anyway"`
	}
}

type worldOutput struct{ Body WorldView }

type worldDownloadInput struct {
	ID     string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Folder string `query:"folder" required:"true" minLength:"1" maxLength:"255"`
}

// PresetView is a set of settings saved under a name.
type PresetView struct {
	ID         int64          `json:"id"`
	TemplateID string         `json:"templateId"`
	Name       string         `json:"name"`
	Settings   map[string]any `json:"settings"`
	CreatedAt  time.Time      `json:"createdAt"`
	CreatedBy  string         `json:"createdBy"`
	CanDelete  bool           `json:"canDelete"`
}

type presetsOutput struct {
	Body struct {
		Presets []PresetView `json:"presets"`
	}
}

type presetInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Name    string `json:"name" minLength:"1" maxLength:"60"`
		Replace bool   `json:"replace,omitempty" doc:"Overwrite your preset of the same name"`
	}
}

type presetOutput struct{ Body PresetView }

type presetPath struct {
	Preset int64 `path:"preset" minimum:"1"`
}

func ownsPreset(cur *auth.Current, p store.Preset) bool {
	return cur.User.IsAdmin || p.CreatedBy != "" && p.CreatedBy == cur.User.Username
}

func presetView(cur *auth.Current, p store.Preset) PresetView {
	return PresetView{ID: p.ID, TemplateID: p.TemplateID, Name: p.Name, Settings: p.Settings, CreatedAt: p.CreatedAt, CreatedBy: p.CreatedBy, CanDelete: ownsPreset(cur, p)}
}

// authorizeFile allows what the file permission p allows. Files the
// settings form writes are also open to people who may change settings.
func (s *Server) authorizeFile(ctx context.Context, id, path string, p rbac.Perm) (*auth.Current, error) {
	cur, _, err := s.authorize(ctx, id, p)
	if err != nil && s.d.Instances.IsConfigFile(ctx, id, path) {
		if cur, _, serr := s.authorize(ctx, id, rbac.Settings); serr == nil {
			return cur, nil
		}
	}
	return cur, err
}

// fileVersion finds a version and checks the permission on its file.
func (s *Server) fileVersion(ctx context.Context, in *versionInput, p rbac.Perm) (*auth.Current, store.FileVersion, error) {
	if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
		return nil, store.FileVersion{}, err
	}
	v, err := s.d.Instances.FileVersion(ctx, in.ID, in.Version)
	if err != nil {
		return nil, v, s.contentErr(err)
	}
	cur, err := s.authorizeFile(ctx, in.ID, v.Path, p)
	return cur, v, err
}

func (s *Server) contentErr(err error) error {
	switch {
	case errors.Is(err, instances.ErrVersionNotFound), errors.Is(err, instances.ErrPresetNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, instances.ErrPresetExists), errors.Is(err, instances.ErrNewerWorld):
		return huma.Error409Conflict(err.Error())
	}
	return s.instErr(err)
}

// registerContent adds the file history, worlds and presets.
func (s *Server) registerContent(api huma.API) {
	reg := func(tag string, op huma.Operation) huma.Operation {
		op.Security = sessionSecurity
		op.Tags = []string{tag}
		return op
	}
	m := s.d.Instances

	huma.Register(api, reg("Files", huma.Operation{
		OperationID: "listFileVersions", Method: http.MethodGet, Path: "/instances/{id}/history",
		Summary: "List the versions of a text file, newest first", Errors: []int{401, 403, 404},
		Description: "The panel keeps up to 50 versions of each file it changes. Files of the settings form can also be read with the settings permission.",
	}), func(ctx context.Context, in *historyInput) (*historyOutput, error) {
		if _, err := s.authorizeFile(ctx, in.ID, in.Path, rbac.FilesRead); err != nil {
			return nil, err
		}
		vs, err := m.FileVersions(ctx, in.ID, in.Path)
		if err != nil {
			return nil, s.contentErr(err)
		}
		out := &historyOutput{}
		out.Body.Versions = []FileVersionView{}
		for i, v := range vs {
			out.Body.Versions = append(out.Body.Versions, FileVersionView{ID: v.ID, Path: v.Path, At: v.CreatedAt, By: v.CreatedBy, Source: v.Source, Current: i == 0})
		}
		return out, nil
	})

	huma.Register(api, reg("Files", huma.Operation{
		OperationID: "getFileVersionChanges", Method: http.MethodGet, Path: "/instances/{id}/history/{version}",
		Summary: "See what a version changed", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *versionInput) (*diffOutput, error) {
		if _, _, err := s.fileVersion(ctx, in, rbac.FilesRead); err != nil {
			return nil, err
		}
		lines, err := m.VersionDiff(ctx, in.ID, in.Version)
		if err != nil {
			return nil, s.contentErr(err)
		}
		out := &diffOutput{}
		out.Body.Lines = lines
		return out, nil
	})

	huma.Register(api, reg("Files", huma.Operation{
		OperationID: "restoreFileVersion", Method: http.MethodPost, Path: "/instances/{id}/history/{version}/restore", DefaultStatus: http.StatusNoContent,
		Summary: "Put a file back to an earlier version", Errors: []int{401, 403, 404, 409},
	}), func(ctx context.Context, in *versionInput) (*struct{}, error) {
		cur, v, err := s.fileVersion(ctx, in, rbac.FilesWrite)
		if err != nil {
			return nil, err
		}
		if _, err := m.RestoreVersion(instances.WithEditor(ctx, cur.User.Username), in.ID, in.Version); err != nil {
			return nil, s.contentErr(err)
		}
		s.audit(ctx, "file.restore", "instance:"+in.ID, map[string]any{"path": v.Path, "from": v.CreatedAt.UTC().Format(time.RFC3339)})
		return nil, nil
	})

	// ---- worlds ----

	huma.Register(api, reg("Worlds", huma.Operation{
		OperationID: "listWorlds", Method: http.MethodGet, Path: "/instances/{id}/worlds",
		Summary: "List a server's worlds", Errors: []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *idPath) (*worldsOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesRead); err != nil {
			return nil, err
		}
		ws, err := m.Worlds(ctx, in.ID)
		if err != nil {
			return nil, s.contentErr(err)
		}
		out := &worldsOutput{}
		out.Body.Worlds = worldViews(ws)
		return out, nil
	})

	huma.Register(api, reg("Worlds", huma.Operation{
		OperationID: "uploadWorld", Method: http.MethodPut, Path: "/instances/{id}/worlds/upload",
		Summary: "Upload a world in chunks of up to 8 MiB", MaxBodyBytes: instances.MaxUploadChunk,
		Description: "Works like uploadFile. Call checkWorld after the last chunk, then importWorld or discardWorld.",
		Errors:      []int{401, 403, 404, 409, 413, 422},
	}), func(ctx context.Context, in *worldUploadInput) (*uploadOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		size, err := m.UploadWorld(ctx, in.ID, in.Name, in.Offset, in.RawBody, in.Final)
		if err != nil {
			return nil, s.contentErr(err)
		}
		out := &uploadOutput{}
		out.Body.Size = size
		return out, nil
	})

	huma.Register(api, reg("Worlds", huma.Operation{
		OperationID: "checkWorld", Method: http.MethodPost, Path: "/instances/{id}/worlds/check",
		Summary: "Unpack an uploaded file and list the worlds in it", Errors: []int{401, 403, 404, 409, 422},
	}), func(ctx context.Context, in *worldCheckInput) (*worldsOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		ws, err := m.CheckWorld(ctx, in.ID, in.Body.Name)
		if err != nil {
			return nil, s.contentErr(err)
		}
		out := &worldsOutput{}
		out.Body.Worlds = worldViews(ws)
		return out, nil
	})

	huma.Register(api, reg("Worlds", huma.Operation{
		OperationID: "importWorld", Method: http.MethodPost, Path: "/instances/{id}/worlds/import",
		Summary:     "Add an uploaded world to a stopped server and use it",
		Description: "The world gets a folder of its own; the old world stays. Needs the files.write and settings permissions.",
		Errors:      []int{401, 403, 404, 409, 422},
	}), func(ctx context.Context, in *worldImportInput) (*worldOutput, error) {
		cur, set, err := s.authorize(ctx, in.ID, rbac.FilesWrite)
		if err != nil {
			return nil, err
		}
		if !set.Can(in.ID, rbac.Settings) {
			return nil, huma.Error403Forbidden("you do not have the settings permission on this server")
		}
		w, err := m.ImportWorld(instances.WithEditor(ctx, cur.User.Username), in.ID, instances.ImportRequest{Folder: in.Body.Folder, AcceptNewer: in.Body.AcceptNewer})
		if err != nil {
			return nil, s.contentErr(err)
		}
		s.audit(ctx, "world.import", "instance:"+in.ID, map[string]any{"world": w.Folder})
		return &worldOutput{Body: worldViews([]instances.World{w})[0]}, nil
	})

	huma.Register(api, reg("Worlds", huma.Operation{
		OperationID: "discardWorld", Method: http.MethodDelete, Path: "/instances/{id}/worlds/upload", DefaultStatus: http.StatusNoContent,
		Summary: "Remove an uploaded world that was not imported", Errors: []int{401, 403, 404, 409, 422},
	}), func(ctx context.Context, in *idPath) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		if err := m.DiscardWorld(ctx, in.ID); err != nil {
			return nil, s.contentErr(err)
		}
		return nil, nil
	})

	huma.Register(api, reg("Worlds", huma.Operation{
		OperationID: "downloadWorld", Method: http.MethodGet, Path: "/instances/{id}/worlds/download",
		Summary:     "Download a world",
		Description: "A .zip for Java Edition, a .mcworld for Bedrock. The server must be stopped if it uses the world.",
		Errors:      []int{401, 403, 404, 409, 422},
		Responses: map[string]*huma.Response{"200": {
			Description: "The world",
			Content:     map[string]*huma.MediaType{"application/octet-stream": {}},
		}},
	}), func(ctx context.Context, in *worldDownloadInput) (*huma.StreamResponse, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesRead); err != nil {
			return nil, err
		}
		name, fetch, err := m.PackWorld(ctx, in.ID, in.Folder)
		if err != nil {
			return nil, s.contentErr(err)
		}
		s.audit(ctx, "world.download", "instance:"+in.ID, map[string]any{"world": in.Folder})
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			hc.SetHeader("Content-Type", "application/octet-stream")
			hc.SetHeader("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
			hc.SetHeader("X-Content-Type-Options", "nosniff")
			if err := fetch(hc.Context(), hc.BodyWriter()); err != nil {
				s.d.Log.Warn("world download failed", "instance", in.ID, "err", err)
			}
		}}, nil
	})

	// ---- presets ----

	huma.Register(api, reg("Presets", huma.Operation{
		OperationID: "listPresets", Method: http.MethodGet, Path: "/presets",
		Summary: "List saved presets", Errors: []int{401, 403},
		Description: "For people who may create servers.",
	}), func(ctx context.Context, _ *struct{}) (*presetsOutput, error) {
		cur, _, err := s.authorizeGlobal(ctx, rbac.CreateInstances)
		if err != nil {
			return nil, err
		}
		ps, err := m.Presets(ctx)
		if err != nil {
			return nil, err
		}
		out := &presetsOutput{}
		out.Body.Presets = []PresetView{}
		for _, p := range ps {
			out.Body.Presets = append(out.Body.Presets, presetView(cur, p))
		}
		return out, nil
	})

	huma.Register(api, reg("Presets", huma.Operation{
		OperationID: "savePreset", Method: http.MethodPost, Path: "/instances/{id}/presets", DefaultStatus: http.StatusCreated,
		Summary:     "Save a server's settings as a preset",
		Description: "Names, passwords, accounts, the world and ports are left out.",
		Errors:      []int{401, 403, 404, 409, 422},
	}), func(ctx context.Context, in *presetInput) (*presetOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.Settings)
		if err != nil {
			return nil, err
		}
		if in.Body.Replace {
			inst, err := m.Get(ctx, in.ID)
			if err != nil {
				return nil, s.instErr(err)
			}
			ps, err := m.Presets(ctx)
			if err != nil {
				return nil, err
			}
			for _, p := range ps {
				if p.TemplateID == inst.TemplateID && strings.EqualFold(p.Name, strings.TrimSpace(in.Body.Name)) && !ownsPreset(cur, p) {
					return nil, huma.Error403Forbidden("this preset belongs to " + p.CreatedBy + ". Pick another name.")
				}
			}
		}
		p, err := m.SavePreset(ctx, in.ID, in.Body.Name, cur.User.Username, in.Body.Replace)
		if err != nil {
			return nil, s.contentErr(err)
		}
		s.audit(ctx, "preset.save", "instance:"+in.ID, map[string]any{"preset": p.Name})
		return &presetOutput{Body: presetView(cur, p)}, nil
	})

	huma.Register(api, reg("Presets", huma.Operation{
		OperationID: "deletePreset", Method: http.MethodDelete, Path: "/presets/{preset}", DefaultStatus: http.StatusNoContent,
		Summary: "Delete a preset you saved (administrators: any)", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *presetPath) (*struct{}, error) {
		cur, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		ps, err := m.Presets(ctx)
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			if p.ID != in.Preset {
				continue
			}
			if !ownsPreset(cur, p) {
				return nil, huma.Error403Forbidden("only the person who saved this preset or an administrator can delete it")
			}
			if err := m.DeletePreset(ctx, p.ID); err != nil {
				return nil, s.contentErr(err)
			}
			s.audit(ctx, "preset.delete", "preset", map[string]any{"preset": p.Name, "game": p.TemplateID})
			return nil, nil
		}
		return nil, huma.Error404NotFound(instances.ErrPresetNotFound.Error())
	})
}
