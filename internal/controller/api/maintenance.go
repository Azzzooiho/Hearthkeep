// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
)

// MaintenanceView is the maintenance mode of the whole panel.
type MaintenanceView struct {
	On    bool       `json:"on"`
	By    string     `json:"by,omitempty" doc:"Who turned it on"`
	Since *time.Time `json:"since,omitempty"`
}

type maintenanceOutput struct {
	Body MaintenanceView
}

type maintenanceBody struct {
	On bool `json:"on"`
}

func maintenanceView(p instances.PanelMaintenance) *maintenanceOutput {
	return &maintenanceOutput{Body: MaintenanceView{On: p.On, By: p.By, Since: timeOrNil(p.Since)}}
}

func (s *Server) registerMaintenance(api huma.API) {
	const about = "While on, only administrators can start or restart servers, and nothing starts on its own: no start with the panel, " +
		"restart after a crash, scheduled start, or waking up. Running servers keep running and can still be stopped."
	huma.Register(api, huma.Operation{
		OperationID: "getMaintenance", Method: http.MethodGet, Path: "/system/maintenance", Tags: []string{"System"}, Security: sessionSecurity,
		Summary: "Whether the whole panel is in maintenance mode", Errors: []int{401},
	}, func(ctx context.Context, _ *struct{}) (*maintenanceOutput, error) {
		if _, err := requireUser(ctx); err != nil {
			return nil, err
		}
		p, err := s.d.Instances.PanelMaintenance(ctx)
		if err != nil {
			return nil, err
		}
		return maintenanceView(p), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "setMaintenance", Method: http.MethodPut, Path: "/system/maintenance", Tags: []string{"System"}, Security: sessionSecurity,
		Summary: "Turn maintenance mode on or off for the whole panel", Description: about, Errors: []int{401, 403},
	}, func(ctx context.Context, in *struct{ Body maintenanceBody }) (*maintenanceOutput, error) {
		cur, err := requireAdmin(ctx)
		if err != nil {
			return nil, err
		}
		p, err := s.d.Instances.SetPanelMaintenance(ctx, in.Body.On, cur.User.Username)
		if err != nil {
			return nil, err
		}
		s.audit(ctx, "system.maintenance", "", map[string]any{"on": in.Body.On})
		return maintenanceView(p), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "setInstanceMaintenance", Method: http.MethodPut, Path: "/instances/{id}/maintenance", Tags: []string{"Instances"}, Security: sessionSecurity,
		Summary: "Turn maintenance mode on or off for one server", Description: about, Errors: []int{401, 403, 404},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
		Body maintenanceBody
	}) (*instanceOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if err := s.d.Instances.SetMaintenance(ctx, in.ID, in.Body.On); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "instance.maintenance", "instance:"+in.ID, map[string]any{"on": in.Body.On})
		return s.instanceNow(ctx, in.ID)
	})
}
