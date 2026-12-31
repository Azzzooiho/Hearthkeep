// SPDX-License-Identifier: AGPL-3.0-or-later

package tunnels

import (
	"slices"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/helper"
)

// group is one tunnel a server needs, with all ports it carries.
type group struct {
	port  store.Port // the one it leads to
	tpl   templates.PortTunnel
	label string
	with  []store.Port
	kind  Kind
	// apart means that ports which must have one number have two.
	apart bool
}

// groups works out a server's tunnels. Only the public game ports of its
// template can be in one.
func groups(in store.Instance, t *templates.Template) []group {
	byName := map[string]store.Port{}
	for _, p := range in.Ports {
		if tp := t.PortByName(p.Name); tp != nil && tp.Public && p.Public {
			byName[p.Name] = p
		}
	}
	carried := map[string]bool{}
	for _, tp := range t.Ports {
		if tp.Tunnel != nil {
			for _, w := range tp.Tunnel.With {
				carried[w] = true
			}
		}
	}
	var out []group
	for _, tp := range t.Ports {
		p, ok := byName[tp.Name]
		if !ok || carried[tp.Name] {
			continue
		}
		g := group{port: p, label: tp.Label}
		if tp.Tunnel != nil {
			g.tpl = *tp.Tunnel
		} else {
			g.tpl.Untested = true
		}
		if g.tpl.Game == templates.TunnelGeyser && !in.TunnelGeyser {
			continue // a choice of its own
		}
		protocols := map[string]bool{p.Protocol: true}
		numbers := map[int]bool{p.Port: true}
		for _, w := range g.tpl.With {
			o, ok := byName[w]
			if !ok {
				continue
			}
			g.with = append(g.with, o)
			if g.tpl.Game == templates.TunnelGeyser {
				continue // named, but not carried
			}
			protocols[o.Protocol] = true
			numbers[o.Port] = true
			if o.Port != p.Port && t.PortByName(w).Follows != tp.Name {
				g.apart = true
			}
		}
		g.kind = Kind{Game: g.tpl.Game, Protocol: p.Protocol, Count: len(numbers)}
		if len(protocols) > 1 {
			g.kind.Protocol = "both"
		}
		out = append(out, g)
	}
	return out
}

// firewall lists the ports the tunnel's program must reach for a group.
func (g group) firewall() []helper.GatePort {
	out := []helper.GatePort{{Protocol: g.port.Protocol, Port: g.port.Port}}
	if g.tpl.Game != templates.TunnelGeyser {
		for _, p := range g.with {
			out = append(out, helper.GatePort{Protocol: p.Protocol, Port: p.Port})
		}
	}
	return out
}

// mark ends the name of a tunnel, so that the panel recognises its own.
func mark(instance, port string) string { return "(hk-" + instance + "-" + port + ")" }

func marked(name, m string) bool { return strings.HasSuffix(name, m) }

// maxName is the longest name playit.gg takes.
const maxName = 64

// tunnelName is what the owner reads at the provider, which takes plain
// letters only.
func tunnelName(server, m string) string {
	b := []byte{}
	for _, r := range server {
		if r >= ' ' && r < 0x7f {
			b = append(b, byte(r))
		}
	}
	s := strings.TrimSpace(string(b))
	if s == "" {
		s = "Server"
	}
	if limit := maxName - len(m) - 1; len(s) > limit {
		s = strings.TrimSpace(s[:max(limit, 1)])
	}
	return s + " " + m
}

func portNames(g group) []string {
	out := []string{g.port.Name}
	for _, p := range g.with {
		if !slices.Contains(out, p.Name) {
			out = append(out, p.Name)
		}
	}
	return out
}
