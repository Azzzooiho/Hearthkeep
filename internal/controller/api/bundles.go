// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
)

// BundleView is a set of plugins for a server.
type BundleView struct {
	ID        string             `json:"id"`
	Title     string             `json:"title"`
	Summary   string             `json:"summary"`
	Installed bool               `json:"installed" doc:"At least one plugin came with this bundle"`
	Plugins   []BundlePluginView `json:"plugins"`
}

// BundlePluginView is one plugin of a bundle.
type BundlePluginView struct {
	Project    string   `json:"project"`
	Name       string   `json:"name"`
	Help       string   `json:"help" doc:"What it does"`
	State      string   `json:"state" enum:"installed,ready,not_ready,unknown"`
	Version    string   `json:"version,omitempty" doc:"The version that is installed or would be"`
	SimilarTo  string   `json:"similarTo,omitempty" doc:"An installed plugin that does the same job"`
	FromBundle bool     `json:"fromBundle" doc:"This bundle installed it, so removing the bundle removes it"`
	Data       []string `json:"data" doc:"Its data folders on the server"`
}

type bundlesOutput struct {
	Body struct {
		Bundles []BundleView `json:"bundles"`
	}
}

// BundlePath names a bundle on a server.
type BundlePath struct {
	ID     string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Bundle string `path:"bundle" pattern:"^[a-z][a-z0-9-]{1,39}$"`
}

type installBundleInput struct {
	BundlePath
	Body struct {
		Projects []string `json:"projects" minItems:"1" maxItems:"50" doc:"The plugins to install, by project"`
	}
}

type removeBundleInput struct {
	BundlePath
	DeleteData bool `query:"deleteData" doc:"Also delete the plugins' data, such as homes and land claims. This cannot be undone."`
}

type bundleChangeOutput struct {
	Body struct {
		Names []string `json:"names" doc:"The plugins that were installed or removed"`
	}
}

func (s *Server) registerBundles(api huma.API) {
	tags := []string{"Mods"}
	huma.Register(api, huma.Operation{
		OperationID: "listBundles", Method: http.MethodGet, Path: "/instances/{id}/bundles", Tags: tags, Security: sessionSecurity,
		Summary: "Plugin bundles for this server's type", Errors: []int{401, 403, 404, 502},
	}, func(ctx context.Context, in *idPath) (*bundlesOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesRead); err != nil {
			return nil, err
		}
		out := &bundlesOutput{}
		out.Body.Bundles = []BundleView{}
		list, err := s.d.Instances.Bundles(ctx, in.ID)
		if errors.Is(err, instances.ErrNoMods) {
			return out, nil
		}
		if err != nil {
			return nil, s.modErr(err)
		}
		for _, b := range list {
			v := BundleView{ID: b.ID, Title: b.Name, Summary: b.Summary, Installed: b.Installed, Plugins: []BundlePluginView{}}
			for _, p := range b.Plugins {
				pv := BundlePluginView{
					Project: p.Project, Name: p.Name, Help: p.Help, State: string(p.State), Version: p.Version,
					SimilarTo: p.SimilarTo, FromBundle: p.FromBundle, Data: p.DataFound,
				}
				if pv.Data == nil {
					pv.Data = []string{}
				}
				v.Plugins = append(v.Plugins, pv)
			}
			out.Body.Bundles = append(out.Body.Bundles, v)
		}
		return out, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "installBundle", Method: http.MethodPost, Path: "/instances/{id}/bundles/{bundle}", Tags: tags, Security: sessionSecurity,
		Summary:     "Install a bundle's plugins",
		Description: "Also installs what they need and writes starting settings. Plugins that are there already are left alone.",
		Errors:      []int{401, 403, 404, 409, 422, 502},
	}, func(ctx context.Context, in *installBundleInput) (*bundleChangeOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite)
		if err != nil {
			return nil, err
		}
		names, err := s.d.Instances.InstallBundle(ctx, in.ID, in.Bundle, in.Body.Projects, cur.User.Username)
		if len(names) > 0 {
			s.audit(ctx, "bundle.install", "instance:"+in.ID, map[string]any{"bundle": in.Bundle, "plugins": names})
		}
		if err != nil {
			return nil, s.modErr(err)
		}
		out := &bundleChangeOutput{}
		out.Body.Names = names
		return out, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "removeBundle", Method: http.MethodDelete, Path: "/instances/{id}/bundles/{bundle}", Tags: tags, Security: sessionSecurity,
		Summary:     "Remove the plugins a bundle brought",
		Description: "Plugins that were installed separately stay, and so does all data unless deleteData is set.",
		Errors:      []int{401, 403, 404, 409, 422, 502},
	}, func(ctx context.Context, in *removeBundleInput) (*bundleChangeOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		names, err := s.d.Instances.RemoveBundle(ctx, in.ID, in.Bundle, in.DeleteData)
		if len(names) > 0 {
			s.audit(ctx, "bundle.remove", "instance:"+in.ID, map[string]any{"bundle": in.Bundle, "plugins": names, "data": in.DeleteData})
		}
		if err != nil {
			return nil, s.modErr(err)
		}
		out := &bundleChangeOutput{}
		out.Body.Names = names
		return out, nil
	})
}
