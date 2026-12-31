// SPDX-License-Identifier: AGPL-3.0-or-later

package network

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/netinfo"
)

// Step results.
const (
	StepOK   = "ok"
	StepFail = "fail"
	// StepUnsure means it could not be checked; the next checks still run.
	StepUnsure = "unsure"
	// StepSkipped means it was not checked, because an earlier one failed
	// or it was not asked for.
	StepSkipped = "skipped"
)

// Things the page can offer to do about a failed step.
const (
	FixStart    = "start"
	FixFirewall = "firewall"
	FixForward  = "forward"
	FixDuckDNS  = "duckdns"
)

// Step is one check of the network doctor.
type Step struct {
	ID     string
	Title  string
	Status string
	// Detail says what was found, Fixes what to do about it.
	Detail  string
	Fixes   []string
	Command string // for the VM's terminal
	Action  string
}

const cgnatText = "You're behind CGNAT. Port forwarding can't work here. Use Tailscale, or ask your ISP for a public IP."

// target is a server being checked.
type target struct {
	in     store.Instance
	tpl    *templates.Template
	ports  []store.Port
	direct bool
	net    netinfo.Info
	// lookup allows asking a website for the public address.
	lookup bool
	// public is the home connection's address, once it is known.
	public netip.Addr
	// tunnel is nil when players come through the router.
	tunnel *Tunnel
}

func (t *target) probe(p store.Port) string {
	if tp := t.tpl.PortByName(p.Name); tp != nil {
		return tp.Probe
	}
	return ""
}

func (t *target) onDemand(p store.Port) bool {
	tp := t.tpl.PortByName(p.Name)
	return tp != nil && tp.OnDemand
}

func portText(p store.Port) string {
	return fmt.Sprintf("%d (%s)", p.Port, strings.ToUpper(p.Protocol))
}

func portsText(ps []store.Port) string {
	var out []string
	for _, p := range ps {
		out = append(out, portText(p))
	}
	if n := len(out); n > 1 {
		return "ports " + strings.Join(out[:n-1], ", ") + " and " + out[n-1]
	}
	return "port " + strings.Join(out, "")
}

// Check runs the network doctor for a server: every step in order, until
// one fails. outside allows sending the public address and port to a
// website that tries to connect.
func (s *Service) Check(ctx context.Context, id string, outside bool) ([]Step, error) {
	in, err := s.d.Instances.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	tpl, err := s.d.Instances.Template(in)
	if err != nil {
		return nil, err
	}
	t := &target{in: in, tpl: tpl, ports: publicPorts(in), direct: s.direct(in), net: s.d.Net(),
		lookup: outside || s.LookupEnabled(ctx)}
	if len(t.ports) == 0 {
		return nil, say.Errorf("%w: this server has no ports for players", ErrInvalid)
	}
	checks := []check{
		{"server", "The server is running and listening", s.checkServer},
	}
	if s.d.Closed() {
		return []Step{{ID: "gates", Title: "The gates are open", Status: StepFail,
			Detail: "The gates are closed: everything from the internet is shut off on purpose.", Fixes: []string{"An admin can open them again on the Safety check page."}}}, nil
	}
	if s.d.Tunnel != nil {
		if t.tunnel, err = s.d.Tunnel(ctx, id); err != nil {
			return nil, err
		}
	}
	if t.tunnel != nil {
		return s.runChecks(ctx, append(checks, s.tunnelChecks()...), t, true)
	}
	return s.runChecks(ctx, append(checks, s.pathChecks()...), t, outside)
}

type check struct {
	id, title string
	run       func(context.Context, *target) Step
}

// pathChecks follow the way from this machine to the internet.
func (s *Service) pathChecks() []check {
	return []check{
		{"home", "It answers at its home address", s.checkHome},
		{"firewall", "This machine's firewall lets players in", s.checkFirewall},
		{"provider", "Your internet connection has its own public address", s.checkProvider},
		{"name", "Your DuckDNS name points to your home", s.checkName},
		{"internet", "It can be reached from the internet", s.checkOutside},
	}
}

func (s *Service) runChecks(ctx context.Context, checks []check, t *target, outside bool) ([]Step, error) {
	var out []Step
	failed := false
	for _, c := range checks {
		if c.id == "name" && s.Duck(ctx).Name == "" {
			continue
		}
		st := Step{Status: StepSkipped}
		switch {
		case failed:
		case c.id == "internet" && !outside:
			st.Detail = "Not tested, because you did not allow the website to be asked."
		default:
			st = c.run(ctx, t)
		}
		st.ID, st.Title = c.id, c.title
		failed = failed || st.Status == StepFail
		out = append(out, st)
	}
	return out, ctx.Err()
}

func (s *Service) checkServer(ctx context.Context, t *target) Step {
	isRunning, ready := s.d.Instances.Running(t.in)
	if !isRunning && t.in.Asleep {
		return Step{Status: StepOK, Detail: "The server is asleep. The panel answers players and starts it when someone it knows joins."}
	}
	if !isRunning {
		return Step{Status: StepFail, Detail: "The server is not running.", Action: FixStart,
			Fixes: []string{"Start the server, wait until it is ready, then check again."}}
	}
	if !ready {
		return Step{Status: StepFail, Detail: "The server is still starting.", Fixes: []string{"Wait until it is ready, then check again."}}
	}
	open, err := s.d.Instances.Listeners(ctx, t.in.ID)
	if err != nil {
		return Step{Status: StepUnsure, Detail: "The server is running, but the panel could not see which ports it uses."}
	}
	for _, p := range t.ports {
		private, ok := open[fmt.Sprintf("%d/%s", p.Port, p.Protocol)]
		switch {
		case !ok && t.onDemand(p):
		case !ok:
			return Step{Status: StepFail, Detail: "The server is running but does not listen on port " + portText(p) + ".",
				Fixes: []string{"Look at the console for an error about the port.", "Restart the server: the panel then writes the right port into its settings again."}}
		case private:
			return Step{Status: StepFail, Detail: "The server listens on port " + portText(p) + ", but only for programs on this machine.",
				Fixes: []string{"In the server's own settings, empty the option for the address to listen on (often called \"server-ip\"), then restart it."}}
		}
	}
	if busy, err := s.d.Instances.OnHost(ctx, t.in); err == nil {
		for _, p := range t.ports {
			if !busy[fmt.Sprintf("%d/%s", p.Port, p.Protocol)] && !t.onDemand(p) {
				return Step{Status: StepFail, Detail: "The server listens on port " + portText(p) + ", but Docker does not pass it on to this machine.",
					Fixes: []string{"Restart the server. If that does not help, restart Docker or this machine."}}
			}
		}
	}
	listening := slices.DeleteFunc(slices.Clone(t.ports), t.onDemand)
	if len(listening) == 0 {
		return Step{Status: StepOK, Detail: "The server is running. It opens its port when someone joins."}
	}
	return Step{Status: StepOK, Detail: "It listens on " + portsText(listening) + "."}
}

func (s *Service) checkHome(ctx context.Context, t *target) Step {
	if !t.net.LAN.IsValid() {
		return Step{Status: StepUnsure, Detail: "The panel could not find this machine's address in your home network."}
	}
	var untested []store.Port
	for _, p := range t.ports {
		addr := netip.AddrPortFrom(t.net.LAN, uint16(p.Port)).String() //nolint:gosec // a valid port
		switch p.Protocol {
		case "tcp":
			c, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp", addr)
			if err != nil {
				return Step{Status: StepFail, Detail: fmt.Sprintf("Nothing answers at %s.", addr),
					Fixes: []string{"Restart the server. If that does not help, restart Docker or this machine."}}
			}
			_ = c.Close()
		default:
			untested = append(untested, p)
		}
	}
	if len(untested) == len(t.ports) {
		return Step{Status: StepUnsure, Detail: "This game does not answer test messages. Try to join at " + t.net.LAN.String() + " from a device at home."}
	}
	return Step{Status: StepOK, Detail: "It answers at " + t.net.LAN.String() + "."}
}

func (s *Service) checkFirewall(ctx context.Context, t *target) Step {
	unsure := Step{Status: StepUnsure}
	for _, p := range t.ports {
		res, err := s.d.Firewall.Firewall(ctx, helper.FirewallRequest{Action: helper.FirewallCheck, Protocol: p.Protocol, Port: p.Port, Direct: t.direct})
		switch {
		case errors.Is(err, helper.ErrContainer):
			st := Step{Status: StepUnsure, Detail: "Hearthkeep runs in a container here, so it cannot look at this machine's firewall."}
			if t.direct {
				// Ports that Docker opens itself get past ufw.
				st.Fixes = []string{"If friends cannot connect and this machine uses ufw, this command opens the port:"}
				st.Command = fmt.Sprintf("sudo ufw allow %d/%s", p.Port, p.Protocol)
			}
			return st
		case errors.Is(err, helper.ErrUnavailable):
			return Step{Status: StepUnsure, Detail: "The panel could not look at the firewall, because its helper service is not running."}
		case err != nil:
			return Step{Status: StepUnsure, Detail: "The panel could not look at the firewall: " + err.Error() + "."}
		case res.State == helper.PortBlocked && res.CanOpen:
			return Step{Status: StepFail, Detail: fmt.Sprintf("The firewall on this machine (%s) blocks port %s.", res.Firewall, portText(p)),
				Action: FixFirewall, Fixes: []string{"An admin can open the server's ports with one click."}}
		case res.State == helper.PortBlocked:
			return Step{Status: StepFail, Detail: fmt.Sprintf("The firewall on this machine (%s) blocks port %s. Its rules were written by hand, so the panel does not change them.", res.Firewall, portText(p)),
				Fixes: []string{"Run this command on this machine as root. To keep it after a restart, add the rule to the firewall's own file too."}, Command: res.Command}
		case res.State == helper.PortUnknown && unsure.Detail == "":
			unsure.Detail = fmt.Sprintf("This machine has special firewall rules (%s), and the panel cannot tell whether they let players in on port %s.", res.Firewall, portText(p))
			unsure.Command = res.Command
			if res.Command != "" {
				unsure.Fixes = []string{"If friends cannot connect, this command opens the port:"}
			}
		}
	}
	if unsure.Detail != "" {
		return unsure
	}
	return Step{Status: StepOK, Detail: "Nothing on this machine blocks " + portsText(t.ports) + "."}
}

func (s *Service) checkProvider(ctx context.Context, t *target) Step {
	if !t.lookup {
		return Step{Status: StepUnsure, Detail: "Looking up your public address is turned off in the network settings."}
	}
	public, err := s.PublicIP(ctx, 30*time.Second)
	if err != nil {
		return Step{Status: StepUnsure, Detail: "Your public address could not be looked up. Is this machine connected to the internet?"}
	}
	t.public = public
	var wan netip.Addr
	router, err := s.d.FindRouter(ctx, t.net)
	if err == nil {
		wan, err = router.ExternalIP(ctx)
	}
	switch {
	case err != nil || !wan.IsValid() || wan.IsUnspecified():
		return Step{Status: StepUnsure, Detail: "Your router does not tell the panel its internet address, so compare it yourself: on the router's page, the address called \"WAN\" or \"Internet\" should be " + public.String() + ".",
			Fixes: []string{"If it shows something else: " + cgnatText}}
	case wan == public:
		return Step{Status: StepOK, Detail: "Your router has the public address " + public.String() + " to itself."}
	case netinfo.Shared(wan):
		return Step{Status: StepFail, Detail: cgnatText + fmt.Sprintf(" (Your router's address is %s, the internet sees %s.)", wan, public)}
	case !netinfo.Public(wan):
		return Step{Status: StepFail, Detail: cgnatText + fmt.Sprintf(" (Your router's address is %s, the internet sees %s.)", wan, public),
			Fixes: []string{"If you have two routers at home, for example your provider's box and your own behind it, that can be the reason instead. Then forward the port on both, or switch the first one to \"bridge\" mode."}}
	}
	return Step{Status: StepFail, Detail: cgnatText + fmt.Sprintf(" (Your router's address is %s, the internet sees %s.)", wan, public),
		Fixes: []string{"If this machine uses a VPN, that can be the reason instead. Turn it off and check again."}}
}

func (s *Service) checkName(ctx context.Context, t *target) Step {
	d := s.Duck(ctx)
	name := d.Name + ".duckdns.org"
	if d.State.Error != "" {
		return Step{Status: StepFail, Detail: "The last DuckDNS update failed: " + d.State.Error + ".", Action: FixDuckDNS, Fixes: []string{"Check the name and token in the network settings."}}
	}
	if !t.public.IsValid() {
		return Step{Status: StepUnsure, Detail: "Your public address is not known, so the name could not be compared with it."}
	}
	ips, err := s.d.Resolve(ctx, name)
	if err != nil {
		return Step{Status: StepUnsure, Detail: name + " could not be looked up."}
	}
	for i := range ips {
		ips[i] = ips[i].Unmap()
	}
	if !slices.Contains(ips, t.public) {
		return Step{Status: StepFail, Detail: fmt.Sprintf("%s does not point to your address %s.", name, t.public), Action: FixDuckDNS,
			Fixes: []string{"Update it now, wait a few minutes, then check again."}}
	}
	return Step{Status: StepOK, Detail: name + " points to " + t.public.String() + "."}
}

func (s *Service) checkOutside(ctx context.Context, t *target) Step {
	if !t.public.IsValid() {
		return Step{Status: StepUnsure, Detail: "Your public address is not known, so nobody could be asked to try it."}
	}
	var tested, untested []store.Port
	game := OutsideSite(t.tpl, t.ports) == "mcstatus.io"
	for _, p := range t.ports {
		if game && t.probe(p) == "" {
			untested = append(untested, p)
			continue
		}
		ok, err := s.d.Outside.Reachable(ctx, t.public, p.Port, p.Protocol, t.probe(p))
		switch {
		case errors.Is(err, errNoTest):
			untested = append(untested, p)
		case err != nil:
			s.d.Log.Warn("outside check", "err", err)
			return Step{Status: StepUnsure, Detail: "The website that tests the connection did not give an answer. Try again later, or ask a friend to join."}
		case !ok:
			st := Step{Status: StepFail, Detail: fmt.Sprintf("Port %s could not be reached from the internet.", portText(p)), Fixes: s.forwardFixes(t)}
			if !t.in.AutoForward {
				st.Action = FixForward
			}
			return st
		default:
			tested = append(tested, p)
		}
	}
	if len(tested) == 0 {
		return Step{Status: StepUnsure, Detail: "This game's " + portsText(untested) + " cannot be tested automatically: no website knows how to ask it for an answer. Ask a friend to join."}
	}
	d := "Port " + portText(tested[0]) + " answers from the internet."
	if len(tested) > 1 {
		d = "The " + portsText(tested) + " answer from the internet."
	}
	if len(untested) > 0 {
		d += " Not testable automatically: " + portsText(untested) + ". Make sure your router forwards it too."
	}
	return Step{Status: StepOK, Detail: d}
}

func (s *Service) forwardFixes(t *target) []string {
	lan := "this machine"
	if t.net.LAN.IsValid() {
		lan = t.net.LAN.String()
	}
	out := []string{"On your router, forward " + portsText(t.ports) + " to " + lan + ", with the same number on both sides."}
	if t.in.AutoForward {
		if f := s.ForwardStatus(t.in.ID); f.State == ForwardFailed {
			out = append([]string{f.Message}, out...)
		} else {
			out = []string{"Your router said it opened the port. Restart the router and check again."}
		}
	} else {
		out = append(out, "Or let the panel ask your router to do it.")
	}
	return append(out,
		"If the rule is already there, make sure it points to "+lan+" and not to an old address or another device.",
		"If you use Proxmox, its own firewall may block the port: look under the VM's Firewall page.",
		"Some providers block ports. Ask yours if nothing else helps.")
}

func hostPort(ip netip.Addr, port int) string {
	return net.JoinHostPort(ip.String(), strconv.Itoa(port))
}
