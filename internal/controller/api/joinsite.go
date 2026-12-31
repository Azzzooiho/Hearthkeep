// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/joinsite"
	"github.com/azzzooiho/hearthkeep/internal/controller/network"
)

// JoinSiteView is the public join page's own website.
type JoinSiteView struct {
	Enabled          bool           `json:"enabled"`
	Port             int            `json:"port"`
	State            string         `json:"state" enum:"off,working,on,failed,closed"`
	Problem          string         `json:"problem,omitempty" doc:"What is wrong, in plain words"`
	URL              string         `json:"url,omitempty" doc:"What stands in front of /join/ in a link"`
	CertificateUntil *time.Time     `json:"certificateUntil,omitempty"`
	Forwarding       ForwardingView `json:"forwarding"`
	HasName          bool           `json:"hasName" doc:"Whether DuckDNS is set up, which the page needs"`
}

type joinSiteOutput struct{ Body JoinSiteView }

func (s *Server) joinSiteView(ctx context.Context) *joinSiteOutput {
	st := s.d.JoinSite.Status(ctx)
	v := JoinSiteView{Enabled: st.On, Port: st.Port, State: st.State, Problem: st.Problem, URL: st.URL,
		CertificateUntil: timeOrNil(st.CertificateUntil), Forwarding: ForwardingView{Enabled: st.Forward}, HasName: s.d.Network.DuckName(ctx) != ""}
	if st.On && st.Forward {
		f := s.d.Network.ForwardStatus(network.SiteOwner)
		v.Forwarding.State, v.Forwarding.Message, v.Forwarding.At = f.State, f.Message, timeOrNil(f.At)
	}
	return &joinSiteOutput{Body: v}
}

func (s *Server) registerJoinSite(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security, op.Tags = sessionSecurity, []string{"System"}
		return op
	}
	huma.Register(api, reg(huma.Operation{
		OperationID: "getJoinSite", Method: http.MethodGet, Path: "/network/join-site",
		Summary: "The public join page (admins)", Errors: []int{401, 403},
	}), func(ctx context.Context, _ *struct{}) (*joinSiteOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		return s.joinSiteView(ctx), nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "setJoinSite", Method: http.MethodPut, Path: "/network/join-site",
		Summary:     "Turn the public join page on or off (admins)",
		Description: "A website of its own that only shows join pages. It gets a certificate through DuckDNS. The panel itself stays private.",
		Errors:      []int{401, 403, 422},
	}), func(ctx context.Context, in *struct {
		Body struct {
			Enabled bool `json:"enabled"`
			Port    int  `json:"port" minimum:"1024" maximum:"65535"`
			Forward bool `json:"forward" doc:"Ask the router to let visitors in on this port"`
		}
	}) (*joinSiteOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		err := s.d.JoinSite.Set(context.WithoutCancel(ctx), joinsite.Settings{On: in.Body.Enabled, Port: in.Body.Port, Forward: in.Body.Forward})
		if errors.Is(err, joinsite.ErrInvalid) {
			return nil, problem(http.StatusUnprocessableEntity, err)
		}
		if err != nil {
			return nil, err
		}
		s.audit(ctx, "network.join_site", "", map[string]any{"enabled": in.Body.Enabled, "port": in.Body.Port, "forward": in.Body.Forward})
		return s.joinSiteView(ctx), nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "checkJoinSite", Method: http.MethodPost, Path: "/network/join-site/check",
		Summary: "Find out why nobody can open the public join page (admins)", Errors: []int{401, 403, 409, 422},
	}), func(ctx context.Context, in *struct {
		Body struct {
			Outside bool `json:"outside" doc:"Allow sending the public address and port to check-host.net, which tries to connect"`
		}
	}) (*networkCheckOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if !s.checking.TryLock() {
			return nil, huma.Error409Conflict("Another connection check is running. Try again in a moment.")
		}
		defer s.checking.Unlock()
		ctx, cancel := context.WithTimeout(ctx, 150*time.Second)
		defer cancel()
		problem := ""
		switch st := s.d.JoinSite.Status(ctx); st.State {
		case joinsite.StateWorking:
			problem = "The page is still getting its secure address. This can take a few minutes."
		case joinsite.StateFailed:
			problem = st.Problem
		}
		steps, err := s.d.Network.CheckSite(ctx, problem, in.Body.Outside)
		if err != nil {
			return nil, s.netErr(err)
		}
		return checkOutput(steps), nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "openJoinSiteFirewall", Method: http.MethodPost, Path: "/network/join-site/firewall",
		Summary: "Open the public join page's port in this machine's firewall (admins)", DefaultStatus: http.StatusNoContent, Errors: []int{401, 403, 409, 422},
	}), func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if err := s.d.Network.OpenSiteFirewall(ctx); err != nil {
			return nil, s.netErr(err)
		}
		s.audit(ctx, "network.join_site_firewall", "", nil)
		return nil, nil
	})
}
