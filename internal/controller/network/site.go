// SPDX-License-Identifier: AGPL-3.0-or-later

package network

import (
	"context"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// SiteOwner stands for the public join page where a server's ID would be:
// among the opened ports and in ForwardStatus.
const SiteOwner = "join-site"

func owner(id string) string {
	if id == SiteOwner {
		return SiteOwner
	}
	return "instance:" + id
}

func sitePorts(port int) []store.Port {
	return []store.Port{{Name: "page", Protocol: "tcp", Port: port, Public: true}}
}

// OpenSiteFirewall opens the join page's port in this machine's firewall.
func (s *Service) OpenSiteFirewall(ctx context.Context) error {
	port, _ := s.d.Site(ctx)
	if port == 0 || s.own("tcp", port) {
		return say.Errorf("%w: the join page is off", ErrInvalid)
	}
	return s.openPorts(ctx, SiteOwner, sitePorts(port), true)
}

// CheckSite runs the network doctor for the join page. problem says why the
// page itself does not work, if it does not.
func (s *Service) CheckSite(ctx context.Context, problem string, outside bool) ([]Step, error) {
	port, forward := s.d.Site(ctx)
	if port == 0 {
		return nil, say.Errorf("%w: the join page is off", ErrInvalid)
	}
	t := &target{in: store.Instance{ID: SiteOwner, AutoForward: forward}, tpl: &templates.Template{}, ports: sitePorts(port),
		direct: true, net: s.d.Net(), lookup: outside || s.LookupEnabled(ctx)}
	page := check{"page", "The join page is ready", func(context.Context, *target) Step {
		if problem != "" {
			return Step{Status: StepFail, Detail: problem}
		}
		return Step{Status: StepOK, Detail: "It has its secure address and is waiting for visitors."}
	}}
	return s.runChecks(ctx, append([]check{page}, s.pathChecks()...), t, outside)
}
