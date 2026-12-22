// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
)

const (
	searchTimeout  = 4 * time.Second
	filesPerServer = 8
	filesInTotal   = 24
)

// FoundFile is a file or folder that matches a search.
type FoundFile struct {
	InstanceID string `json:"instanceId"`
	Instance   string `json:"instance" doc:"The server's name"`
	Path       string `json:"path"`
	IsDir      bool   `json:"isDir"`
}

func (s *Server) registerSearch(api huma.API) {
	type searchOut struct {
		Body struct {
			Files []FoundFile `json:"files"`
		}
	}
	huma.Register(api, huma.Operation{
		OperationID: "searchFiles", Method: http.MethodGet, Path: "/search/files", Tags: []string{"Files"}, Security: sessionSecurity,
		Summary: "Find files by name",
		Description: "Looks for part of a file's name (or of its path, when the text contains a slash) on every server whose files you may read. " +
			"Returns the first few matches per server, those nearest to the top folder first. File contents are not searched.",
		Errors: []int{401, 503},
	}, func(ctx context.Context, in *struct {
		Q string `query:"q" required:"true" minLength:"2" maxLength:"100"`
	}) (*searchOut, error) {
		cur, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		set, err := s.perms(ctx, cur)
		if err != nil {
			return nil, err
		}
		out := &searchOut{}
		out.Body.Files = []FoundFile{}
		q := strings.TrimSpace(in.Q)
		if len(q) < 2 {
			return out, nil
		}
		all, err := s.d.Store.Instances(ctx)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, searchTimeout)
		defer cancel()
		// Reading many folders is slow on a disk: few searches at a time.
		select {
		case s.searches <- struct{}{}:
			defer func() { <-s.searches }()
		case <-ctx.Done():
			return nil, huma.Error503ServiceUnavailable("too many searches are running; try again in a moment")
		}
		for _, i := range all {
			if !set.Can(i.ID, rbac.FilesRead) {
				continue
			}
			found, err := s.d.Instances.SearchFiles(ctx, i.ID, q, filesPerServer)
			if ctx.Err() != nil {
				break // out of time: show what was found
			}
			if err != nil {
				s.d.Log.Warn("file search failed", "instance", i.ID, "err", err)
				continue
			}
			for _, f := range found {
				out.Body.Files = append(out.Body.Files, FoundFile{InstanceID: i.ID, Instance: i.Name, Path: f.Path, IsDir: f.IsDir})
			}
			if len(out.Body.Files) >= filesInTotal {
				break
			}
		}
		return out, nil
	})
}
