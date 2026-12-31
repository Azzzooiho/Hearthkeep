// SPDX-License-Identifier: AGPL-3.0-or-later

package safety

import (
	"cmp"
	"slices"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// Results of a check, from good to bad. Unknown is never shown as good.
const (
	OK      = "ok"
	Unknown = "unknown"
	Warn    = "warn"
	Bad     = "bad"
)

func rank(s string) int { return slices.Index([]string{OK, Unknown, Warn, Bad}, s) }

// Things the page offers to do. Every one can be undone.
const (
	// FixPanel closes the panel to the internet. It has its own way back:
	// it ends after a minute unless it is confirmed.
	FixPanel     = "panel"
	FixFence     = "fence"
	FixHome      = "home"
	FixWhitelist = "whitelist"
	FixForward   = "forward"
)

// Fix is something the page can do. Target is a server, or SiteTarget.
type Fix struct{ Kind, Target string }

// SiteTarget stands for the public join page.
const SiteTarget = "site"

// Item is one finding of a check. Code names its words on the page.
type Item struct {
	Status, Code string
	Values       map[string]any
	Instance     string
	Fix          *Fix
}

// Check is one question and its answer.
type Check struct {
	ID, Status, Code string
	Values           map[string]any
	Items            []Item
	Fix              *Fix
}

// Why the machine's firewall does not do its part.
const (
	FirewallOK     = ""
	FirewallHelper = "helper"
	FirewallFailed = "failed"
)

// Port is an open port, with who opened it.
type Port struct {
	Protocol     string
	Port         int
	LoopbackOnly bool
	Unit         string // systemd service
	Container    string
	Instance     string
	Published    bool // by Docker
	// Network is who gets an answer: NetAll, NetHome, NetTailscale or
	// NetContainers.
	Network string
}

// Who gets an answer on an open port, without a router or firewall between.
const (
	NetAll        = "all"
	NetHome       = "home"
	NetTailscale  = "tailscale"
	NetContainers = "containers" // only programs in Docker, on this machine
	netLocal      = "local"      // home and Tailscale; the panel refuses others
)

// Server is a game server.
type Server struct {
	ID, Name string
	// Minecraft is "java", "bedrock" or "".
	Minecraft string
	// Online and Whitelist are nil when the game has no such setting.
	Online, Whitelist *bool
	Public            []store.Port
	Private           []store.Port // such as RCON; never opened
	AutoForward       bool
	HomeAccess        bool
	Tunnel            bool // players come through playit.gg
	HostNetwork       bool // the fence cannot be put around it
}

// User is an account.
type User struct {
	ID               int64
	Name             string
	Admin, TwoFactor bool
	Created          time.Time
	Seen             time.Time // zero for never
}

// Outside is what a website saw when it tried the machine's ports.
type Outside struct {
	At           time.Time
	Open, Closed []int // TCP
}

// MachineUpdates are the system's waiting updates.
type MachineUpdates struct {
	At               time.Time // zero when nobody looked yet
	Unsupported      bool
	Failed           bool
	Security, Docker []string
	Others           int
}

// Router is what the router said.
type Router struct {
	At      time.Time // zero when nobody looked yet
	Answers bool      // it opens ports for whoever asks
}

// Facts are everything the checks look at.
type Facts struct {
	Now time.Time

	PanelLoopback bool
	PanelLocal    bool // only the home and Tailscale
	PanelPort     int
	SFTPPort      int // 0 when it is off
	JoinPort      int // 0 when the public join page is off
	JoinForward   bool
	TLS           bool
	ACME          bool // needs the internet to reach the panel
	OnInternet    bool // the machine has a public address itself
	Fence         bool
	Firewall      string
	GatesClosed   bool

	Ports    []Port
	NoPorts  bool // they could not be listed
	Outside  *Outside
	Servers  []Server
	DuckName string

	Users    []User
	Grants   []store.GrantRow
	Uses     []store.PermissionUse
	UseSince time.Time // when permission use began to be recorded

	Machine MachineUpdates
	Router  Router

	PanelLatest string // a newer version, or ""
	PanelLooked bool
}

// Judge answers every question of the safety check.
func Judge(f Facts) []Check {
	out := []Check{judgePanel(f), judgeAddress(f), judgePorts(f), judgeAdmin(f), judgeFence(f), judgeMinecraft(f), judgeAccounts(f), judgeRouter(f), judgeUpdates(f)}
	for i := range out {
		c := &out[i]
		for _, it := range c.Items {
			if rank(it.Status) > rank(c.Status) {
				c.Status = it.Status
			}
		}
		slices.SortStableFunc(c.Items, func(a, b Item) int { return cmp.Compare(rank(b.Status), rank(a.Status)) })
	}
	return out
}

// Overall is the page's result.
func Overall(cs []Check) (status string, unknown int) {
	status = OK
	for _, c := range cs {
		if c.Status == Unknown {
			unknown++
		} else if rank(c.Status) > rank(status) {
			status = c.Status
		}
	}
	return status, unknown
}

// fresh is how long an answer from outside counts.
const fresh = 7 * 24 * time.Hour

// outside says what the website saw of a TCP port: open, closed or "".
func (f Facts) outside(port int) string {
	switch {
	case f.Outside == nil || f.Now.Sub(f.Outside.At) > fresh:
		return ""
	case slices.Contains(f.Outside.Open, port):
		return "open"
	case slices.Contains(f.Outside.Closed, port):
		return "closed"
	}
	return ""
}

func judgePanel(f Facts) Check {
	c := Check{ID: "panel", Values: map[string]any{"port": f.PanelPort}}
	seen := f.outside(f.PanelPort)
	fix := &Fix{Kind: FixPanel}
	switch {
	case f.PanelLoopback:
		c.Status, c.Code = OK, "loopback"
		return c
	case seen == "open" && !f.ACME:
		c.Status, c.Code, c.Fix = Bad, "reachable", fix
		if f.PanelLocal {
			c.Fix = nil // closed since, or the test came through something at home
			c.Status, c.Code = Warn, "reachable_closed"
		}
	case f.PanelLocal && f.Firewall != FirewallOK:
		c.Status, c.Code = OK, "closed_alone"
	case f.PanelLocal:
		c.Status, c.Code = OK, "closed"
	case f.ACME:
		c.Status, c.Code = Warn, "acme"
	case f.OnInternet:
		c.Status, c.Code, c.Fix = Bad, "internet", fix
	case seen == "closed":
		c.Status, c.Code, c.Fix = Warn, "open_tested", fix
	default:
		c.Status, c.Code, c.Fix = Warn, "open", fix
	}
	if !f.TLS && !f.PanelLocal {
		c.Items = append(c.Items, Item{Status: Warn, Code: "panel_plain"})
	}
	return c
}

func judgeAddress(f Facts) Check {
	c := Check{ID: "address", Status: OK}
	add := func(code, instance string, v map[string]any) {
		c.Items = append(c.Items, Item{Status: Warn, Code: code, Instance: instance, Values: v})
	}
	if f.DuckName != "" {
		add("address_duck", "", map[string]any{"name": f.DuckName + ".duckdns.org"})
	}
	if f.JoinPort != 0 && !f.GatesClosed {
		add("address_site", "", map[string]any{"port": f.JoinPort})
	}
	tested, public := true, 0
	for _, s := range f.Servers {
		open := false
		for _, p := range s.Public {
			public++
			switch {
			case p.Protocol != "tcp" || f.outside(p.Port) == "":
				tested = false
			case f.outside(p.Port) == "open":
				open = true
			}
		}
		v := map[string]any{"server": s.Name}
		switch {
		case s.AutoForward && !f.GatesClosed:
			add("address_forward", s.ID, v)
		case open:
			add("address_open", s.ID, v)
		case s.Tunnel:
			c.Items = append(c.Items, Item{Status: OK, Code: "address_tunnel", Instance: s.ID, Values: v})
		}
	}
	switch {
	case slices.ContainsFunc(c.Items, func(i Item) bool { return i.Status == Warn }):
		c.Status, c.Code = Warn, "visible"
	case public == 0:
		c.Code = "nobody"
	case f.OnInternet:
		c.Status, c.Code = Warn, "visible"
	case tested:
		c.Code = "hidden"
	default:
		c.Status, c.Code = Unknown, "cannot_tell"
	}
	return c
}

// risky are ports that nobody else should reach, by what usually uses them.
var risky = map[int]string{
	23: "telnet", 111: "share", 137: "share", 138: "share", 139: "share", 445: "share", 2049: "share",
	1433: "database", 3306: "database", 5432: "database", 6379: "database", 9200: "database", 11211: "database", 27017: "database",
	3389: "desktop", 5900: "desktop", 5901: "desktop",
}

// ephemeral is where Linux takes ports from for programs that only ask
// something: net.ipv4.ip_local_port_range.
const ephemeral = 32768

func judgePorts(f Facts) Check {
	c := Check{ID: "ports", Status: OK, Code: "listed"}
	if f.NoPorts {
		c.Status, c.Code = Unknown, "not_listed"
		return c
	}
	names := map[string]string{}
	for _, s := range f.Servers {
		names[s.ID] = s.Name
	}
	private, short := 0, 0
	for _, p := range f.Ports {
		if p.LoopbackOnly {
			private++
			continue
		}
		if p.Protocol == "udp" && p.Port >= ephemeral && !p.Published && p.Instance == "" {
			short++
			continue
		}
		it := Item{Status: OK, Values: map[string]any{"port": p.Port, "protocol": p.Protocol, "who": cmp.Or(p.Container, p.Unit)}, Instance: p.Instance}
		seen := ""
		if p.Protocol == "tcp" {
			seen = f.outside(p.Port)
		}
		it.Values["outside"], it.Values["network"] = seen, cmp.Or(p.Network, NetAll)
		kind := risky[p.Port]
		own := p.Protocol == "tcp" && p.Container == ""
		switch {
		case p.Instance != "":
			it.Code, it.Values["who"] = "port_server", cmp.Or(names[p.Instance], p.Container)
		case own && p.Port == f.PanelPort:
			it.Code = "port_panel"
			if f.PanelLocal {
				it.Values["network"] = netLocal
			}
		case own && p.Port == f.SFTPPort:
			it.Code = "port_sftp"
			if f.PanelLocal {
				it.Values["network"] = netLocal
			}
		case own && p.Port == f.JoinPort:
			it.Code = "port_join"
		case p.Port == 2375 || p.Port == 2376 || p.Unit == "docker.service" && p.Protocol == "tcp":
			it.Status, it.Code = Bad, "port_docker"
		case kind != "" && p.Network == NetContainers:
			it.Code = "port_program"
		case kind != "":
			it.Status, it.Code = Warn, "port_"+kind
		case p.Unit == "ssh.service" || p.Unit == "sshd.service" || p.Unit == "" && p.Container == "" && p.Protocol == "tcp" && p.Port == 22:
			it.Code = "port_ssh"
		case p.Container != "":
			it.Code = "port_container"
		case p.Unit != "":
			it.Code = "port_program"
		default:
			it.Status, it.Code = Unknown, "port_unknown"
		}
		// A game's port, and the page friends ask on, may be open. Nothing else.
		meant := it.Code == "port_server" || it.Code == "port_join" || it.Code == "port_panel" && f.ACME
		if seen == "open" && !meant {
			it.Status = Bad
		}
		c.Items = append(c.Items, it)
	}
	c.Values = map[string]any{"count": len(c.Items), "private": private, "short": short}
	return c
}

func judgeAdmin(f Facts) Check {
	c := Check{ID: "admin", Status: OK, Code: "asked"}
	reached := func(port int, proto string) bool {
		return slices.ContainsFunc(f.Ports, func(p Port) bool { return p.Port == port && p.Protocol == proto && !p.LoopbackOnly })
	}
	rcon := Item{Status: OK, Code: "rcon_closed"}
	docker := Item{Status: OK, Code: "docker_closed"}
	if f.NoPorts {
		rcon, docker = Item{Status: Unknown, Code: "rcon_unknown"}, Item{Status: Unknown, Code: "docker_unknown"}
	}
	for _, s := range f.Servers {
		for _, p := range s.Private {
			if reached(p.Port, p.Protocol) && slices.ContainsFunc(f.Ports, func(o Port) bool { return o.Port == p.Port && o.Instance == s.ID }) {
				rcon = Item{Status: Bad, Code: "rcon_open", Instance: s.ID, Values: map[string]any{"server": s.Name, "port": p.Port}}
			}
		}
	}
	for _, p := range f.Ports {
		if !p.LoopbackOnly && p.Protocol == "tcp" && !p.Published && (p.Port == 2375 || p.Port == 2376 || p.Unit == "docker.service") {
			docker = Item{Status: Bad, Code: "docker_open", Values: map[string]any{"port": p.Port}}
		}
	}
	sftp := Item{Status: OK, Code: "sftp_off", Values: map[string]any{"port": f.SFTPPort}}
	switch {
	case f.SFTPPort == 0:
	case f.PanelLocal:
		sftp.Code = "sftp_local"
	case f.outside(f.SFTPPort) == "open" || f.OnInternet:
		sftp.Status, sftp.Code, sftp.Fix = Bad, "sftp_reachable", &Fix{Kind: FixPanel}
	default:
		sftp.Status, sftp.Code, sftp.Fix = Warn, "sftp_open", &Fix{Kind: FixPanel}
	}
	if f.ACME {
		sftp.Fix = nil
	}
	c.Items = []Item{rcon, sftp, docker}
	return c
}

func judgeFence(f Facts) Check {
	c := Check{ID: "fence", Status: OK, Code: "closed"}
	switch {
	case len(f.Servers) == 0:
		c.Code = "nobody"
		return c
	case !f.Fence:
		c.Status, c.Code, c.Fix = Bad, "off", &Fix{Kind: FixFence}
		return c
	case f.Firewall != FirewallOK:
		c.Status, c.Code = Bad, "missing_"+f.Firewall
		return c
	}
	for _, s := range f.Servers {
		v := map[string]any{"server": s.Name}
		switch {
		case s.HostNetwork:
			c.Items = append(c.Items, Item{Status: Warn, Code: "fence_beside", Instance: s.ID, Values: v})
		case s.HomeAccess:
			c.Items = append(c.Items, Item{Status: Warn, Code: "fence_home", Instance: s.ID, Values: v, Fix: &Fix{FixHome, s.ID}})
		}
	}
	if len(c.Items) > 0 {
		c.Code = "partly"
	}
	return c
}

func judgeMinecraft(f Facts) Check {
	c := Check{ID: "minecraft", Status: OK, Code: "nobody"}
	for _, s := range f.Servers {
		if s.Minecraft == "" {
			continue
		}
		c.Code = "asked"
		v := map[string]any{"server": s.Name}
		if s.Online != nil && !*s.Online {
			c.Items = append(c.Items, Item{Status: Bad, Code: "mc_offline", Instance: s.ID, Values: v})
		}
		if s.Whitelist != nil && !*s.Whitelist {
			c.Items = append(c.Items, Item{Status: Warn, Code: "mc_everyone", Instance: s.ID, Values: v, Fix: &Fix{FixWhitelist, s.ID}})
		}
		if (s.Online == nil || *s.Online) && (s.Whitelist == nil || *s.Whitelist) {
			c.Items = append(c.Items, Item{Status: OK, Code: "mc_guarded", Instance: s.ID, Values: v})
		}
	}
	return c
}

const (
	unusedAfter = 90 * 24 * time.Hour
	newAccount  = 30 * 24 * time.Hour
	// learnUse is how long permission use is recorded before the page says
	// that something is not needed, needless how long ago it must be.
	learnUse = 30 * 24 * time.Hour
	needless = 60 * 24 * time.Hour
)

// ordinary permissions only let someone look, or are what friends are for.
var ordinary = []rbac.Perm{rbac.View, rbac.ConsoleRead, rbac.Memories}

func judgeAccounts(f Facts) Check {
	c := Check{ID: "accounts", Status: OK, Code: "asked"}
	reachable := f.outside(f.PanelPort) == "open" && !f.PanelLocal || f.OnInternet && !f.PanelLocal
	days := func(t time.Time) int { return int(f.Now.Sub(t).Hours() / 24) }
	for _, u := range f.Users {
		v := map[string]any{"name": u.Name}
		if u.Admin && !u.TwoFactor {
			it := Item{Status: Warn, Code: "admin_no_2fa", Values: v}
			if reachable {
				it.Status = Bad
			}
			c.Items = append(c.Items, it)
		}
		switch {
		case u.Seen.IsZero() && f.Now.Sub(u.Created) > newAccount:
			c.Items = append(c.Items, Item{Status: Warn, Code: "account_never", Values: map[string]any{"name": u.Name, "count": days(u.Created)}})
			continue
		case !u.Seen.IsZero() && f.Now.Sub(u.Seen) > unusedAfter:
			c.Items = append(c.Items, Item{Status: Warn, Code: "account_unused", Values: map[string]any{"name": u.Name, "count": days(u.Seen)}})
			continue
		}
		if u.Admin {
			continue
		}
		if it, ok := f.unneeded(u); ok {
			c.Items = append(c.Items, it)
		}
	}
	if left := learnUse - f.Now.Sub(f.UseSince); left > 0 && slices.ContainsFunc(f.Users, func(u User) bool { return !u.Admin }) {
		c.Items = append(c.Items, Item{Status: Unknown, Code: "access_learning", Values: map[string]any{"count": int(left.Hours()/24) + 1}})
	}
	return c
}

// unneeded finds what someone may do but did not do for a long time.
func (f Facts) unneeded(u User) (Item, bool) {
	since := f.UseSince
	if u.Created.After(since) {
		since = u.Created
	}
	if f.Now.Sub(since) < learnUse {
		return Item{}, false
	}
	var perms []string
	for _, g := range f.Grants {
		if g.UserID != u.ID {
			continue
		}
		for _, p := range g.Permissions {
			if slices.Contains(ordinary, rbac.Perm(p)) || slices.Contains(perms, p) {
				continue
			}
			if !slices.ContainsFunc(f.Uses, func(x store.PermissionUse) bool {
				return x.UserID == u.ID && x.Permission == p && f.Now.Sub(x.LastDay) < needless
			}) {
				perms = append(perms, p)
			}
		}
	}
	if len(perms) == 0 {
		return Item{}, false
	}
	slices.Sort(perms)
	return Item{Status: Warn, Code: "access_unneeded", Values: map[string]any{"name": u.Name, "permissions": perms}}, true
}

func judgeRouter(f Facts) Check {
	c := Check{ID: "router", Status: OK, Code: "silent"}
	for _, s := range f.Servers {
		if s.AutoForward {
			c.Items = append(c.Items, Item{Status: Warn, Code: "router_server", Instance: s.ID, Values: map[string]any{"server": s.Name}, Fix: &Fix{FixForward, s.ID}})
		}
	}
	if f.JoinPort != 0 && f.JoinForward {
		c.Items = append(c.Items, Item{Status: Warn, Code: "router_site", Values: map[string]any{"port": f.JoinPort}, Fix: &Fix{FixForward, SiteTarget}})
	}
	switch {
	case len(c.Items) > 0:
		c.Code = "used"
	case f.Router.At.IsZero():
		c.Status, c.Code = Unknown, "not_looked"
	case f.Router.Answers:
		c.Status, c.Code = Warn, "answers"
	}
	return c
}

// listed is how many packages the page names.
const listed = 12

func judgeUpdates(f Facts) Check {
	c := Check{ID: "updates", Status: OK, Code: "asked"}
	some := func(status, code string, names []string) Item {
		return Item{Status: status, Code: code, Values: map[string]any{"count": len(names), "names": names[:min(len(names), listed)]}}
	}
	m := f.Machine
	switch {
	case m.Unsupported:
		c.Items = append(c.Items, Item{Status: Unknown, Code: "machine_unsupported"})
	case m.At.IsZero() && !m.Failed:
		c.Items = append(c.Items, Item{Status: Unknown, Code: "machine_not_looked"})
	case m.Failed:
		c.Items = append(c.Items, Item{Status: Unknown, Code: "machine_failed"})
	default:
		if len(m.Security) > 0 {
			c.Items = append(c.Items, some(Warn, "machine_security", m.Security))
		} else {
			c.Items = append(c.Items, Item{Status: OK, Code: "machine_fine", Values: map[string]any{"count": m.Others}})
		}
		if len(m.Docker) > 0 {
			c.Items = append(c.Items, some(Warn, "docker_waiting", m.Docker))
		} else {
			c.Items = append(c.Items, Item{Status: OK, Code: "docker_fine"})
		}
	}
	switch {
	case f.PanelLatest != "":
		c.Items = append(c.Items, Item{Status: Warn, Code: "panel_waiting", Values: map[string]any{"version": f.PanelLatest}})
	case !f.PanelLooked:
		c.Items = append(c.Items, Item{Status: Unknown, Code: "panel_not_looked"})
	default:
		c.Items = append(c.Items, Item{Status: OK, Code: "panel_fine"})
	}
	return c
}
