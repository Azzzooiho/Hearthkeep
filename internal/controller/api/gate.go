// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/gate"
	"github.com/azzzooiho/hearthkeep/internal/controller/httpx"
	"github.com/azzzooiho/hearthkeep/internal/helper"
)

// GateView is who may reach what.
type GateView struct {
	Fence      bool       `json:"fence" doc:"Game servers reach the internet but not this machine or the home network"`
	PanelLocal bool       `json:"panelLocal" doc:"Only the home network and Tailscale reach the panel and SFTP"`
	TrialUntil *time.Time `json:"trialUntil,omitempty" doc:"The panel is closed to strangers until then, unless it is confirmed"`
	TrialLeft  int        `json:"trialSeconds,omitempty" doc:"Seconds until then"`
	Firewall   string     `json:"firewall" enum:"ok,docker,helper,failed" doc:"Whether the machine's firewall does its part. docker: the panel runs in a container without its helper; helper: the helper service is not running; failed: the rules could not be loaded"`
	Problem    string     `json:"problem,omitempty"`
}

type gateOutput struct{ Body GateView }

func (s *Server) gateView(ctx context.Context) (*gateOutput, error) {
	st, err := s.d.Gate.State(ctx)
	if err != nil {
		return nil, err
	}
	v := GateView{Fence: st.Fence, PanelLocal: st.PanelLocal, TrialUntil: st.TrialUntil, Firewall: "ok"}
	if st.TrialUntil != nil {
		v.TrialLeft = max(0, int(time.Until(*st.TrialUntil).Seconds()))
	}
	var he interface{ HelperMessage() string }
	switch {
	case st.Err == nil:
	case errors.Is(st.Err, helper.ErrContainer):
		v.Firewall = "docker"
	case errors.Is(st.Err, helper.ErrUnavailable):
		v.Firewall = "helper"
	default:
		v.Firewall = "failed"
		if errors.As(st.Err, &he) {
			v.Problem = sentence(he.HelperMessage())
		}
	}
	return &gateOutput{Body: v}, nil
}

func visitorAddr(ctx context.Context) netip.Addr {
	a, _ := netip.ParseAddr(httpx.Info(ctx).IP)
	return a
}

func gateErr(err error) error {
	for _, known := range []error{gate.ErrFromOutside, gate.ErrNeedsOpen, gate.ErrNoTrial} {
		if errors.Is(err, known) {
			return problem(http.StatusConflict, err)
		}
	}
	return err
}

func (s *Server) registerGate(api huma.API) {
	reg := func(op huma.Operation, do func(ctx context.Context) error) {
		op.Tags, op.Security = []string{"Safety"}, sessionSecurity
		op.Errors = []int{401, 403, 409}
		huma.Register(api, op, func(ctx context.Context, _ *struct{}) (*gateOutput, error) {
			if _, err := requireAdmin(ctx); err != nil {
				return nil, err
			}
			if do != nil {
				if err := do(ctx); err != nil {
					return nil, gateErr(err)
				}
			}
			return s.gateView(ctx)
		})
	}
	reg(huma.Operation{
		OperationID: "getGate", Method: http.MethodGet, Path: "/safety/gate",
		Summary: "Who may reach the panel, and what game servers may reach",
	}, nil)
	reg(huma.Operation{
		OperationID: "closePanel", Method: http.MethodPost, Path: "/safety/gate/close-panel",
		Summary:     "Try answering only the home network and Tailscale",
		Description: "Lasts one minute unless it is confirmed, so nobody can lock themselves out.",
	}, func(ctx context.Context) error {
		if err := s.d.Gate.TryClose(ctx, visitorAddr(ctx)); err != nil {
			return err
		}
		s.audit(ctx, "gate.panel_try", "", nil)
		return nil
	})
	reg(huma.Operation{
		OperationID: "confirmClosePanel", Method: http.MethodPost, Path: "/safety/gate/confirm",
		Summary: "Keep the panel closed to strangers",
	}, func(ctx context.Context) error {
		if err := s.d.Gate.Confirm(ctx, visitorAddr(ctx)); err != nil {
			return err
		}
		s.audit(ctx, "gate.panel_closed", "", nil)
		return nil
	})
	reg(huma.Operation{
		OperationID: "openPanel", Method: http.MethodPost, Path: "/safety/gate/open-panel",
		Summary: "Let everyone who can reach this machine reach the panel's sign-in",
	}, func(ctx context.Context) error {
		if err := s.d.Gate.Open(ctx); err != nil {
			return err
		}
		s.audit(ctx, "gate.panel_opened", "", nil)
		return nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "setFence", Method: http.MethodPut, Path: "/safety/gate/fence", Tags: []string{"Safety"}, Security: sessionSecurity,
		Summary:     "Turn the fence around game servers on or off",
		Description: "Counts at once, also for running servers. A server with homeAccess stays outside it.",
		Errors:      []int{401, 403},
	}, func(ctx context.Context, in *struct {
		Body struct {
			On bool `json:"on"`
		}
	}) (*gateOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if err := s.d.Gate.SetFence(ctx, in.Body.On); err != nil {
			return nil, err
		}
		s.audit(ctx, "gate.fence", "", map[string]any{"on": in.Body.On})
		return s.gateView(ctx)
	})
}
