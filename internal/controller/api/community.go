// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/community"
	"github.com/azzzooiho/hearthkeep/internal/textdiff"
)

// CommunityTemplateView is an installed community template.
type CommunityTemplateView struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Repo        string    `json:"repo"`
	Commit      string    `json:"commit" doc:"The exact version of the repository that was reviewed"`
	Path        string    `json:"path"`
	HostNetwork bool      `json:"hostNetwork"`
	InstalledBy string    `json:"installedBy"`
	InstalledAt time.Time `json:"installedAt"`
	Problem     string    `json:"problem,omitempty" doc:"Why the panel cannot use it"`
	Servers     int       `json:"servers" doc:"How many servers use it"`
}

// FoundTemplateView is a template in a repository, for review.
type FoundTemplateView struct {
	Path        string            `json:"path"`
	Hash        string            `json:"hash" doc:"Identifies the reviewed text; send it back to install"`
	ID          string            `json:"id,omitempty"`
	Name        string            `json:"name,omitempty"`
	Summary     string            `json:"summary,omitempty"`
	Description string            `json:"description,omitempty"`
	Problem     string            `json:"problem,omitempty" doc:"Why it cannot be installed"`
	Review      *community.Review `json:"review,omitempty"`
	Content     string            `json:"content" doc:"The whole template"`
	Status      string            `json:"status" enum:"new,installed,update" doc:"installed: you have exactly this text; update: you have another version of it"`
	Changes     []textdiff.Line   `json:"changes" doc:"Differences to the installed version"`
}

// CommunityCheckView is what a repository offers.
type CommunityCheckView struct {
	Repo      string              `json:"repo"`
	Commit    string              `json:"commit"`
	Date      time.Time           `json:"date"`
	Templates []FoundTemplateView `json:"templates"`
}

type communityListOutput struct {
	Body struct {
		Templates []CommunityTemplateView `json:"templates"`
	}
}

func communityErr(err error) error {
	switch {
	case errors.Is(err, community.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, community.ErrRepo):
		return huma.Error502BadGateway(err.Error())
	case errors.Is(err, community.ErrChanged), errors.Is(err, community.ErrHostNetwork), errors.Is(err, community.ErrInUse):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, community.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	}
	return err
}

func (s *Server) registerCommunity(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Tags, op.Security = []string{"Templates"}, sessionSecurity
		return op
	}
	huma.Register(api, reg(huma.Operation{
		OperationID: "listCommunityTemplates", Method: http.MethodGet, Path: "/community-templates",
		Summary: "Templates installed from GitHub repositories", Errors: []int{401, 403},
	}), func(ctx context.Context, _ *struct{}) (*communityListOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		list, err := s.d.Store.CommunityTemplates(ctx)
		if err != nil {
			return nil, err
		}
		used, err := s.d.Store.Instances(ctx)
		if err != nil {
			return nil, err
		}
		out := &communityListOutput{}
		out.Body.Templates = []CommunityTemplateView{}
		for _, c := range list {
			v := CommunityTemplateView{ID: c.ID, Name: c.ID, Repo: c.Repo, Commit: c.Commit, Path: c.Path, HostNetwork: c.HostNetwork, InstalledBy: c.InstalledBy, InstalledAt: c.InstalledAt}
			if t, ok := s.d.Instances.Templates().Get(c.ID); ok && t.Community() {
				v.Name = t.Name
			} else {
				v.Problem = "This version of the panel cannot read it. Look for a newer version of the template."
			}
			for _, in := range used {
				if in.TemplateID == c.ID {
					v.Servers++
				}
			}
			out.Body.Templates = append(out.Body.Templates, v)
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "checkCommunityTemplates", Method: http.MethodPost, Path: "/community-templates/check",
		Summary: "Read a GitHub repository's templates for review", Description: "Installs nothing. The answer is for the repository's newest commit.",
		Errors: []int{401, 403, 422, 502},
	}), func(ctx context.Context, in *struct {
		Body struct {
			Repo string `json:"repo" maxLength:"200" doc:"owner/name or the repository's web address"`
		}
	}) (*struct{ Body CommunityCheckView }, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		r, err := s.d.Community.Check(ctx, in.Body.Repo)
		if err != nil {
			return nil, communityErr(err)
		}
		v := CommunityCheckView{Repo: r.Repo, Commit: r.Commit, Date: r.Date, Templates: []FoundTemplateView{}}
		for _, f := range r.Templates {
			t := FoundTemplateView{Path: f.Path, Hash: f.Hash, Problem: f.Problem, Content: f.Content, Status: "new", Changes: []textdiff.Line{}}
			if f.Template != nil {
				t.ID, t.Name, t.Summary, t.Description, t.Review = f.Template.ID, f.Template.Name, f.Template.Summary, f.Template.Description, &f.Review
			}
			if f.Installed != nil {
				t.Status = "update"
				if f.Installed.Content == f.Content {
					t.Status = "installed"
				} else {
					t.Changes = f.Changes
				}
			}
			v.Templates = append(v.Templates, t)
		}
		return &struct{ Body CommunityCheckView }{v}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "installCommunityTemplate", Method: http.MethodPost, Path: "/community-templates",
		Summary:     "Install a reviewed template, or update to it",
		Description: "Name exactly what was reviewed: the commit, the file and its hash. 409 when the text is another one, or when it shares the machine's network and acceptHostNetwork is not set.",
		Errors:      []int{401, 403, 409, 422, 502}, DefaultStatus: http.StatusNoContent,
	}), func(ctx context.Context, in *struct {
		Body struct {
			Repo              string `json:"repo" maxLength:"200"`
			Commit            string `json:"commit" pattern:"^[0-9a-f]{40}$"`
			Path              string `json:"path" maxLength:"500"`
			Hash              string `json:"hash" pattern:"^[0-9a-f]{64}$"`
			AcceptHostNetwork bool   `json:"acceptHostNetwork,omitempty" doc:"The admin separately agreed to sharing the machine's network"`
		}
	}) (*struct{}, error) {
		cur, err := requireAdmin(ctx)
		if err != nil {
			return nil, err
		}
		t, err := s.d.Community.Install(ctx, community.InstallRequest{
			Repo: in.Body.Repo, Commit: in.Body.Commit, Path: in.Body.Path, Hash: in.Body.Hash, AcceptHostNetwork: in.Body.AcceptHostNetwork, By: cur.User.Username,
		})
		if err != nil {
			return nil, communityErr(err)
		}
		s.audit(ctx, "template.install", t.ID, map[string]any{"source": t.Source, "hostNetwork": in.Body.AcceptHostNetwork})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "removeCommunityTemplate", Method: http.MethodDelete, Path: "/community-templates/{id}",
		Summary: "Remove a community template that no server uses", Errors: []int{401, 403, 404, 409}, DefaultStatus: http.StatusNoContent,
	}), func(ctx context.Context, in *struct {
		ID string `path:"id" maxLength:"48"`
	}) (*struct{}, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if err := s.d.Community.Remove(ctx, in.ID); err != nil {
			return nil, communityErr(err)
		}
		s.audit(ctx, "template.remove", in.ID, nil)
		return nil, nil
	})
}
