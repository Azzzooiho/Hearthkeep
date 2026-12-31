// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// Letting players of the other Minecraft edition in: installs Geyser and
// Floodgate and gives the server its own ports for them. Bedrock contacts a
// server over TCP and plays over UDP (NetherNet), so it takes both.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
)

// BridgeStatus says whether Bedrock players can join a Java server.
type BridgeStatus struct {
	// Supported is false for server types that cannot do it.
	Supported bool
	// Enabled means the server has the port for them.
	Enabled bool
	Ports   []store.Port
	// Missing are add-ons that were removed or turned off by hand.
	Missing []string
	Names   []string
	Flavors []string // the server types that can
}

func bridgePorts(in store.Instance, t *templates.Template) []store.Port {
	if t.Bridge == nil {
		return nil
	}
	var out []store.Port
	for _, p := range in.Ports {
		if slices.Contains(t.Bridge.Ports, p.Name) {
			out = append(out, p)
		}
	}
	return out
}

func (m *Manager) bridgeOn(in store.Instance, t *templates.Template) bool {
	return len(bridgePorts(in, t)) > 0
}

func bridgeMods(in store.Instance, t *templates.Template) []templates.BridgeMod {
	for _, a := range t.Bridge.Addons {
		if slices.Contains(a.Flavors, in.Install["flavor"]) {
			return a.Mods
		}
	}
	return nil
}

// Bridge tells whether Bedrock players can join.
func (m *Manager) Bridge(ctx context.Context, id string) (BridgeStatus, error) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return BridgeStatus{}, err
	}
	var st BridgeStatus
	if t.Bridge == nil {
		return st, nil
	}
	for _, a := range t.Bridge.Addons {
		st.Flavors = append(st.Flavors, a.Flavors...)
	}
	want := bridgeMods(in, t)
	st.Supported = len(want) > 0
	st.Ports = bridgePorts(in, t)
	st.Enabled = len(st.Ports) > 0
	for _, w := range want {
		st.Names = append(st.Names, w.Name)
	}
	if !st.Enabled || !st.Supported {
		return st, nil
	}
	_, have, err := m.Mods(ctx, id)
	if err != nil {
		return st, err
	}
	for _, w := range want {
		if !slices.ContainsFunc(have, func(e InstalledMod) bool {
			return e.Source == w.Source && e.ProjectID == w.Project && e.Enabled && !e.Missing
		}) {
			st.Missing = append(st.Missing, w.Name)
		}
	}
	return st, nil
}

// SetBridge lets Bedrock players in or stops doing so. The server must be
// stopped, because its ports change.
func (m *Manager) SetBridge(ctx context.Context, id string, on bool, by string) error {
	_, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return err
	}
	if t.Bridge == nil {
		return say.Errorf("%w: this game cannot do that", ErrInvalid)
	}
	l, err := m.claim(id, "configuring")
	if err != nil {
		return err
	}
	defer m.release(l, "")
	if m.isRunning(id) {
		return say.Errorf("%w: stop the server first", ErrState)
	}
	in, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	want := bridgeMods(in, t)
	if !on {
		return m.bridgeOff(ctx, in, t, want)
	}
	if len(want) == 0 {
		return say.Errorf("%w: this server type cannot do it. Paper, Purpur, Fabric and NeoForge can", ErrInvalid)
	}
	// Ask for all of them before changing anything.
	mc, err := m.modContext(ctx, id)
	if err != nil {
		return err
	}
	for _, w := range want {
		src, err := m.modSource(mc, w.Source)
		if err != nil {
			return err
		}
		vs, err := src.Versions(ctx, w.Project, mc.target)
		if err != nil {
			return say.Errorf("%w: could not look up %s: %w", ErrSite, w.Name, err)
		}
		if _, ok := mods.Latest(vs); !ok {
			return say.Errorf("%w: %s has no version for Minecraft %s yet. New Minecraft versions often take a few days; an older version works now", ErrInvalid, w.Name, mc.target.GameVersion)
		}
	}
	_, had, err := m.Mods(ctx, id)
	if err != nil {
		return err
	}
	var added []string
	undo := func() {
		for _, f := range added {
			if err := m.RemoveMod(context.WithoutCancel(ctx), id, f); err != nil {
				m.d.Log.Warn("undo bridge add-on", "instance", id, "file", f, "err", err)
			}
		}
	}
	for _, w := range want {
		done, err := m.InstallMod(ctx, id, w.Source, w.Project, "", by)
		for _, e := range done {
			if !slices.ContainsFunc(had, func(h InstalledMod) bool { return h.Source == e.Source && h.ProjectID == e.ProjectID }) {
				added = append(added, e.File)
			}
		}
		if err != nil {
			undo()
			return fmt.Errorf("install %s: %w", w.Name, err)
		}
	}
	if m.bridgeOn(in, t) {
		return nil // only the add-ons were missing
	}
	only := *t
	only.Ports = nil
	for _, name := range t.Bridge.Ports {
		p := *t.PortByName(name)
		p.Optional = false
		only.Ports = append(only.Ports, p)
	}
	ports, err := m.allocatePorts(ctx, &only, nil)
	if err == nil {
		err = m.d.Store.SetPorts(ctx, id, append(slices.Clone(in.Ports), ports...))
	}
	if err != nil {
		undo()
		return err
	}
	m.portsChanged()
	return nil
}

func (m *Manager) bridgeOff(ctx context.Context, in store.Instance, t *templates.Template, want []templates.BridgeMod) error {
	if len(want) > 0 {
		_, have, err := m.Mods(ctx, in.ID)
		if err != nil {
			return err
		}
		for _, e := range have {
			if slices.ContainsFunc(want, func(w templates.BridgeMod) bool { return w.Source == e.Source && w.Project == e.ProjectID }) {
				if err := m.RemoveMod(ctx, in.ID, e.File); err != nil && !errors.Is(err, ErrModNotFound) {
					return err
				}
			}
		}
	}
	if !m.bridgeOn(in, t) {
		return nil
	}
	for i := range t.ConfigFiles {
		cf := &t.ConfigFiles[i]
		e, err := m.loadConfig(ctx, in.ID, cf)
		if err != nil {
			return err
		}
		for _, c := range t.Bridge.Config {
			if c.File == cf.Path {
				e.file.Set(c.Key, c.Off)
			}
		}
		if err := m.saveConfig(ctx, in.ID, cf.Path, e); err != nil {
			return err
		}
	}
	ports := slices.DeleteFunc(slices.Clone(in.Ports), func(p store.Port) bool { return slices.Contains(t.Bridge.Ports, p.Name) })
	if err := m.d.Store.SetPorts(ctx, in.ID, ports); err != nil {
		return err
	}
	m.portsChanged()
	return nil
}

// ErrSite means a website the panel needs did not answer.
var ErrSite = say.New("a website did not answer")

// ---- how to join ----

// JoinGuide is one way to connect, ready to show.
type JoinGuide struct {
	Title string
	// Address is what to type, or Host and Port when the game asks for
	// them apart. All are empty when players search by name.
	Address string
	Host    string
	Port    int
	Steps   []string
}

// At says where a port is on the internet when a tunnel carries it.
type At struct {
	Address, Host string
	Port          int
}

// JoinGuides explains how to connect to a server at host. Ports in through
// are reached at the address given there, and the others not at all.
func (m *Manager) JoinGuides(ctx context.Context, id, host string, through map[string]At) (guides []JoinGuide, password bool, err error) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return nil, false, err
	}
	guides = []JoinGuide{}
	if t.Join == nil {
		return guides, false, nil
	}
	vals := t.WithDefaults(in.Settings)
	if k := t.Join.PasswordSetting; k != "" {
		password = templates.Format(vals[k]) != ""
	}
	// The page is public: no password can reach it, whatever a template asks.
	open := templates.Values{}
	for k, v := range vals {
		if lk := strings.ToLower(k); k != t.Join.PasswordSetting && !strings.Contains(lk, "password") && !strings.Contains(lk, "token") && !strings.Contains(lk, "secret") {
			open[k] = v
		}
	}
	rc := renderContext(in, open, nil)
	for _, g := range t.Join.Guides {
		var port *store.Port
		for i := range in.Ports {
			if in.Ports[i].Name == g.Port {
				port = &in.Ports[i]
			}
		}
		if port == nil {
			continue
		}
		tp := t.PortByName(g.Port)
		out := JoinGuide{Title: g.Title, Steps: []string{}}
		addr := host
		if !tp.Implied || port.Port != tp.Default {
			addr = fmt.Sprintf("%s:%d", host, port.Port)
		}
		at := At{Address: addr, Host: host, Port: port.Port}
		if through != nil {
			var ok bool
			if at, ok = through[g.Port]; !ok {
				continue
			}
		}
		rc.Join = templates.JoinInfo{Address: at.Address, Host: at.Host, Port: at.Port, Password: password, Tunnel: through != nil}
		switch g.Address {
		case "":
			out.Address = at.Address
		case "split":
			out.Host, out.Port = at.Host, at.Port
		}
		for _, expr := range g.Steps {
			s, err := templates.Render(expr, rc)
			if err != nil {
				return nil, false, fmt.Errorf("join guide %q: %w", g.Title, err)
			}
			if s = strings.TrimSpace(s); s != "" {
				out.Steps = append(out.Steps, s)
			}
		}
		guides = append(guides, out)
	}
	return guides, password, nil
}
