// SPDX-License-Identifier: AGPL-3.0-or-later

package helper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Firewall actions.
const (
	FirewallCheck = "check"
	FirewallOpen  = "open"
	FirewallClose = "close"
)

// Firewall states.
const (
	PortOpen    = "open"
	PortBlocked = "blocked"
	// PortUnknown means the rules are too special to be sure.
	PortUnknown = "unknown"
)

// ufwComment marks the rules the panel added; only those are removed.
const ufwComment = "Hearthkeep"

// FirewallRequest asks about one game port, or to open or close it.
type FirewallRequest struct {
	Action   string `json:"action"`
	Protocol string `json:"protocol"`
	Port     int    `json:"port"`
	// Direct is set for games that use the host's network. Docker forwards
	// the ports of the others, which other rules decide about.
	Direct bool `json:"direct"`
}

// FirewallResult is what the firewall does with the port.
type FirewallResult struct {
	// Firewall is ufw, nftables, iptables or empty when there is none.
	Firewall string `json:"firewall"`
	State    string `json:"state"`
	// CanOpen means FirewallOpen would work.
	CanOpen bool `json:"canOpen"`
	// Command opens the port by hand, when the panel does not do it.
	Command string `json:"command,omitempty"`
	Error   string `json:"error,omitempty"`
}

// checkFirewallRequest refuses everything but a game's port. own are the
// panel's ports: those are never opened this way.
func checkFirewallRequest(r FirewallRequest, own []int) error {
	switch {
	case !slices.Contains([]string{FirewallCheck, FirewallOpen, FirewallClose}, r.Action):
		return userErrorf("unknown firewall action")
	case r.Protocol != "tcp" && r.Protocol != "udp":
		return userErrorf("the protocol must be tcp or udp")
	case r.Port < 1024 || r.Port > 65535:
		return userErrorf("only ports from 1024 to 65535 can be opened")
	case r.Protocol == "tcp" && slices.Contains(own, r.Port):
		return userErrorf("port %d belongs to the panel itself and is never opened this way", r.Port)
	}
	return nil
}

func (h *Helper) firewallRequestPath() string { return filepath.Join(h.Dir, "firewall-request.json") }
func (h *Helper) firewallResultPath() string  { return filepath.Join(h.Dir, "firewall-result.json") }

// Firewall hands a request to hearthkeep-firewall.service, which has the
// network rights this service lacks, and returns its answer.
func (h *Helper) Firewall(ctx context.Context, r FirewallRequest) (FirewallResult, error) {
	var res FirewallResult
	if err := checkFirewallRequest(r, h.OwnPorts); err != nil {
		return res, err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return res, err
	}
	_ = os.Remove(h.firewallResultPath())
	if err := writeSynced(h.firewallRequestPath(), b); err != nil {
		return res, err
	}
	defer func() { _ = os.Remove(h.firewallRequestPath()) }()
	if err := h.Sys.RunFirewall(ctx); err != nil {
		return res, err
	}
	b, err = os.ReadFile(h.firewallResultPath())
	if err != nil {
		return res, err
	}
	if err := json.Unmarshal(b, &res); err != nil {
		return res, err
	}
	if res.Error != "" {
		return res, userErrorf("%s", res.Error)
	}
	if r.Action != FirewallCheck {
		h.Log.Info("firewall changed", "action", r.Action, "port", r.Port, "protocol", r.Protocol)
	}
	return res, nil
}

// ApplyFirewall carries out the waiting request; it is what
// hearthkeep-firewall.service runs.
func (h *Helper) ApplyFirewall(ctx context.Context) error {
	b, err := os.ReadFile(h.firewallRequestPath())
	if err != nil {
		return err
	}
	var r FirewallRequest
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	if err := checkFirewallRequest(r, h.OwnPorts); err != nil {
		return err
	}
	res, err := firewall(ctx, h.Sys.Command, r)
	if err != nil {
		h.Log.Error("firewall", "err", err)
		res.Error = "the firewall could not be read or changed: see journalctl -u hearthkeep-firewall"
		var ue userError
		if errors.As(err, &ue) {
			res.Error = ue.msg
		}
	}
	b, err = json.Marshal(res)
	if err != nil {
		return err
	}
	return writeSynced(h.firewallResultPath(), b)
}

// command runs a fixed program and returns its output.
type command func(ctx context.Context, name string, args ...string) (string, error)

func firewall(ctx context.Context, sh command, r FirewallRequest) (FirewallResult, error) {
	status, err := sh(ctx, "ufw", "status", "verbose")
	if err != nil && !errors.Is(err, exec.ErrNotFound) {
		return FirewallResult{}, fmt.Errorf("ufw is installed but does not work: %w", err)
	}
	ufw := err == nil && strings.Contains(status, "Status: active")
	if !ufw {
		if r.Action != FirewallCheck {
			return FirewallResult{}, userErrorf("this machine does not use ufw, so its firewall has to be changed by hand")
		}
		return nftables(ctx, sh, r), nil
	}
	if !r.Direct {
		// Docker's own rules come before ufw's.
		return FirewallResult{Firewall: "ufw", State: PortOpen}, nil
	}
	port, n := strconv.Itoa(r.Port), 0
	switch r.Action {
	case FirewallOpen:
		if ufwState(status, r) == PortOpen {
			break
		}
		// In front of the others, or an earlier "deny" would win.
		args := []string{"allow", "in", "proto", r.Protocol, "to", "any", "port", port, "comment", ufwComment}
		if strings.Contains(status, "\n--") {
			args = append([]string{"prepend"}, args...)
		}
		if _, err := sh(ctx, "ufw", args...); err != nil {
			return FirewallResult{}, err
		}
		n++
	case FirewallClose:
		if !ufwOurs(status, r) {
			break // nothing of ours to remove
		}
		if _, err := sh(ctx, "ufw", "delete", "allow", "in", "proto", r.Protocol, "to", "any", "port", port); err != nil {
			return FirewallResult{}, err
		}
		n++
	}
	if n > 0 {
		if status, err = sh(ctx, "ufw", "status", "verbose"); err != nil {
			return FirewallResult{}, err
		}
	}
	res := FirewallResult{Firewall: "ufw", State: ufwState(status, r)}
	res.CanOpen = res.State != PortOpen
	if r.Action == FirewallOpen && res.State != PortOpen {
		return res, userErrorf("ufw accepted the rule but still blocks port %d", r.Port)
	}
	return res, nil
}

// ---- ufw ----

var (
	columns  = regexp.MustCompile(`\s{2,}`)
	ufwPorts = regexp.MustCompile(`^[0-9:,]+(/(tcp|udp))?$`)
)

type ufwRule struct {
	ports, proto, action, from, comment string
}

// ufwRules reads the rules from "ufw status verbose", in order.
func ufwRules(status string) []ufwRule {
	_, body, ok := strings.Cut(status, "\n--")
	if !ok {
		return nil
	}
	var out []ufwRule
	for _, line := range strings.Split(body, "\n")[1:] {
		line, comment, _ := strings.Cut(line, "#")
		f := columns.Split(strings.TrimSpace(line), -1)
		if len(f) < 3 || strings.Contains(f[0], "(v6)") || strings.HasSuffix(f[1], "OUT") || strings.HasSuffix(f[1], "FWD") {
			continue
		}
		to, iface, limited := strings.Cut(f[0], " on ")
		if limited && (iface == "lo" || strings.HasPrefix(iface, "tailscale") || strings.HasPrefix(iface, "wg") || strings.HasPrefix(iface, "zt")) {
			continue // not where players come from
		}
		to, _, _ = strings.Cut(to, " (") // "22/tcp (OpenSSH)"
		action, _, _ := strings.Cut(f[1], " ")
		r := ufwRule{ports: to, action: action, from: f[2], comment: strings.TrimSpace(comment)}
		if p, proto, ok := strings.Cut(to, "/"); ok {
			r.ports, r.proto = p, proto
		}
		if to != "Anywhere" && !ufwPorts.MatchString(to) {
			continue // for another address
		}
		out = append(out, r)
	}
	return out
}

func (u ufwRule) matches(r FirewallRequest) bool {
	if u.proto != "" && u.proto != r.Protocol {
		return false
	}
	if u.ports == "Anywhere" {
		return true
	}
	for p := range strings.SplitSeq(u.ports, ",") {
		lo, hi, isRange := strings.Cut(p, ":")
		if !isRange {
			hi = lo
		}
		a, err1 := strconv.Atoi(lo)
		b, err2 := strconv.Atoi(hi)
		if err1 == nil && err2 == nil && a <= r.Port && r.Port <= b {
			return true
		}
	}
	return false
}

func ufwState(status string, r FirewallRequest) string {
	for _, u := range ufwRules(status) {
		if u.from != "Anywhere" || !u.matches(r) {
			continue
		}
		if u.action == "ALLOW" || u.action == "LIMIT" {
			return PortOpen
		}
		return PortBlocked
	}
	if strings.Contains(status, "Default: allow (incoming)") {
		return PortOpen
	}
	return PortBlocked
}

// ufwOurs reports whether the panel added the rule for exactly this port.
func ufwOurs(status string, r FirewallRequest) bool {
	return slices.ContainsFunc(ufwRules(status), func(u ufwRule) bool {
		return u.comment == ufwComment && u.ports == strconv.Itoa(r.Port) && u.proto == r.Protocol && u.action == "ALLOW"
	})
}

// ---- nftables (which also shows what the iptables command added) ----

func nftables(ctx context.Context, sh command, r FirewallRequest) FirewallResult {
	out, err := sh(ctx, "nft", "-j", "list", "ruleset")
	if err != nil && !errors.Is(err, exec.ErrNotFound) {
		return FirewallResult{Firewall: "nftables", State: PortUnknown}
	}
	if err != nil {
		// No nftables: look for the older kind.
		if s, err := sh(ctx, "iptables", "-S", "INPUT"); err != nil || strings.TrimSpace(s) == "-P INPUT ACCEPT" || !r.Direct {
			return FirewallResult{State: PortOpen}
		}
		return FirewallResult{Firewall: "iptables", State: PortUnknown, Command: iptablesCommand(r)}
	}
	rs, err := parseNft([]byte(out))
	if err != nil {
		return FirewallResult{Firewall: "nftables", State: PortUnknown}
	}
	return rs.check(r)
}

func iptablesCommand(r FirewallRequest) string {
	return fmt.Sprintf("iptables -I INPUT -p %s --dport %d -j ACCEPT", r.Protocol, r.Port)
}
