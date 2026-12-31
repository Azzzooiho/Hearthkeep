// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// What a game must know when players come through a tunnel. The tunnel
// itself is kept by package tunnels.

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/configfmt/yamlkv"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// TunnelChoice is how a server uses the tunnel.
type TunnelChoice struct {
	On bool
	// Real passes on players' real addresses; Geyser also carries Bedrock
	// players of a Java server. Either stops direct joins of those players.
	Real, Geyser bool
}

// TunnelAbilities says which choices a server has.
type TunnelAbilities struct {
	// Shared means that this kind of server slows down players who join from
	// one address, and the panel relaxes that.
	Real, Geyser, Shared bool
}

func tunnelSettings(in store.Instance, list []templates.TunnelSetting) []templates.TunnelSetting {
	var out []templates.TunnelSetting
	for _, x := range list {
		if len(x.Flavors) == 0 || slices.Contains(x.Flavors, in.Install["flavor"]) {
			out = append(out, x)
		}
	}
	return out
}

func (m *Manager) tunnelAbilities(in store.Instance, t *templates.Template) TunnelAbilities {
	if t.Tunnel == nil {
		return TunnelAbilities{}
	}
	return TunnelAbilities{
		Real:   len(tunnelSettings(in, t.Tunnel.Real)) > 0,
		Shared: len(tunnelSettings(in, t.Tunnel.Shared)) > 0,
		Geyser: len(tunnelSettings(in, t.Tunnel.Geyser)) > 0 && m.bridgeOn(in, t),
	}
}

// SetTunnel changes how a server uses the tunnel. The parts that change the
// game's own settings need a stopped server: until it starts again, the game
// and the tunnel would not understand each other.
func (m *Manager) SetTunnel(ctx context.Context, id string, c TunnelChoice) error {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return err
	}
	can := m.tunnelAbilities(in, t)
	switch {
	case !slices.ContainsFunc(t.Ports, func(p templates.Port) bool { return p.Public }):
		return say.Errorf("%w: this game has no port for players", ErrInvalid)
	case c.Real && !can.Real:
		return say.Errorf("%w: only Paper and Purpur servers can be told players' real addresses", ErrInvalid)
	case c.Geyser && !can.Geyser:
		return say.Errorf("%w: let Bedrock players in first; that is on the Players page", ErrInvalid)
	}
	if !c.On {
		c.Real, c.Geyser = false, false
	}
	if in.Tunnel == c.On && in.TunnelReal == c.Real && in.TunnelGeyser == c.Geyser {
		return nil
	}
	// Switching it off must always work, so strangers are out at once.
	if c.On && (in.TunnelReal != c.Real || in.TunnelGeyser != c.Geyser) {
		l, err := m.claim(id, "configuring")
		if err != nil {
			return err
		}
		defer m.release(l, "")
		if m.isRunning(id) {
			return say.Errorf("%w: stop the server first", ErrState)
		}
	}
	if err := m.d.Store.SetTunnel(ctx, id, c.On, c.Real, c.Geyser); err != nil {
		return err
	}
	m.portsChanged() // also makes a sleeping server's port follow
	return nil
}

// tunnelInfo is what the start command and the settings can use.
func (m *Manager) tunnelInfo(ctx context.Context, in store.Instance, t *templates.Template) templates.TunnelInfo {
	if !in.Tunnel || !in.TunnelGeyser || !m.tunnelAbilities(in, t).Geyser || m.d.TunnelToken == nil {
		return templates.TunnelInfo{}
	}
	token, endpoint := m.d.TunnelToken(ctx, in.ID)
	if token == "" {
		m.panel(ctx, in.ID, "The tunnel for Bedrock players is not ready yet, so they cannot join through it this time. Restart the server in a few minutes.")
		return templates.TunnelInfo{}
	}
	return templates.TunnelInfo{Geyser: true, Token: token, Endpoint: endpoint}
}

// writeTunnelConfig makes the game's own settings fit the tunnel.
func (m *Manager) writeTunnelConfig(ctx context.Context, in store.Instance, t *templates.Template, rc *templates.Context) error {
	if t.Tunnel == nil {
		return nil
	}
	docs := map[string]*yamlkv.File{}
	changed := map[string]bool{}
	apply := func(list []templates.TunnelSetting, active bool) error {
		for _, x := range tunnelSettings(in, list) {
			if !active && x.Off == "" {
				continue
			}
			f := docs[x.File]
			if f == nil {
				data, _, err := m.readFile(ctx, in.ID, x.File)
				if err != nil {
					return err
				}
				if len(data) == 0 && !active {
					continue
				}
				f = yamlkv.Parse(data)
				docs[x.File] = f
			}
			want, err := templates.Render(x.On, rc)
			if err != nil {
				return fmt.Errorf("%s: %s: %w", x.File, x.Key, err)
			}
			path := strings.Split(x.Key, ".")
			have, _ := f.GetPath(path...)
			switch {
			case active && have != want:
				f.SetPath(want, path...)
			case !active && have == want:
				f.SetPath(x.Off, path...)
			default:
				continue
			}
			changed[x.File] = true
		}
		return nil
	}
	for _, x := range []struct {
		list   []templates.TunnelSetting
		active bool
	}{
		{t.Tunnel.Shared, in.Tunnel && !in.TunnelReal},
		{t.Tunnel.Real, in.Tunnel && in.TunnelReal},
		{t.Tunnel.Geyser, rc.Tunnel.Geyser},
	} {
		if err := apply(x.list, x.active); err != nil {
			return err
		}
	}
	for name := range changed {
		if err := m.writeFile(ctx, in.ID, name, docs[name].Bytes()); err != nil {
			return err
		}
	}
	return nil
}

// TunnelView is what the panel shows about a server's choices.
type TunnelView struct {
	Choice TunnelChoice
	Can    TunnelAbilities
	// Restart means the running game does not know about the tunnel yet, so
	// friends who join at the same time block each other.
	Restart bool
	Running bool
}

// Tunnel describes a server's choices.
func (m *Manager) Tunnel(ctx context.Context, id string) (TunnelView, error) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return TunnelView{}, err
	}
	v := TunnelView{
		Choice: TunnelChoice{On: in.Tunnel, Real: in.TunnelReal, Geyser: in.TunnelGeyser},
		Can:    m.tunnelAbilities(in, t), Running: m.isRunning(id),
	}
	var list []templates.TunnelSetting
	stale := func(have string, x templates.TunnelSetting) bool { return have != x.On }
	switch {
	case !v.Running:
	case in.Tunnel && !in.TunnelReal && v.Can.Shared:
		list = t.Tunnel.Shared
	case !in.Tunnel && v.Can.Real:
		// It still only takes players who come through the tunnel.
		list, stale = t.Tunnel.Real, func(have string, x templates.TunnelSetting) bool { return have == x.On }
	}
	if list != nil {
		for _, x := range tunnelSettings(in, list) {
			data, _, err := m.readFile(ctx, id, x.File)
			if err != nil {
				return v, nil //nolint:nilerr // only a hint
			}
			if have, _ := yamlkv.Parse(data).GetPath(strings.Split(x.Key, ".")...); stale(have, x) {
				v.Restart = true
			}
		}
	}
	return v, nil
}

// addressBans are Minecraft's commands that shut out an address.
var addressBans = []string{"ban-ip", "minecraft:ban-ip", "bukkit:ban-ip", "banip", "essentials:banip"}

// checkAddressBan refuses to ban an address that all players share. Banning
// an address on the internet is fine: it is not the tunnel's.
func checkAddressBan(in store.Instance, line string) error {
	if !in.Tunnel || in.TunnelReal {
		return nil
	}
	f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "/"))
	if len(f) < 2 || !slices.Contains(addressBans, strings.ToLower(f[0])) {
		return nil
	}
	if a, err := netip.ParseAddr(f[1]); err == nil && !a.IsPrivate() && !a.IsLoopback() {
		return nil
	}
	return say.Errorf("%w: everyone who comes through the tunnel has the same address here, so this would ban all of them. Ban the player by name instead: ban %s", ErrInvalid, "NAME")
}
