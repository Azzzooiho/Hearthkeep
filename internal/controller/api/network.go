// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/network"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// JoinAddress is an address to give to players.
type JoinAddress struct {
	Place   string `json:"place" enum:"home,internet,tunnel,tailscale" doc:"Who can use it: people at home, anyone (once the port is open on the router), anyone through playit.gg, or people on your Tailscale network"`
	Address string `json:"address" doc:"What players type; the port is left out when the game assumes it"`
}

// ForwardingView is the state of automatic port forwarding.
type ForwardingView struct {
	Enabled bool       `json:"enabled"`
	State   string     `json:"state,omitempty" enum:"ok,working,failed"`
	Message string     `json:"message,omitempty" doc:"What went wrong, in plain words"`
	At      *time.Time `json:"at,omitempty"`
}

// NetworkView helps to make a server reachable.
type NetworkView struct {
	Ports         []PortView     `json:"ports"`
	Addresses     []JoinAddress  `json:"addresses" doc:"What players use to join, for the server's first public port"`
	InternetError string         `json:"internetError,omitempty" doc:"Why the internet address is missing"`
	ForwardTo     string         `json:"forwardTo,omitempty" doc:"This machine's address in the home network, for the router's port forwarding rules"`
	Forwarding    ForwardingView `json:"forwarding"`
	OutsideTest   string         `json:"outsideTest" enum:",mcstatus.io,check-host.net" doc:"The website that can test the server from the internet; empty when none can"`
}

// CheckStep is one step of the network doctor.
type CheckStep struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Status  string   `json:"status" enum:"ok,fail,unsure,skipped"`
	Detail  string   `json:"detail,omitempty"`
	Fixes   []string `json:"fixes"`
	Command string   `json:"command,omitempty" doc:"A command for this machine's terminal"`
	Action  string   `json:"action,omitempty" enum:"start,firewall,forward,duckdns" doc:"What the panel can do about it"`
}

// NetworkSettings are the panel-wide network settings.
type NetworkSettings struct {
	PublicLookup bool        `json:"publicLookup" doc:"The panel may ask a website for the home connection's public address"`
	PublicIP     string      `json:"publicIp,omitempty"`
	DuckDNS      DuckDNSView `json:"duckdns"`
}

// DuckDNSView is the DuckDNS setup. The token is never returned.
type DuckDNSView struct {
	Name      string     `json:"name" doc:"The part before .duckdns.org; empty when DuckDNS is off"`
	HasToken  bool       `json:"hasToken"`
	IP        string     `json:"ip,omitempty" doc:"The address the name was last pointed to"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
	Error     string     `json:"error,omitempty"`
}

type networkOutput struct{ Body NetworkView }

type networkSettingsOutput struct{ Body NetworkSettings }

type networkCheckInput struct {
	ID   string `path:"id"`
	Body struct {
		Outside bool `json:"outside" doc:"Allow sending the public address and port to a website (mcstatus.io or check-host.net) that tries to connect"`
	}
}

type networkCheckOutput struct {
	Body struct {
		Steps []CheckStep `json:"steps"`
	}
}

type forwardingInput struct {
	ID   string `path:"id"`
	Body struct {
		Enabled bool `json:"enabled"`
	}
}

type portPreviewOutput struct {
	Body struct {
		Ports  []PortView      `json:"ports"`
		Memory *MemoryDefaults `json:"memory,omitempty" doc:"Absent when the game has no memory setting"`
	}
}

// MemoryDefaults is the memory suggested for a new server, and why.
type MemoryDefaults struct {
	Setting     string `json:"setting" doc:"Key of the template's memory setting"`
	MiB         int    `json:"mib"`
	Reason      string `json:"reason" enum:"recommended,less,tight,unknown"`
	Recommended int    `json:"recommendedMib" doc:"What the game runs well with"`
	Free        int    `json:"freeMib" doc:"What the machine can give away now"`
}

func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func portView(t *templates.Template, p store.Port) PortView {
	pv := PortView{Name: p.Name, Label: p.Name, Protocol: p.Protocol, Port: p.Port, Public: p.Public, Standard: p.Port}
	if t != nil {
		if tp := t.PortByName(p.Name); tp != nil {
			pv.Standard, pv.implied, pv.Follows = tp.Default, tp.Implied, tp.Follows
			if tp.Label != "" {
				pv.Label = tp.Label
			}
		}
	}
	return pv
}

func checkOutput(steps []network.Step) *networkCheckOutput {
	out := &networkCheckOutput{}
	for _, st := range steps {
		if st.Fixes == nil {
			st.Fixes = []string{}
		}
		out.Body.Steps = append(out.Body.Steps, CheckStep(st))
	}
	return out
}

func (s *Server) netErr(err error) error {
	var ce interface{ HelperMessage() string }
	switch {
	case errors.Is(err, network.ErrInvalid):
		return problem(422, err)
	case errors.Is(err, helper.ErrContainer):
		return huma.Error409Conflict("Hearthkeep runs in a container here, so it cannot change this machine's firewall. The connection check shows the command to use.")
	case errors.Is(err, helper.ErrUnavailable):
		return huma.Error409Conflict("The firewall cannot be changed from here, because the helper service is not running on this machine.")
	case errors.As(err, &ce):
		return problem(409, say.Errorf("The firewall was not changed: %s.", ce.HelperMessage()))
	}
	return s.instErr(err)
}

func (s *Server) networkView(ctx context.Context, in store.Instance) NetworkView {
	t, _ := s.d.Instances.Templates().Get(in.TemplateID)
	a := s.d.Network.Addresses(ctx)
	v := NetworkView{Ports: []PortView{}, Addresses: []JoinAddress{}, InternetError: a.InternetError, ForwardTo: a.Home,
		Forwarding: ForwardingView{Enabled: in.AutoForward}}
	if in.AutoForward {
		f := s.d.Network.ForwardStatus(in.ID)
		v.Forwarding.State, v.Forwarding.Message, v.Forwarding.At = f.State, f.Message, timeOrNil(f.At)
	}
	var game *PortView
	for _, p := range in.Ports {
		pv := portView(t, p)
		if c := current(ctx); c != nil && c.User.IsAdmin {
			pv.Note = p.Note // it can name a server others may not know about
		}
		v.Ports = append(v.Ports, pv)
		if pv.Public && game == nil {
			game = &pv
		}
	}
	if game == nil {
		return v
	}
	if t != nil {
		v.OutsideTest = network.OutsideSite(t, in.Ports)
	}
	port := ":" + strconv.Itoa(game.Port)
	if game.implied && game.Port == game.Standard {
		port = ""
	}
	tunnel, err := s.through(ctx, in)
	if err != nil {
		s.d.Log.Warn("tunnel addresses", "instance", in.ID, "err", err)
	}
	if in.Tunnel {
		a.Internet, v.InternetError = "", "" // the point is that nobody sees it
	}
	for _, h := range [][2]string{{"home", a.Home}, {"internet", a.Internet}, {"tunnel", tunnel[game.Name].Address}, {"tailscale", a.Tailscale}} {
		if h[0] == "tunnel" && h[1] != "" {
			v.Addresses = append(v.Addresses, JoinAddress{Place: h[0], Address: h[1]})
		} else if h[1] != "" {
			v.Addresses = append(v.Addresses, JoinAddress{Place: h[0], Address: h[1] + port})
		}
	}
	return v
}

func (s *Server) networkSettings(ctx context.Context) *networkSettingsOutput {
	d := s.d.Network.Duck(ctx)
	out := &networkSettingsOutput{Body: NetworkSettings{PublicLookup: s.d.Network.LookupEnabled(ctx), DuckDNS: DuckDNSView{
		Name: d.Name, HasToken: d.HasToken, Error: d.State.Error, UpdatedAt: timeOrNil(d.State.UpdatedAt), CheckedAt: timeOrNil(d.State.CheckedAt),
	}}}
	if d.State.IP.IsValid() {
		out.Body.DuckDNS.IP = d.State.IP.String()
	}
	if out.Body.PublicLookup {
		ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		if ip, err := s.d.Network.PublicIP(ctx, 10*time.Minute); err == nil {
			out.Body.PublicIP = ip.String()
		}
	}
	return out
}

func (s *Server) registerNetwork(api huma.API) {
	reg := func(tag string, op huma.Operation) huma.Operation {
		op.Security, op.Tags = sessionSecurity, []string{tag}
		return op
	}

	huma.Register(api, reg("Instances", huma.Operation{
		OperationID: "getInstanceNetwork", Method: http.MethodGet, Path: "/instances/{id}/network",
		Summary: "How to make the server reachable: ports, addresses and port forwarding", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *idPath) (*networkOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		inst, err := s.d.Instances.Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		return &networkOutput{Body: s.networkView(ctx, inst)}, nil
	})

	huma.Register(api, reg("Instances", huma.Operation{
		OperationID: "checkInstanceNetwork", Method: http.MethodPost, Path: "/instances/{id}/network/check",
		Summary:     "Find out why players cannot connect",
		Description: "Runs the checks in order and stops at the first one that fails. It can take up to two minutes.",
		Errors:      []int{401, 403, 404, 409, 422},
	}), func(ctx context.Context, in *networkCheckInput) (*networkCheckOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Settings); err != nil {
			return nil, err
		}
		if !s.checking.TryLock() {
			return nil, huma.Error409Conflict("Another connection check is running. Try again in a moment.")
		}
		defer s.checking.Unlock()
		ctx, cancel := context.WithTimeout(ctx, 150*time.Second)
		defer cancel()
		steps, err := s.d.Network.Check(ctx, in.ID, in.Body.Outside)
		if err != nil {
			return nil, s.netErr(err)
		}
		s.tourChecked(ctx, in.ID, steps)
		return checkOutput(steps), nil
	})

	huma.Register(api, reg("Instances", huma.Operation{
		OperationID: "setInstanceForwarding", Method: http.MethodPut, Path: "/instances/{id}/network/forwarding",
		Summary:     "Turn automatic port forwarding on the router on or off",
		Description: "Admins only. Only the server's public ports are forwarded, never the panel's own.",
		Errors:      []int{401, 403, 404},
	}), func(ctx context.Context, in *forwardingInput) (*networkOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if _, err := s.d.Instances.Get(ctx, in.ID); err != nil {
			return nil, s.instErr(err)
		}
		// Finish even if the browser goes away half-way.
		if err := s.d.Network.SetForwarding(context.WithoutCancel(ctx), in.ID, in.Body.Enabled); err != nil {
			return nil, s.netErr(err)
		}
		s.audit(ctx, "instance.forwarding", "instance:"+in.ID, map[string]any{"enabled": in.Body.Enabled})
		inst, err := s.d.Instances.Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		return &networkOutput{Body: s.networkView(ctx, inst)}, nil
	})

	huma.Register(api, reg("Instances", huma.Operation{
		OperationID: "openInstanceFirewall", Method: http.MethodPost, Path: "/instances/{id}/network/firewall",
		Summary:       "Open the server's public ports in this machine's firewall",
		Description:   "Admins only. Works with ufw. The ports are closed again when the server is deleted or gets other ports.",
		DefaultStatus: http.StatusNoContent, Errors: []int{401, 403, 404, 409},
	}), func(ctx context.Context, in *idPath) (*struct{}, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if err := s.d.Network.OpenFirewall(ctx, in.ID); err != nil {
			return nil, s.netErr(err)
		}
		s.audit(ctx, "instance.firewall", "instance:"+in.ID, nil)
		return nil, nil
	})

	huma.Register(api, reg("Templates", huma.Operation{
		OperationID: "previewTemplateDefaults", Method: http.MethodGet, Path: "/templates/{id}/defaults",
		Summary: "The memory and ports a new server would get now, and why", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *idPath) (*portPreviewOutput, error) {
		if _, _, err := s.authorizeGlobal(ctx, rbac.CreateInstances); err != nil {
			return nil, err
		}
		ps, err := s.d.Instances.PreviewPorts(ctx, in.ID)
		if errors.Is(err, instances.ErrUnknownTemplate) {
			return nil, huma.Error404NotFound("template not found")
		}
		if err != nil {
			return nil, s.instErr(err)
		}
		t, _ := s.d.Instances.Templates().Get(in.ID)
		out := &portPreviewOutput{}
		out.Body.Ports = []PortView{}
		for _, p := range ps {
			pv := portView(t, p)
			pv.Note = p.Note
			out.Body.Ports = append(out.Body.Ports, pv)
		}
		mem, ok, err := s.d.Instances.SuggestMemory(ctx, in.ID, 0)
		if err != nil {
			return nil, s.instErr(err)
		}
		if ok {
			out.Body.Memory = &MemoryDefaults{Setting: mem.Setting, MiB: mem.MiB, Reason: mem.Reason, Recommended: mem.RecommendedMiB, Free: mem.FreeMiB}
		}
		return out, nil
	})

	huma.Register(api, reg("System", huma.Operation{
		OperationID: "getNetworkSettings", Method: http.MethodGet, Path: "/network",
		Summary: "Public address and DuckDNS settings (admins)", Errors: []int{401, 403},
	}), func(ctx context.Context, _ *struct{}) (*networkSettingsOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		return s.networkSettings(ctx), nil
	})

	huma.Register(api, reg("System", huma.Operation{
		OperationID: "setNetworkSettings", Method: http.MethodPut, Path: "/network",
		Summary: "Allow or stop looking up the public address (admins)", Errors: []int{401, 403},
	}), func(ctx context.Context, in *struct {
		Body struct {
			PublicLookup bool `json:"publicLookup"`
		}
	}) (*networkSettingsOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if err := s.d.Network.SetLookup(ctx, in.Body.PublicLookup); err != nil {
			return nil, err
		}
		s.audit(ctx, "network.settings", "", map[string]any{"publicLookup": in.Body.PublicLookup})
		return s.networkSettings(ctx), nil
	})

	huma.Register(api, reg("System", huma.Operation{
		OperationID: "setDuckDNS", Method: http.MethodPut, Path: "/network/duckdns",
		Summary:     "Set up DuckDNS (admins)",
		Description: "Saves the name and token and updates DuckDNS at once. An empty name turns it off and deletes the token.",
		Errors:      []int{401, 403, 422},
	}), func(ctx context.Context, in *struct {
		Body struct {
			Name  string `json:"name" maxLength:"80" doc:"With or without .duckdns.org"`
			Token string `json:"token,omitempty" maxLength:"80" doc:"Stored encrypted; never shown again. Leave empty to keep the saved one."`
		}
	}) (*networkSettingsOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if err := s.d.Network.SetDuck(context.WithoutCancel(ctx), in.Body.Name, in.Body.Token); err != nil {
			return nil, s.netErr(err)
		}
		s.audit(ctx, "network.duckdns", "", map[string]any{"name": s.d.Network.Duck(ctx).Name})
		return s.networkSettings(ctx), nil
	})

	huma.Register(api, reg("System", huma.Operation{
		OperationID: "updateDuckDNS", Method: http.MethodPost, Path: "/network/duckdns/update",
		Summary: "Update DuckDNS now (admins)", Errors: []int{401, 403},
	}), func(ctx context.Context, _ *struct{}) (*networkSettingsOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		s.d.Network.UpdateDuck(ctx, true)
		return s.networkSettings(ctx), nil
	})
}
