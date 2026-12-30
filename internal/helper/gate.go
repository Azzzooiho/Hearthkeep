// SPDX-License-Identifier: AGPL-3.0-or-later

package helper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The gate is Hearthkeep's own block of firewall rules: one nftables table
// that nothing else writes to. Rules of Docker, ufw and the owner are never
// changed. A packet has to pass every table, so this one can only close.

// Gate actions.
const (
	GateRead = "read"
	GateSet  = "set"
)

const (
	gateTable = "hearthkeep"
	// GameBridge starts the name of every game server's network interface.
	GameBridge = "hkg-"
	// TrialSeconds is how long closing the panel to strangers lasts when it
	// is not confirmed. Linux itself ends it, so it also ends when the panel
	// or this helper has stopped.
	TrialSeconds = 60
	maxBridges   = 512
)

// GateRequest asks for the rules, or sets all of them at once.
type GateRequest struct {
	Action string `json:"action"`
	GateRules
	// Trial closes the panel for TrialSeconds only, and saves nothing.
	Trial bool `json:"trial,omitempty"`
}

// GateRules is what the gate does. The zero value is no rules at all.
type GateRules struct {
	// Fence keeps game servers away from this machine and the home network.
	Fence bool `json:"fence"`
	// Bridges are game networks from before 3.0, which have Docker's names.
	Bridges []string `json:"bridges,omitempty"`
	// Exempt are game networks that may reach the home.
	Exempt []string `json:"exempt,omitempty"`
	// PanelLocal keeps the panel's ports for the home and Tailscale.
	PanelLocal bool `json:"panelLocal"`
}

// GateState is what is in force now.
type GateState struct {
	GateRules
	// Active is false when rules are wanted but not loaded, such as after
	// another program emptied the firewall.
	Active bool   `json:"active"`
	Trial  bool   `json:"trial,omitempty"`
	Error  string `json:"error,omitempty"`
}

var gateIface = regexp.MustCompile(`^(br-[0-9a-f]{12}|` + GameBridge + `[0-9a-z]{1,11})$`)

func checkGateRequest(r GateRequest) error {
	if r.Action != GateRead && r.Action != GateSet {
		return userErrorf("unknown gate action")
	}
	if len(r.Bridges)+len(r.Exempt) > maxBridges {
		return userErrorf("too many networks")
	}
	for _, n := range slices.Concat(r.Bridges, r.Exempt) {
		if !gateIface.MatchString(n) {
			return userErrorf("%q is not a game server's network", n)
		}
	}
	if r.Trial && !r.PanelLocal {
		return userErrorf("there is nothing to try")
	}
	return nil
}

func (h *Helper) gatePath() string        { return filepath.Join(h.Dir, "gate.json") }
func (h *Helper) gateRequestPath() string { return filepath.Join(h.Dir, "gate-request.json") }
func (h *Helper) gateResultPath() string  { return filepath.Join(h.Dir, "gate-result.json") }
func (h *Helper) gateScriptPath() string  { return filepath.Join(h.Dir, "gate.nft") }

// Gate hands a request to hearthkeep-gate.service, which has the network
// rights this service lacks, and returns its answer.
func (h *Helper) Gate(ctx context.Context, r GateRequest) (GateState, error) {
	var res GateState
	if err := checkGateRequest(r); err != nil {
		return res, err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return res, err
	}
	_ = os.Remove(h.gateResultPath())
	if err := writeSynced(h.gateRequestPath(), b); err != nil {
		return res, err
	}
	defer func() { _ = os.Remove(h.gateRequestPath()) }()
	if err := h.Sys.RunGate(ctx); err != nil {
		return res, err
	}
	if b, err = os.ReadFile(h.gateResultPath()); err != nil {
		return res, err
	}
	if err := json.Unmarshal(b, &res); err != nil {
		return res, err
	}
	if res.Error != "" {
		return res, userErrorf("%s", res.Error)
	}
	if r.Action == GateSet {
		h.Log.Info("gate changed", "fence", r.Fence, "exempt", len(r.Exempt), "panel_local", r.PanelLocal, "trial", r.Trial)
	}
	return res, nil
}

// ApplyGate carries out the waiting request, or without one puts the saved
// rules back, which is what happens when the machine starts. It is what
// hearthkeep-gate.service runs.
func (h *Helper) ApplyGate(ctx context.Context, n Neighbourhood) error {
	b, err := os.ReadFile(h.gateRequestPath())
	if errors.Is(err, os.ErrNotExist) {
		saved, err := h.savedGate()
		if err != nil {
			return err
		}
		if len(n.Routers) == 0 {
			n = saved.Home // too early: the network is not up yet
		}
		return h.loadGate(ctx, saved.GateRules, false, n)
	}
	if err != nil {
		return err
	}
	var r GateRequest
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	if err := checkGateRequest(r); err != nil {
		return err
	}
	res, err := h.gate(ctx, r, n)
	if err != nil {
		h.Log.Error("gate", "err", err)
		res.Error = "the firewall could not be read or changed: see journalctl -u hearthkeep-gate"
		var ue userError
		if errors.As(err, &ue) {
			res.Error = ue.msg
		}
	}
	if b, err = json.Marshal(res); err != nil {
		return err
	}
	return writeSynced(h.gateResultPath(), b)
}

func (h *Helper) gate(ctx context.Context, r GateRequest, n Neighbourhood) (GateState, error) {
	saved, err := h.savedGate()
	if err != nil {
		return GateState{}, err
	}
	if r.Action == GateSet {
		if saved.PanelLocal {
			r.Trial = false // it is closed for good already
		}
		if err := h.loadGate(ctx, r.GateRules, r.Trial, n); err != nil {
			return GateState{}, err
		}
		if r.Trial {
			// A restart or the end of the trial brings back what was there.
			r.PanelLocal = saved.PanelLocal
		}
		saved = gateFile{r.GateRules, n}
		b, err := json.Marshal(saved)
		if err != nil {
			return GateState{}, err
		}
		if err := writeSynced(h.gatePath(), b); err != nil {
			return GateState{}, err
		}
	}
	loaded, err := gateLoaded(ctx, h.Sys.Command)
	if err != nil {
		return GateState{}, err
	}
	return GateState{GateRules: saved.GateRules, Trial: r.Trial, Active: loaded || !saved.any()}, nil
}

func (g GateRules) any() bool { return g.Fence || g.PanelLocal }

// gateFile is what a restart brings back.
type gateFile struct {
	GateRules
	// Home is what the network looked like, for a start before it is up.
	Home Neighbourhood `json:"home"`
}

func (h *Helper) savedGate() (gateFile, error) {
	var g gateFile
	b, err := os.ReadFile(h.gatePath())
	if errors.Is(err, os.ErrNotExist) {
		return g, nil
	}
	if err != nil {
		return g, err
	}
	return g, json.Unmarshal(b, &g)
}

func gateLoaded(ctx context.Context, sh command) (bool, error) {
	out, err := sh(ctx, "nft", "-j", "list", "tables")
	if errors.Is(err, exec.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var doc struct {
		Items []struct {
			Table *struct{ Family, Name string } `json:"table"`
		} `json:"nftables"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		return false, err
	}
	for _, it := range doc.Items {
		if it.Table != nil && it.Table.Family == "inet" && it.Table.Name == gateTable {
			return true, nil
		}
	}
	return false, nil
}

// loadGate replaces the whole table in one step: there is no moment with
// half of the rules, and a mistake changes nothing.
func (h *Helper) loadGate(ctx context.Context, g GateRules, trial bool, n Neighbourhood) error {
	if err := writeSynced(h.gateScriptPath(), []byte(gateScript(g, trial, h.OwnPorts, n))); err != nil {
		return err
	}
	_, err := h.Sys.Command(ctx, "nft", "-f", h.gateScriptPath())
	if errors.Is(err, exec.ErrNotFound) {
		if !g.any() {
			return nil
		}
		return userErrorf("this machine has no nftables. Install it with: sudo apt install nftables")
	}
	return err
}

// OpenGate removes every rule, now and after a restart. It is the way back
// for someone who locked themselves out: "sudo hearthkeep open-panel".
func (h *Helper) OpenGate(ctx context.Context) error {
	if err := h.loadGate(ctx, GateRules{}, false, Neighbourhood{}); err != nil {
		return err
	}
	err := os.Remove(h.gatePath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Neighbourhood is what the machine's network settings say about the home.
type Neighbourhood struct {
	// Prefixes are the networks this machine is part of.
	Prefixes []netip.Prefix `json:"prefixes"`
	// Routers are the way out. A router that hides where a visitor comes
	// from puts its own address there instead.
	Routers []netip.Addr `json:"routers"`
}

// Addresses that never belong to someone on the internet: private ones,
// Tailscale (100.64.0.0/10) and this machine's direct neighbours.
var (
	homeV4 = []string{"10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.168.0.0/16"}
	homeV6 = []string{"::1/128", "fc00::/7", "fe80::/10"}
	// Addresses for groups of devices, which reach the whole home at once.
	groupV4 = []string{"224.0.0.0/4", "255.255.255.255/32"}
	groupV6 = []string{"ff00::/8"}
)

func gateScript(g GateRules, trial bool, own []int, n Neighbourhood) string {
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	// Naming the table first makes deleting it work when it is not there.
	p("table inet %s", gateTable)
	p("delete table inet %s", gateTable)
	if !g.any() {
		return b.String()
	}
	v4, v6 := slices.Clone(homeV4), slices.Clone(homeV6)
	for _, x := range n.Prefixes {
		if x = x.Masked(); x.Bits() == 0 {
			continue
		} else if x.Addr().Is4() {
			v4 = append(v4, x.String())
		} else {
			v6 = append(v6, x.String())
		}
	}
	set := func(name, typ, flags string, items []string) {
		p("  set %s {\n    type %s", name, typ)
		if flags != "" {
			p("    flags %s", flags)
		}
		if strings.Contains(flags, "interval") {
			p("    auto-merge")
		}
		if len(items) > 0 {
			p("    elements = { %s }", strings.Join(items, ", "))
		}
		p("  }")
	}
	p("table inet %s {", gateTable)
	set("home4", "ipv4_addr", "interval", v4)
	set("home6", "ipv6_addr", "interval", v6)

	if g.Fence {
		set("group4", "ipv4_addr", "interval", groupV4)
		set("group6", "ipv6_addr", "interval", groupV6)
		games := func(chain string) {
			for _, i := range g.Exempt {
				p("    iifname %q return", i)
			}
			p("    iifname %q jump %s", GameBridge+"*", chain)
			for _, i := range g.Bridges {
				p("    iifname %q jump %s", i, chain)
			}
		}
		p("  chain fence_out {")
		p("    ct state established,related return")
		// Names have to be looked up, often at the router.
		p("    meta l4proto { tcp, udp } th dport 53 return")
		p("    ip daddr @home4 counter drop")
		p("    ip daddr @group4 counter drop")
		p("    ip6 daddr @home6 counter drop")
		p("    ip6 daddr @group6 counter drop")
		p("  }")
		p("  chain fence_here {")
		p("    ct state established,related return")
		p("    icmpv6 type { nd-router-solicit, nd-neighbor-solicit, nd-neighbor-advert } return")
		p("    counter drop")
		p("  }")
		p("  chain forward {\n    type filter hook forward priority filter - 10; policy accept;")
		games("fence_out")
		p("  }")
		p("  chain input {\n    type filter hook input priority filter - 10; policy accept;")
		games("fence_here")
		p("  }")
	}

	if g.PanelLocal && len(own) > 0 {
		ports := slices.Clone(own)
		slices.Sort(ports)
		var items []string
		for _, port := range slices.Compact(ports) {
			s := strconv.Itoa(port)
			if trial {
				s += fmt.Sprintf(" timeout %ds", TrialSeconds)
			}
			items = append(items, s)
		}
		flags := ""
		if trial {
			flags = "timeout"
		}
		set("panel", "inet_service", flags, items)
		p("  chain strangers {")
		p("    iifname \"lo\" return")
		for _, r := range n.Routers {
			fam := "ip6"
			if r.Is4() {
				fam = "ip"
			}
			p("    %s saddr %s counter drop", fam, r.WithZone(""))
		}
		p("    ip saddr @home4 return")
		p("    ip6 saddr @home6 return")
		p("    counter drop")
		p("  }")
		p("  chain panel_input {\n    type filter hook input priority filter - 5; policy accept;")
		p("    tcp dport @panel jump strangers")
		p("  }")
	}
	p("}")
	return b.String()
}
