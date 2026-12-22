// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"mime"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
)

// FileView is a file or directory in an instance's data directory.
type FileView struct {
	Name       string    `json:"name"`
	Path       string    `json:"path" doc:"Relative to the instance's data directory"`
	IsDir      bool      `json:"isDir"`
	Symlink    bool      `json:"symlink" doc:"Symbolic links are listed but never followed"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modifiedAt"`
	Mode       uint32    `json:"mode"`
}

func fileView(f instances.FileInfo) FileView {
	return FileView{Name: f.Name, Path: f.Path, IsDir: f.IsDir, Symlink: f.Symlink, Size: f.Size, ModifiedAt: f.ModTime, Mode: f.Mode}
}

type pathQuery struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Path string `query:"path" maxLength:"4096" doc:"Relative path; empty is the data directory itself"`
}

type fileListOutput struct {
	Body struct {
		Path    string     `json:"path"`
		Entries []FileView `json:"entries"`
	}
}

type textFileOutput struct {
	Body struct {
		File     FileView `json:"file"`
		Content  string   `json:"content"`
		Encoding string   `json:"encoding" doc:"How the file is stored (utf8, utf8bom, utf16le, …); saving keeps it"`
		Hash     string   `json:"hash" doc:"Send back when saving to detect changes made in the meantime"`
	}
}

type textFileInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Path    string `json:"path" minLength:"1" maxLength:"4096"`
		Content string `json:"content" maxLength:"4194304"`
		Hash    string `json:"hash,omitempty" doc:"The hash the file had when opened; empty creates or overwrites"`
	}
}

type textSavedOutput struct {
	Body struct {
		Hash string `json:"hash"`
	}
}

type uploadInput struct {
	ID      string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Path    string `query:"path" required:"true" minLength:"1" maxLength:"4096"`
	Offset  int64  `query:"offset" minimum:"0" doc:"Where this chunk starts; chunks must be sent in order"`
	Final   bool   `query:"final" doc:"Set on the last chunk; the file appears under its name only then"`
	RawBody []byte `contentType:"application/octet-stream"`
}

type uploadOutput struct {
	Body struct {
		Size int64 `json:"size" doc:"Bytes received so far"`
	}
}

type pathBody struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Path string `json:"path" minLength:"1" maxLength:"4096"`
	}
}

type moveBody struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		From string `json:"from" minLength:"1" maxLength:"4096"`
		To   string `json:"to" minLength:"1" maxLength:"4096"`
	}
}

type pathsBody struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Paths []string `json:"paths" minItems:"1" maxItems:"1000"`
	}
}

type extractBody struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Path        string `json:"path" minLength:"1" maxLength:"4096" doc:"A .zip (also .jar, .mrpack, .mcpack, .mcaddon, .mcworld), .tar or .tar.gz file"`
		Destination string `json:"destination" maxLength:"4096" doc:"Directory to extract into; empty is the data directory"`
	}
}

type compressBody struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Paths       []string `json:"paths" minItems:"1" maxItems:"1000"`
		Destination string   `json:"destination" minLength:"1" maxLength:"4096" doc:"The .zip file to create"`
	}
}

type archiveOutput struct {
	Body struct {
		Files uint64 `json:"files"`
		Bytes uint64 `json:"bytes"`
	}
}

func (s *Server) registerFiles(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security = sessionSecurity
		op.Tags = []string{"Files"}
		return op
	}
	m := func() *instances.Manager { return s.d.Instances }

	huma.Register(api, reg(huma.Operation{
		OperationID: "listFiles", Method: http.MethodGet, Path: "/instances/{id}/files",
		Summary: "List a directory", Errors: []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *pathQuery) (*fileListOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesRead); err != nil {
			return nil, err
		}
		list, err := m().ListFiles(ctx, in.ID, in.Path)
		if err != nil {
			return nil, s.instErr(err)
		}
		out := &fileListOutput{}
		out.Body.Path = in.Path
		out.Body.Entries = []FileView{}
		for _, f := range list {
			out.Body.Entries = append(out.Body.Entries, fileView(f))
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "readTextFile", Method: http.MethodGet, Path: "/instances/{id}/files/text",
		Summary: "Open a text file (up to 4 MiB) for editing", Errors: []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *pathQuery) (*textFileOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesRead); err != nil {
			return nil, err
		}
		f, err := m().ReadText(ctx, in.ID, in.Path)
		if err != nil {
			return nil, s.instErr(err)
		}
		out := &textFileOutput{}
		out.Body.File, out.Body.Content, out.Body.Hash = fileView(f.Info), f.Content, f.Hash
		out.Body.Encoding = f.Encoding
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "writeTextFile", Method: http.MethodPut, Path: "/instances/{id}/files/text",
		Summary: "Save a text file", MaxBodyBytes: instances.MaxTextSize + 64<<10,
		Description: "With hash, the save fails with 409 if the file changed since it was opened.",
		Errors:      []int{401, 403, 404, 409, 422},
	}), func(ctx context.Context, in *textFileInput) (*textSavedOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite)
		if err != nil {
			return nil, err
		}
		h, err := m().WriteText(instances.WithEditor(ctx, cur.User.Username), in.ID, in.Body.Path, in.Body.Content, in.Body.Hash)
		if err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "file.write", "instance:"+in.ID, map[string]any{"path": in.Body.Path})
		out := &textSavedOutput{}
		out.Body.Hash = h
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "downloadFile", Method: http.MethodGet, Path: "/instances/{id}/files/download",
		Summary: "Download a file", Errors: []int{401, 403, 404, 422},
		Responses: map[string]*huma.Response{"200": {
			Description: "The file",
			Content:     map[string]*huma.MediaType{"application/octet-stream": {}},
		}},
	}), func(ctx context.Context, in *pathQuery) (*huma.StreamResponse, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesRead); err != nil {
			return nil, err
		}
		info, err := m().StatFile(ctx, in.ID, in.Path)
		if err != nil {
			return nil, s.instErr(err)
		}
		if info.IsDir {
			return nil, huma.Error422UnprocessableEntity("this is a directory: compress it to a zip file first")
		}
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			hc.SetHeader("Content-Type", "application/octet-stream")
			hc.SetHeader("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": info.Name}))
			hc.SetHeader("X-Content-Type-Options", "nosniff")
			if err := m().Download(hc.Context(), in.ID, in.Path, hc.BodyWriter()); err != nil {
				s.d.Log.Warn("download failed", "instance", in.ID, "path", in.Path, "err", err)
			}
		}}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "uploadFile", Method: http.MethodPut, Path: "/instances/{id}/files/upload",
		Summary:      "Upload a file in chunks of up to 8 MiB",
		Description:  "Send the chunks in order with their offset and mark the last one final. The body is the raw bytes.",
		MaxBodyBytes: instances.MaxUploadChunk,
		Errors:       []int{401, 403, 404, 409, 413, 422},
	}), func(ctx context.Context, in *uploadInput) (*uploadOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		size, err := m().UploadChunk(ctx, in.ID, in.Path, in.Offset, in.RawBody, in.Final)
		if err != nil {
			return nil, s.instErr(err)
		}
		if in.Final {
			s.audit(ctx, "file.upload", "instance:"+in.ID, map[string]any{"path": in.Path, "size": size})
		}
		out := &uploadOutput{}
		out.Body.Size = size
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "makeDirectory", Method: http.MethodPost, Path: "/instances/{id}/files/mkdir", DefaultStatus: http.StatusNoContent,
		Summary: "Create a directory", Errors: []int{401, 403, 404, 409, 422},
	}), func(ctx context.Context, in *pathBody) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		if err := m().MakeDir(ctx, in.ID, in.Body.Path); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "file.mkdir", "instance:"+in.ID, map[string]any{"path": in.Body.Path})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "moveFile", Method: http.MethodPost, Path: "/instances/{id}/files/move", DefaultStatus: http.StatusNoContent,
		Summary: "Rename or move a file or directory", Errors: []int{401, 403, 404, 409, 422},
	}), func(ctx context.Context, in *moveBody) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		if err := m().Move(ctx, in.ID, in.Body.From, in.Body.To); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "file.move", "instance:"+in.ID, map[string]any{"from": in.Body.From, "to": in.Body.To})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteFiles", Method: http.MethodPost, Path: "/instances/{id}/files/delete", DefaultStatus: http.StatusNoContent,
		Summary: "Delete files and directories", Errors: []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *pathsBody) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		if err := m().DeleteFiles(ctx, in.ID, in.Body.Paths); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "file.delete", "instance:"+in.ID, map[string]any{"paths": in.Body.Paths})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "extractArchive", Method: http.MethodPost, Path: "/instances/{id}/files/extract",
		Summary:     "Extract an archive",
		Description: "Links inside the archive are skipped. Existing files are overwritten.",
		Errors:      []int{401, 403, 404, 409, 422},
	}), func(ctx context.Context, in *extractBody) (*archiveOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		n, b, err := m().Extract(ctx, in.ID, in.Body.Path, in.Body.Destination)
		if err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "file.extract", "instance:"+in.ID, map[string]any{"path": in.Body.Path, "destination": in.Body.Destination})
		out := &archiveOutput{}
		out.Body.Files, out.Body.Bytes = n, b
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "compressFiles", Method: http.MethodPost, Path: "/instances/{id}/files/compress",
		Summary: "Pack files and directories into a zip file", Errors: []int{401, 403, 404, 409, 422},
	}), func(ctx context.Context, in *compressBody) (*archiveOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		n, b, err := m().Compress(ctx, in.ID, in.Body.Paths, in.Body.Destination)
		if err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "file.compress", "instance:"+in.ID, map[string]any{"paths": in.Body.Paths, "destination": in.Body.Destination})
		out := &archiveOutput{}
		out.Body.Files, out.Body.Bytes = n, b
		return out, nil
	})
}
