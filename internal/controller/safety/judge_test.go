// SPDX-License-Identifier: AGPL-3.0-or-later

package safety

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

var (
	now     = time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	yes, no = true, false
)

// good is an installation without anything to complain about.
func good() Facts {
	return Facts{
		Now: now, PanelLocal: true, PanelPort: 8420, SFTPPort: 8422, TLS: true, Fence: true,
		Ports: []Port{
			{Protocol: "tcp", Port: 22, Unit: "ssh.service"},
			{Protocol: "tcp", Port: 8420, Unit: "hearthkeep.service"},
			{Protocol: "tcp", Port: 8422, Unit: "hearthkeep.service"},
			{Protocol: "tcp", Port: 25565, Container: "hearthkeep-a", Instance: "a", Published: true},
			{Protocol: "tcp", Port: 25575, LoopbackOnly: true},
		},
		Outside: &Outside{At: now.Add(-time.Hour), Closed: []int{22, 8420, 8422, 25565}},
		Servers: []Server{{
			ID: "a", Name: "Survival", Minecraft: "java", Online: &yes, Whitelist: &yes,
			Public: []store.Port{{Name: "game", Protocol: "tcp", Port: 25565}}, Private: []store.Port{{Name: "rcon", Protocol: "tcp", Port: 25575}},
		}},
		Users:    []User{{ID: 1, Name: "me", Admin: true, TwoFactor: true, Created: now.AddDate(-1, 0, 0), Seen: now}},
		UseSince: now.AddDate(0, -6, 0),
		Machine:  MachineUpdates{At: now}, Router: Router{At: now}, PanelLooked: true,
	}
}

func check(t *testing.T, f Facts, id string) Check {
	t.Helper()
	for _, c := range Judge(f) {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no check %q", id)
	return Check{}
}

func (c Check) String() string {
	out := []string{c.Status + " " + c.Code}
	for _, i := range c.Items {
		s := i.Status + " " + i.Code
		if i.Fix != nil {
			s += " [" + i.Fix.Kind + "]"
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

func TestAllGood(t *testing.T) {
	cs := Judge(good())
	if s, unknown := Overall(cs); s != OK || unknown != 0 {
		for _, c := range cs {
			t.Log(c.ID, c)
		}
		t.Errorf("overall %s, %d unknown", s, unknown)
	}
}

func TestJudge(t *testing.T) {
	for _, x := range []struct {
		name, id string
		change   func(*Facts)
		want     string
	}{
		{"open, never tested", "panel", func(f *Facts) { f.PanelLocal, f.Outside = false, nil }, "warn open"},
		{"open, tested closed", "panel", func(f *Facts) { f.PanelLocal = false }, "warn open_tested"},
		{"an old test does not count", "panel", func(f *Facts) { f.PanelLocal = false; f.Outside.At = now.AddDate(0, 0, -8) }, "warn open"},
		{"on the internet", "panel", func(f *Facts) { f.PanelLocal = false; f.Outside = &Outside{At: now, Open: []int{8420}} }, "bad reachable"},
		{"no https", "panel", func(f *Facts) { f.PanelLocal, f.TLS = false, false }, "warn open_tested, warn panel_plain"},
		{"without the firewall the panel still refuses", "panel", func(f *Facts) { f.Firewall = FirewallHelper }, "ok closed_alone"},
		{"rented server", "panel", func(f *Facts) { f.PanelLocal, f.OnInternet = false, true }, "bad internet"},
		{"let's encrypt", "panel", func(f *Facts) { f.PanelLocal, f.ACME = false, true; f.Outside.Open = []int{8420} }, "warn acme"},

		{"udp cannot be tested", "address", func(f *Facts) { f.Servers[0].Public[0].Protocol = "udp" }, "unknown cannot_tell"},
		{"not tested", "address", func(f *Facts) { f.Outside = nil }, "unknown cannot_tell"},
		{"by hand", "address", func(f *Facts) { f.Outside = &Outside{At: now, Open: []int{25565}} }, "warn visible, warn address_open"},
		{"every way", "address", func(f *Facts) { f.DuckName, f.JoinPort, f.Servers[0].AutoForward = "x", 8443, true }, "warn visible, warn address_duck, warn address_site, warn address_forward"},

		{"not listed", "ports", func(f *Facts) { f.NoPorts = true }, "unknown not_listed"},
		{"a database at home", "ports", func(f *Facts) { f.Ports = []Port{{Protocol: "tcp", Port: 3306, Unit: "mariadb.service"}} }, "warn listed, warn port_database"},
		{"ssh on the internet", "ports", func(f *Facts) { f.Outside.Open, f.Outside.Closed = []int{22}, nil }, "bad listed, bad port_ssh, ok port_panel, ok port_sftp, ok port_server"},
		{"a game on the internet is fine", "ports", func(f *Facts) { f.Outside = &Outside{At: now, Open: []int{25565}} }, "ok listed, ok port_ssh, ok port_panel, ok port_sftp, ok port_server"},
		{"nobody knows whose", "ports", func(f *Facts) { f.Ports = []Port{{Protocol: "tcp", Port: 9999}} }, "unknown listed, unknown port_unknown"},
		{"programs that only ask", "ports", func(f *Facts) { f.Ports = []Port{{Protocol: "udp", Port: 41000}} }, "ok listed"},
		{"docker's own port", "ports", func(f *Facts) { f.Ports = []Port{{Protocol: "tcp", Port: 2375, Unit: "docker.service"}} }, "bad listed, bad port_docker"},

		{"docker's own port again", "admin", func(f *Facts) { f.Ports = append(f.Ports, Port{Protocol: "tcp", Port: 2375}) }, "bad asked, bad docker_open, ok rcon_closed, ok sftp_local"},
		{"rcon reachable", "admin", func(f *Facts) { f.Ports = append(f.Ports, Port{Protocol: "tcp", Port: 25575, Instance: "a"}) }, "bad asked, bad rcon_open, ok sftp_local, ok docker_closed"},
		{"sftp open at home", "admin", func(f *Facts) { f.PanelLocal = false }, "warn asked, warn sftp_open [panel], ok rcon_closed, ok docker_closed"},
		{"sftp off", "admin", func(f *Facts) { f.PanelLocal, f.SFTPPort = false, 0 }, "ok asked, ok rcon_closed, ok sftp_off, ok docker_closed"},
		{"nothing listed", "admin", func(f *Facts) { f.NoPorts, f.Ports = true, nil }, "unknown asked, unknown rcon_unknown, unknown docker_unknown, ok sftp_local"},

		{"off", "fence", func(f *Facts) { f.Fence = false }, "bad off"},
		{"no firewall", "fence", func(f *Facts) { f.Firewall = FirewallContainer }, "bad missing_container"},
		{"exceptions", "fence", func(f *Facts) {
			f.Servers[0].HomeAccess = true
			f.Servers = append(f.Servers, Server{ID: "b", HostNetwork: true})
		}, "warn partly, warn fence_home [home], warn fence_beside"},

		{"open door", "minecraft", func(f *Facts) { f.Servers[0].Whitelist = &no }, "warn asked, warn mc_everyone [whitelist]"},
		{"fake names", "minecraft", func(f *Facts) { f.Servers[0].Online = &no }, "bad asked, bad mc_offline"},
		{"no minecraft", "minecraft", func(f *Facts) { f.Servers[0].Minecraft = "" }, "ok nobody"},

		{"admin without a second step", "accounts", func(f *Facts) { f.Users[0].TwoFactor = false }, "warn asked, warn admin_no_2fa"},
		{"and the panel on the internet", "accounts", func(f *Facts) { f.Users[0].TwoFactor, f.PanelLocal, f.OnInternet = false, false, true }, "bad asked, bad admin_no_2fa"},
		{"unused", "accounts", func(f *Facts) {
			f.Users = append(f.Users, User{ID: 2, Created: now.AddDate(-1, 0, 0), Seen: now.AddDate(0, -4, 0)}, User{ID: 3, Created: now.AddDate(0, -2, 0)}, User{ID: 4, Created: now})
		}, "warn asked, warn account_unused, warn account_never"},

		{"used", "router", func(f *Facts) { f.Servers[0].AutoForward = true }, "warn used, warn router_server [forward]"},
		{"the join page", "router", func(f *Facts) { f.JoinPort, f.JoinForward = 8443, true }, "warn used, warn router_site [forward]"},
		{"would do it", "router", func(f *Facts) { f.Router.Answers = true }, "warn answers"},
		{"not looked", "router", func(f *Facts) { f.Router = Router{} }, "unknown not_looked"},

		{"waiting", "updates", func(f *Facts) {
			f.Machine.Security, f.Machine.Docker, f.PanelLatest = []string{"openssl"}, []string{"docker-ce"}, "3.1.0"
		}, "warn asked, warn machine_security, warn docker_waiting, warn panel_waiting"},
		{"a container cannot tell", "updates", func(f *Facts) { f.Machine = MachineUpdates{At: now, Unsupported: true} }, "unknown asked, unknown machine_unsupported, ok panel_fine"},
		{"failed", "updates", func(f *Facts) { f.Machine = MachineUpdates{At: now, Failed: true}; f.PanelLooked = false }, "unknown asked, unknown machine_failed, unknown panel_not_looked"},
	} {
		f := good()
		x.change(&f)
		if got := check(t, f, x.id).String(); got != x.want {
			t.Errorf("%s (%s):\n got %s\nwant %s", x.name, x.id, got, x.want)
		}
	}
}

func TestUnneededAccess(t *testing.T) {
	f := good()
	f.Users = append(f.Users, User{ID: 2, Name: "sam", Created: now.AddDate(0, -5, 0), Seen: now})
	f.Grants = []store.GrantRow{{UserID: 2, Permissions: []string{"instance.view", "power", "files.write", "console.read", "backups"}}}
	f.Uses = []store.PermissionUse{
		{UserID: 2, Permission: "power", LastDay: now.AddDate(0, 0, -3)},
		{UserID: 2, Permission: "backups", LastDay: now.AddDate(0, -4, 0)}, // long ago
		{UserID: 1, Permission: "files.write", LastDay: now},               // someone else
	}
	c := check(t, f, "accounts")
	if len(c.Items) != 1 || c.Items[0].Code != "access_unneeded" || !slices.Equal(c.Items[0].Values["permissions"].([]string), []string{"backups", "files.write"}) {
		t.Errorf("got %s %v", c, c.Items)
	}
	// Someone new, and a panel that has not recorded for long, get time.
	f.Users[1].Created = now.AddDate(0, 0, -10)
	if c := check(t, f, "accounts"); c.String() != "ok asked" {
		t.Errorf("new account: %s", c)
	}
	f = good()
	f.Users = append(f.Users, User{ID: 2, Created: now.AddDate(0, -5, 0), Seen: now})
	f.UseSince = now.AddDate(0, 0, -20)
	if c := check(t, f, "accounts"); c.String() != "unknown asked, unknown access_learning" || c.Items[0].Values["count"] != 11 {
		t.Errorf("still learning: %s %v", c, c.Items)
	}
}

func TestNetworkOf(t *testing.T) {
	a := netip.MustParseAddr
	links := map[netip.Addr]string{a("192.168.1.20"): "ens18", a("172.17.0.1"): "docker0", a("172.18.0.1"): "br-1234", a("100.100.1.2"): "tailscale0"}
	for want, addrs := range map[string][]string{
		NetAll: {"0.0.0.0"}, NetHome: {"192.168.1.20", "172.17.0.1"}, NetTailscale: {"100.100.1.2", "127.0.0.1"}, NetContainers: {"172.17.0.1", "172.18.0.1"},
	} {
		if got := networkOf(addrs, links); got != want {
			t.Errorf("%v: %s, want %s", addrs, got, want)
		}
	}
	for _, addrs := range [][]string{{"::"}, {"192.168.1.20", "100.100.1.2"}, {}} {
		if got := networkOf(addrs, links); got != NetAll {
			t.Errorf("%v: %s", addrs, got)
		}
	}
}
