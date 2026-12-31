// SPDX-License-Identifier: AGPL-3.0-or-later

package network

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/portmap"
)

// lease is how long the router is asked to keep a rule. The rules are
// renewed every 15 minutes, so one lost renewal does not matter, and the
// router forgets them by itself when the panel is gone.
const lease = time.Hour

// Forward states.
const (
	ForwardOK      = "ok"
	ForwardWorking = "working"
	ForwardFailed  = "failed"
)

// Forward is how automatic forwarding goes for one server.
type Forward struct {
	State   string
	Message string // what is wrong, in plain words
	At      time.Time
}

// ForwardStatus returns the last result for a server.
func (s *Service) ForwardStatus(id string) Forward {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f, ok := s.forwards[id]; ok {
		return f
	}
	return Forward{State: ForwardWorking}
}

func (s *Service) setForward(id string, f Forward) {
	f.At = s.d.Now()
	s.mu.Lock()
	s.forwards[id] = f
	s.mu.Unlock()
}

// SetForwarding turns automatic forwarding on or off for a server and
// carries it out before returning.
func (s *Service) SetForwarding(ctx context.Context, id string, on bool) error {
	if err := s.d.Store.SetAutoForward(ctx, id, on); err != nil {
		return err
	}
	s.setForward(id, Forward{State: ForwardWorking})
	s.Reconcile(ctx)
	return nil
}

// Reconcile makes the router's rules match what the servers want: missing
// ones are added, existing ones renewed, and those nobody wants removed.
// Ports opened in the firewall are closed when their server is gone.
func (s *Service) Reconcile(ctx context.Context) {
	s.working.Lock()
	defer s.working.Unlock()
	all, err := s.d.Instances.List(ctx)
	if err != nil {
		s.d.Log.Error("port forwarding", "err", err)
		return
	}
	site, forwardSite := s.d.Site(ctx)
	s.closeFirewall(ctx, all, site)
	opened, err := s.d.Store.OpenedPorts(ctx, store.PlaceRouter)
	if err != nil {
		s.d.Log.Error("port forwarding", "err", err)
		return
	}
	want := map[portmap.Port]string{}
	var ids []string
	closed := s.d.Closed()
	for _, in := range all {
		if !in.AutoForward || closed {
			continue
		}
		ids = append(ids, in.ID)
		for _, p := range publicPorts(in) {
			if !s.own(p.Protocol, p.Port) {
				want[portmap.Port{Protocol: p.Protocol, Port: p.Port}] = in.ID
			}
		}
	}
	if site != 0 && forwardSite && !closed && !s.own("tcp", site) {
		ids = append(ids, SiteOwner)
		want[portmap.Port{Protocol: "tcp", Port: site}] = SiteOwner
	}
	if len(ids) == 0 && len(opened) == 0 {
		return // do not even look for a router
	}
	router, err := s.d.FindRouter(ctx, s.d.Net())
	if err != nil {
		for _, id := range ids {
			s.setForward(id, Forward{State: ForwardFailed, Message: forwardProblem(err)})
		}
		s.forgetExpired(ctx, opened)
		return
	}
	for _, o := range opened {
		p := portmap.Port{Protocol: o.Protocol, Port: o.Port}
		if want[p] != "" {
			continue
		}
		if err := router.Remove(ctx, p); err != nil {
			s.d.Log.Warn("the router kept a port open", "port", o.Port, "protocol", o.Protocol, "err", err)
			s.forgetExpired(ctx, []store.OpenedPort{o})
			continue
		}
		s.forget(ctx, o)
		s.d.Audit(ctx, "network.router_closed", owner(o.InstanceID), map[string]any{"port": o.Port, "protocol": o.Protocol})
	}
	problems := map[string]string{}
	for p, id := range want {
		got, err := router.Add(ctx, p, lease)
		if err != nil {
			s.d.Log.Warn("the router did not open a port", "port", p.Port, "protocol", p.Protocol, "err", err)
			problems[id] = fmt.Sprintf("Port %d (%s): %s", p.Port, strings.ToUpper(p.Protocol), forwardProblem(err))
			continue
		}
		o := store.OpenedPort{Place: store.PlaceRouter, Protocol: p.Protocol, Port: p.Port, InstanceID: id}
		if got > 0 {
			exp := s.d.Now().Add(got)
			o.ExpiresAt = &exp
		}
		if err := s.d.Store.SaveOpenedPort(ctx, o); err != nil {
			s.d.Log.Error("port forwarding", "err", err)
		}
		if !slices.ContainsFunc(opened, func(x store.OpenedPort) bool { return x.Port == p.Port && x.Protocol == p.Protocol }) {
			s.d.Audit(ctx, "network.router_opened", owner(id), map[string]any{"port": p.Port, "protocol": p.Protocol})
		}
	}
	for _, id := range ids {
		if msg := problems[id]; msg != "" {
			s.setForward(id, Forward{State: ForwardFailed, Message: msg})
		} else {
			s.setForward(id, Forward{State: ForwardOK})
		}
	}
}

// CloseRouter takes the panel's rules off the router now, once the gates are
// closed. left is how many the router kept.
func (s *Service) CloseRouter(ctx context.Context) (removed, left int, err error) {
	before, err := s.d.Store.OpenedPorts(ctx, store.PlaceRouter)
	if err != nil {
		return 0, 0, err
	}
	s.Reconcile(ctx)
	after, err := s.d.Store.OpenedPorts(ctx, store.PlaceRouter)
	if err != nil {
		return 0, 0, err
	}
	return len(before) - len(after), len(after), nil
}

func forwardProblem(err error) string {
	switch {
	case errors.Is(err, portmap.ErrNoRouter):
		return "Your router did not answer. It may not support opening ports automatically, or the option (often called UPnP) is turned off in its settings. Add the rules by hand instead."
	case errors.Is(err, portmap.ErrTaken):
		return "Your router already sends this port to another device, or to an old address of this machine. Remove that rule on the router, or give this server another port."
	case errors.Is(err, portmap.ErrRefused):
		return "Your router refused to open the port. Automatic opening may be turned off in its settings. Add the rules by hand instead."
	}
	return "Your router did not open the port. Add the rules by hand instead."
}

func (s *Service) forget(ctx context.Context, o store.OpenedPort) {
	if err := s.d.Store.ForgetOpenedPort(ctx, o); err != nil {
		s.d.Log.Error("port forwarding", "err", err)
	}
}

func (s *Service) forgetExpired(ctx context.Context, opened []store.OpenedPort) {
	for _, o := range opened {
		if o.ExpiresAt != nil && o.ExpiresAt.Before(s.d.Now()) {
			s.forget(ctx, o)
		}
	}
}

// ---- the firewall on this machine ----

// direct reports whether a program on the host answers players itself: the
// game, or the panel while the server sleeps. Docker does not open the
// firewall for those.
func (s *Service) direct(in store.Instance) bool {
	t, err := s.d.Instances.Template(in)
	return err == nil && (t.Runtime.Network == templates.NetworkHost || in.WakeOnJoin)
}

// OpenFirewall opens a server's public ports in this machine's firewall.
func (s *Service) OpenFirewall(ctx context.Context, id string) error {
	in, err := s.d.Instances.Get(ctx, id)
	if err != nil {
		return err
	}
	return s.openPorts(ctx, id, publicPorts(in), s.direct(in))
}

func (s *Service) openPorts(ctx context.Context, id string, ports []store.Port, direct bool) error {
	for _, p := range ports {
		r := helper.FirewallRequest{Action: helper.FirewallCheck, Protocol: p.Protocol, Port: p.Port, Direct: direct}
		res, err := s.d.Firewall.Firewall(ctx, r)
		if err != nil {
			return err
		}
		if res.State == helper.PortOpen {
			continue
		}
		r.Action = helper.FirewallOpen
		if _, err := s.d.Firewall.Firewall(ctx, r); err != nil {
			return err
		}
		if err := s.d.Store.SaveOpenedPort(ctx, store.OpenedPort{Place: store.PlaceFirewall, Protocol: p.Protocol, Port: p.Port, InstanceID: id}); err != nil {
			return err
		}
	}
	return nil
}

// closeFirewall closes the ports the panel opened that their server no
// longer uses.
func (s *Service) closeFirewall(ctx context.Context, all []store.Instance, site int) {
	opened, err := s.d.Store.OpenedPorts(ctx, store.PlaceFirewall)
	if err != nil {
		s.d.Log.Error("firewall", "err", err)
		return
	}
	for _, o := range opened {
		if o.InstanceID == SiteOwner && o.Protocol == "tcp" && o.Port == site {
			continue
		}
		if slices.ContainsFunc(all, func(in store.Instance) bool {
			return slices.ContainsFunc(publicPorts(in), func(p store.Port) bool { return p.Port == o.Port && p.Protocol == o.Protocol })
		}) {
			continue
		}
		_, err := s.d.Firewall.Firewall(ctx, helper.FirewallRequest{Action: helper.FirewallClose, Protocol: o.Protocol, Port: o.Port, Direct: true})
		if err != nil {
			s.d.Log.Warn("the firewall kept a port open", "port", o.Port, "protocol", o.Protocol, "err", err)
			continue
		}
		s.forget(ctx, o)
		s.d.Audit(ctx, "network.firewall_closed", owner(o.InstanceID), map[string]any{"port": o.Port, "protocol": o.Protocol})
	}
}
