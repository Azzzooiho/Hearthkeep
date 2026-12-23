// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
)

// CropsView is a server's offline crop growth.
type CropsView struct {
	Supported bool     `json:"supported"`
	TooOld    bool     `json:"tooOld" doc:"Not supported because of the Minecraft version"`
	Since     string   `json:"since" doc:"The oldest Minecraft version that works"`
	Enabled   bool     `json:"enabled"`
	Restart   bool     `json:"restart" doc:"The running server does not have it yet"`
	MaxHours  int      `json:"maxHours"`
	Percent   int      `json:"percent"`
	Off       []string `json:"off" doc:"Plants that do not catch up"`
	Kinds     []string `json:"kinds" doc:"Plants that can"`
}

type cropsOutput struct{ Body CropsView }

func (s *Server) cropsNow(ctx context.Context, id string) (*cropsOutput, error) {
	st, err := s.d.Instances.Crops(ctx, id)
	if err != nil {
		return nil, s.instErr(err)
	}
	return &cropsOutput{Body: CropsView{
		Supported: st.Supported, TooOld: st.TooOld, Since: instances.CropsSince, Enabled: st.Enabled, Restart: st.Restart,
		MaxHours: st.MaxHours, Percent: st.Percent, Off: append([]string{}, st.Off...), Kinds: instances.CropKinds,
	}}, nil
}

func (s *Server) registerCrops(api huma.API) {
	op := func(id, method, summary, description string) huma.Operation {
		return huma.Operation{
			OperationID: id, Method: method, Path: "/instances/{id}/crops", Tags: []string{"Instances"}, Security: sessionSecurity,
			Summary: summary, Description: description, Errors: []int{401, 403, 404, 409, 422, 502},
		}
	}
	huma.Register(api, op("getCrops", http.MethodGet, "Offline crop growth", "Whether fields catch up on the growth they missed while nobody was there."),
		func(ctx context.Context, in *idPath) (*cropsOutput, error) {
			if _, _, err := s.authorize(ctx, in.ID, rbac.Gamerules); err != nil {
				return nil, err
			}
			return s.cropsNow(ctx, in.ID)
		})
	huma.Register(api, op("setCrops", http.MethodPut, "Change offline crop growth",
		"Turning it on installs the panel's own small plugin; on and off need a restart. The other settings count at once."),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
			Body struct {
				Enabled  bool     `json:"enabled"`
				MaxHours int      `json:"maxHours" minimum:"1" maximum:"168"`
				Percent  int      `json:"percent" minimum:"10" maximum:"500"`
				Off      []string `json:"off" maxItems:"20"`
			}
		}) (*cropsOutput, error) {
			if _, _, err := s.authorize(ctx, in.ID, rbac.Gamerules); err != nil {
				return nil, err
			}
			b := in.Body
			if err := s.d.Instances.SetCrops(ctx, in.ID, instances.CropSettings{Enabled: b.Enabled, MaxHours: b.MaxHours, Percent: b.Percent, Off: b.Off}); err != nil {
				return nil, s.instErr(err)
			}
			s.audit(ctx, "crops.change", "instance:"+in.ID, map[string]any{"enabled": b.Enabled, "maxHours": b.MaxHours, "percent": b.Percent, "off": b.Off})
			return s.cropsNow(ctx, in.ID)
		})
}
