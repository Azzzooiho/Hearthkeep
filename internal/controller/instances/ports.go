// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// Port numbers the panel hands out. Ports below 1024 need privileges the
// game containers do not have.
const (
	minPort = 1024
	maxPort = 65535
)

// PortConflict describes one port that cannot be used.
type PortConflict struct {
	Name     string
	Port     int
	Protocol string
	// UsedBy is the ID of the instance that has the port, or "" when
	// another program on the host is listening on it.
	UsedBy string
}

// PortConflictError lists conflicting ports.
type PortConflictError struct{ Conflicts []PortConflict }

func (e *PortConflictError) Error() string {
	parts := make([]string, len(e.Conflicts))
	for i, c := range e.Conflicts {
		who := "another program on the host"
		if c.UsedBy != "" {
			who = "instance " + c.UsedBy
		}
		parts[i] = fmt.Sprintf("%d/%s (%s) is used by %s", c.Port, c.Protocol, c.Name, who)
	}
	return "port conflict: " + strings.Join(parts, "; ")
}

func (e *PortConflictError) Unwrap() error { return ErrPortConflict }

func protoOf(p string) agentv1.Protocol {
	if p == "udp" {
		return agentv1.Protocol_PROTOCOL_UDP
	}
	return agentv1.Protocol_PROTOCOL_TCP
}

func portKey(port int, proto string) string { return fmt.Sprintf("%d/%s", port, proto) }

// hostBusy asks the agent which of the given public ports something on the
// host is listening on.
func (m *Manager) hostBusy(ctx context.Context, ports []store.Port) (map[string]bool, error) {
	var req []*agentv1.PortBinding
	for _, p := range ports {
		if p.Public {
			req = append(req, &agentv1.PortBinding{Name: p.Name, Protocol: protoOf(p.Protocol), HostPort: uint32(p.Port), ContainerPort: uint32(p.Port)}) //nolint:gosec // validated range
		}
	}
	out := map[string]bool{}
	if len(req) == 0 {
		return out, nil
	}
	res, err := m.d.Agent.CheckPorts(ctx, connect.NewRequest(&agentv1.CheckPortsRequest{Ports: req}))
	if err != nil {
		return nil, say.Errorf("%w: check ports: %w", ErrAgent, err)
	}
	for _, b := range res.Msg.GetInUse() {
		proto := "tcp"
		if b.GetProtocol() == agentv1.Protocol_PROTOCOL_UDP {
			proto = "udp"
		}
		out[portKey(int(b.GetHostPort()), proto)] = true
	}
	return out, nil
}

// allocatePorts picks ports for a new instance. Requested ports are used
// as given and fail on conflict; others start at the template default and
// move up past ports that are taken.
func (m *Manager) allocatePorts(ctx context.Context, t *templates.Template, requested map[string]int) ([]store.Port, error) {
	for name := range requested {
		if p := t.PortByName(name); p == nil || p.Optional || p.Follows != "" {
			return nil, say.Errorf("%w: the template has no port %q", ErrInvalid, name)
		}
	}
	taken, err := m.d.Store.PublicPorts(ctx)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{} // within this instance
	var out []store.Port
	var conflicts []PortConflict
	// Requested ports first so automatic ones avoid them.
	order := slices.DeleteFunc(slices.Clone(t.Ports), func(p templates.Port) bool { return p.Optional || p.Follows != "" })
	sort.SliceStable(order, func(i, j int) bool { return requested[order[i].Name] > 0 && requested[order[j].Name] == 0 })
	for _, tp := range order {
		want, explicit := requested[tp.Name]
		explicit = explicit && want > 0
		if !explicit {
			want = tp.Default
		}
		if want < minPort || want > maxPort {
			return nil, say.Errorf("%w: port %s must be between %d and %d", ErrInvalid, tp.Name, minPort, maxPort)
		}
		note := ""
		skip := func(c *PortConflict) {
			if note == "" {
				note = fmt.Sprintf("The standard port %d is already used by %s.", c.Port, m.portUser(ctx, c.UsedBy))
			}
		}
		group := append([]templates.Port{tp}, followers(t, tp.Name)...)
		for p := want; ; p++ {
			if p+len(group)-1 > maxPort {
				return nil, say.Errorf("%w: no free port for %s", ErrPortConflict, tp.Name)
			}
			// The port and the ones right after it have to be free together.
			var clash *PortConflict
			for i, g := range group {
				key := portKey(p+i, g.Protocol)
				owner, isTaken := taken[key]
				busy := used[key] || (g.Public && isTaken)
				if !busy && g.Public {
					hb, err := m.hostBusy(ctx, []store.Port{{Name: g.Name, Protocol: g.Protocol, Port: p + i, Public: true}})
					if err != nil {
						return nil, err
					}
					busy = hb[key]
				}
				if busy {
					clash = &PortConflict{Name: g.Name, Port: p + i, Protocol: g.Protocol, UsedBy: owner}
					break
				}
			}
			if clash != nil && explicit {
				clash.Name = tp.Name // the one the user can change
				conflicts = append(conflicts, *clash)
				break
			}
			if clash != nil {
				skip(clash)
				continue
			}
			for i, g := range group {
				used[portKey(p+i, g.Protocol)] = true
				n := note
				if !g.Public || i > 0 {
					n = "" // nobody types these
				}
				out = append(out, store.Port{Name: g.Name, Protocol: g.Protocol, Port: p + i, Public: g.Public, Note: n})
			}
			break
		}
	}
	if len(conflicts) > 0 {
		return nil, &PortConflictError{Conflicts: conflicts}
	}
	// Keep the template's order.
	sort.SliceStable(out, func(i, j int) bool { return portIndex(t, out[i].Name) < portIndex(t, out[j].Name) })
	return out, nil
}

// portUser names who uses a port, for people.
func (m *Manager) portUser(ctx context.Context, owner string) string {
	if owner == "" {
		return "another program on this machine"
	}
	if in, err := m.d.Store.Instance(ctx, owner); err == nil {
		return "your server “" + in.Name + "”"
	}
	return "another server"
}

// followers returns the ports the game puts right after the named one.
func followers(t *templates.Template, name string) []templates.Port {
	var out []templates.Port
	for _, p := range t.Ports {
		if p.Follows == name {
			out = append(out, p)
		}
	}
	return out
}

func portIndex(t *templates.Template, name string) int {
	for i, p := range t.Ports {
		if p.Name == name {
			return i
		}
	}
	return len(t.Ports)
}

// checkStartPorts reports conflicts for an instance's public ports before
// it starts.
func (m *Manager) checkStartPorts(ctx context.Context, in store.Instance) error {
	busy, err := m.hostBusy(ctx, in.Ports)
	if err != nil {
		return err
	}
	var conflicts []PortConflict
	for _, p := range in.Ports {
		if p.Public && busy[portKey(p.Port, p.Protocol)] && (p.Protocol != "tcp" || !m.holdsPort(in.ID, p.Port)) {
			conflicts = append(conflicts, PortConflict{Name: p.Name, Port: p.Port, Protocol: p.Protocol, UsedBy: m.runningOwner(p)})
		}
	}
	if len(conflicts) > 0 {
		return &PortConflictError{Conflicts: conflicts}
	}
	return nil
}

// runningOwner finds a running instance that publishes the same port
// (possible when ports were edited by hand in the database).
func (m *Manager) runningOwner(p store.Port) string {
	all, err := m.d.Store.Instances(context.Background())
	if err != nil {
		return ""
	}
	for _, in := range all {
		for _, q := range in.Ports {
			if q.Public && q.Port == p.Port && q.Protocol == p.Protocol {
				l := m.get(in.ID)
				m.mu.Lock()
				r := running(l.rt)
				m.mu.Unlock()
				if r {
					return in.ID
				}
			}
		}
	}
	return ""
}

// SetPorts changes an instance's ports. The instance must be stopped.
func (m *Manager) SetPorts(ctx context.Context, id string, ports map[string]int) ([]store.Port, error) {
	in, err := m.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	t, err := m.Template(in)
	if err != nil {
		return nil, err
	}
	l, err := m.claim(id, "configuring")
	if err != nil {
		return nil, err
	}
	defer m.release(l, "")
	m.mu.Lock()
	isRunning := running(l.rt)
	m.mu.Unlock()
	if isRunning {
		return nil, say.Errorf("%w: stop the server before changing its ports", ErrState)
	}
	taken, err := m.d.Store.PublicPorts(ctx)
	if err != nil {
		return nil, err
	}
	cur := map[string]store.Port{}
	for _, p := range in.Ports {
		cur[p.Name] = p
	}
	used := map[string]bool{}
	var out []store.Port
	var conflicts []PortConflict
	for _, tp := range t.Ports {
		p, ok := cur[tp.Name]
		if !ok && tp.Optional {
			if ports[tp.Name] != 0 {
				return nil, say.Errorf("%w: this server does not use the port %q", ErrInvalid, tp.Name)
			}
			continue
		}
		if !ok {
			p = store.Port{Name: tp.Name, Protocol: tp.Protocol, Port: tp.Default, Public: tp.Public}
		}
		if tp.Follows != "" {
			if _, ok := ports[tp.Name]; ok {
				return nil, say.Errorf("%w: the port %q always follows %q and cannot be chosen", ErrInvalid, tp.Name, tp.Follows)
			}
			// The template check puts the followed port first.
			for _, q := range out {
				if q.Name == tp.Follows {
					p.Port = q.Port + 1
				}
			}
			if p.Port > maxPort {
				return nil, say.Errorf("%w: port %s must be between %d and %d", ErrInvalid, tp.Follows, minPort, maxPort-1)
			}
		}
		if v, ok := ports[tp.Name]; ok {
			if v < minPort || v > maxPort {
				return nil, say.Errorf("%w: port %s must be between %d and %d", ErrInvalid, tp.Name, minPort, maxPort)
			}
			if p.Port != v {
				p.Note = ""
			}
			p.Port = v
		}
		p.Public, p.Protocol = tp.Public, tp.Protocol
		key := portKey(p.Port, p.Protocol)
		if owner := taken[key]; used[key] || (p.Public && owner != "" && owner != id) {
			name := p.Name
			if tp.Follows != "" {
				name = tp.Follows // the one the user can change
			}
			conflicts = append(conflicts, PortConflict{Name: name, Port: p.Port, Protocol: p.Protocol, UsedBy: owner})
		}
		used[key] = true
		out = append(out, p)
	}
	for name := range ports {
		if t.PortByName(name) == nil {
			return nil, say.Errorf("%w: the template has no port %q", ErrInvalid, name)
		}
	}
	if len(conflicts) > 0 {
		return nil, &PortConflictError{Conflicts: conflicts}
	}
	if err := m.d.Store.SetPorts(ctx, id, out); err != nil {
		return nil, err
	}
	m.portsChanged()
	return out, nil
}

// PreviewPorts returns the ports a new server would get now, with the
// reason when one is not the standard port.
func (m *Manager) PreviewPorts(ctx context.Context, templateID string) ([]store.Port, error) {
	t, ok := m.d.Templates.Get(templateID)
	if !ok {
		return nil, ErrUnknownTemplate
	}
	return m.allocatePorts(ctx, t, nil)
}

func (m *Manager) portsChanged() {
	m.kickDoors()
	if m.d.PortsChanged != nil {
		m.d.PortsChanged()
	}
}

// Listeners returns the ports open inside a running server, as
// "port/protocol", with true for those only the server itself can reach.
func (m *Manager) Listeners(ctx context.Context, id string) (map[string]bool, error) {
	res, err := m.d.Agent.ListListeners(ctx, connect.NewRequest(&agentv1.ListListenersRequest{InstanceId: id}))
	if err != nil {
		return nil, say.Errorf("%w: list open ports: %w", ErrAgent, err)
	}
	out := map[string]bool{}
	for _, l := range res.Msg.GetListeners() {
		proto := "tcp"
		if l.GetProtocol() == agentv1.Protocol_PROTOCOL_UDP {
			proto = "udp"
		}
		out[portKey(int(l.GetPort()), proto)] = l.GetLoopbackOnly()
	}
	return out, nil
}

// OnHost returns which of a server's public ports are taken on the host,
// which they are while the server runs.
func (m *Manager) OnHost(ctx context.Context, in store.Instance) (map[string]bool, error) {
	return m.hostBusy(ctx, in.Ports)
}

// Running reports whether a server runs, and whether it finished starting.
func (m *Manager) Running(in store.Instance) (isRunning, ready bool) {
	st := m.Status(in)
	return st.StartedAt != nil, st.State == StateRunning
}
