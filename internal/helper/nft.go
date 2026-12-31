// SPDX-License-Identifier: AGPL-3.0-or-later

package helper

import (
	"encoding/json"
	"fmt"
	"strings"
)

// This file works out what an nftables ruleset does with a new connection
// from somewhere on the internet to one port. It understands the common
// rules and says "unknown" when one it does not understand could matter.

type nftChain struct {
	Family string `json:"family"`
	Table  string `json:"table"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Hook   string `json:"hook"`
	Policy string `json:"policy"`
}

type nftRule struct {
	Family string                       `json:"family"`
	Table  string                       `json:"table"`
	Chain  string                       `json:"chain"`
	Expr   []map[string]json.RawMessage `json:"expr"`
}

type nftRuleset struct {
	chains []nftChain
	rules  map[string][]nftRule // by family, table and chain
}

func nftKey(family, table, chain string) string { return family + " " + table + " " + chain }

func parseNft(b []byte) (nftRuleset, error) {
	var doc struct {
		Items []struct {
			Chain *nftChain `json:"chain"`
			Rule  *nftRule  `json:"rule"`
		} `json:"nftables"`
	}
	rs := nftRuleset{rules: map[string][]nftRule{}}
	if err := json.Unmarshal(b, &doc); err != nil {
		return rs, err
	}
	for _, it := range doc.Items {
		if it.Chain != nil {
			rs.chains = append(rs.chains, *it.Chain)
		}
		if r := it.Rule; r != nil {
			k := nftKey(r.Family, r.Table, r.Chain)
			rs.rules[k] = append(rs.rules[k], *r)
		}
	}
	return rs, nil
}

// verdict is what a chain does with the connection.
type verdict int

const (
	next verdict = iota // nothing: the chain ends or returns
	accept
	drop
	unsure
)

func (rs nftRuleset) check(r FirewallRequest) FirewallResult {
	hook := "forward"
	if r.Direct {
		hook = "input"
	}
	res := FirewallResult{State: PortOpen}
	for _, c := range rs.chains {
		if c.Hook != hook || c.Type != "filter" || (c.Family != "ip" && c.Family != "inet") {
			continue
		}
		if c.Family == "inet" && c.Table == gateTable {
			continue // Hearthkeep's own rules: they keep no player out of a game
		}
		if hook == "forward" && (c.Table == "filter" && c.Family == "ip" || strings.HasPrefix(c.Table, "docker")) {
			continue // Docker manages these and lets its ports through
		}
		v := rs.walk(c.Family, c.Table, c.Name, r, 0)
		if v == next && c.Policy == "drop" {
			v = drop
		}
		if v != drop && v != unsure {
			continue
		}
		name := "nftables"
		cmd := fmt.Sprintf("nft insert rule %s %s %s %s dport %d accept", c.Family, c.Table, c.Name, r.Protocol, r.Port)
		if c.Family == "ip" && c.Table == "filter" && c.Name == "INPUT" {
			name, cmd = "iptables", iptablesCommand(r)
		}
		if v == drop {
			return FirewallResult{Firewall: name, State: PortBlocked, Command: cmd}
		}
		res = FirewallResult{Firewall: name, State: PortUnknown, Command: cmd}
	}
	return res
}

func (rs nftRuleset) walk(family, table, chain string, r FirewallRequest, depth int) verdict {
	if depth > 16 {
		return unsure
	}
	var doubts []verdict
	for _, rule := range rs.rules[nftKey(family, table, chain)] {
		m := yes
		v := next
		returns, tracked, ports := false, false, false
		for _, e := range rule.Expr {
			for k, raw := range e {
				switch k {
				case "match":
					m = min(m, matchExpr(raw, r))
					ports = ports || strings.Contains(string(raw), `"dport"`)
				case "xt":
					var x struct{ Name string }
					_ = json.Unmarshal(raw, &x)
					if x.Name == "conntrack" || x.Name == "state" {
						tracked = true
					} else {
						m = min(m, maybe)
					}
				case "accept":
					v = accept
				case "drop", "reject":
					v = drop
				case "return":
					returns = true
				case "jump", "goto":
					var t struct {
						Target string `json:"target"`
					}
					_ = json.Unmarshal(raw, &t)
					if m != no {
						v = rs.walk(family, table, t.Target, r, depth+1)
						returns = returns || k == "goto" && v == next
					}
				case "vmap":
					v2, ok := vmapVerdict(raw)
					if !ok {
						return unsure
					}
					v = v2
				case "counter", "log", "comment", "mangle", "notrack", "ct helper":
				case "limit":
					m = min(m, maybe) // slows connections down, or lets only some in
				default:
					m = min(m, maybe) // an iptables extension or something newer
				}
			}
		}
		// nft does not show which connection states an iptables rule is
		// about. One without a port is nearly always about answers to
		// existing connections, one with a port about new ones.
		if m == no || tracked && !ports {
			continue
		}
		if returns && m == yes {
			break
		}
		if v == next && !returns {
			continue
		}
		if m == yes && v != unsure {
			for _, d := range doubts {
				if d != v {
					return unsure // an earlier rule may have decided otherwise
				}
			}
			return v
		}
		doubts = append(doubts, v)
	}
	if len(doubts) > 0 {
		return unsure
	}
	return next
}

// answer is whether a match fits the connection, in order of certainty.
type answer int

const (
	no answer = iota
	maybe
	yes
)

func matchExpr(raw json.RawMessage, r FirewallRequest) answer {
	var m struct {
		Op    string          `json:"op"`
		Left  json.RawMessage `json:"left"`
		Right any             `json:"right"`
	}
	var left struct {
		Payload *struct{ Protocol, Field string }
		Meta    *struct{ Key string }
		CT      *struct{ Key string }
	}
	if json.Unmarshal(raw, &m) != nil || json.Unmarshal(m.Left, &left) != nil {
		return maybe
	}
	var a answer
	switch {
	case left.Payload != nil:
		p := *left.Payload
		switch {
		case p.Field == "dport" && (p.Protocol == "tcp" || p.Protocol == "udp"):
			if p.Protocol != r.Protocol {
				return no // whatever the operator: not even this protocol
			}
			a = contains(m.Right, float64(r.Port))
		case p.Field == "dport" && p.Protocol == "th":
			a = contains(m.Right, float64(r.Port))
		case p.Field == "protocol" && p.Protocol == "ip":
			a = contains(m.Right, r.Protocol)
		case p.Field == "saddr":
			// A list of addresses: a stranger is most likely not on it. A
			// named set could be a list of whole countries.
			a = no
			if s, ok := m.Right.(string); ok && strings.HasPrefix(s, "@") {
				a = maybe
			}
		case p.Protocol == "icmp" || p.Protocol == "icmpv6" || p.Protocol == "ip6":
			return no
		default:
			return maybe
		}
	case left.Meta != nil:
		switch left.Meta.Key {
		case "l4proto":
			a = contains(m.Right, r.Protocol)
		case "nfproto":
			a = contains(m.Right, "ipv4")
		case "iifname", "iif":
			a = maybe
			if contains(m.Right, "lo") == yes {
				a = no
			}
		default:
			return maybe
		}
	case left.CT != nil && left.CT.Key == "state":
		a = contains(m.Right, "new")
	default:
		return maybe
	}
	if m.Op == "!=" {
		return yes - a
	}
	return a
}

// contains reports whether v is in an nft value: a single one, a list, a
// set or a range.
func contains(right, v any) answer {
	switch x := right.(type) {
	case []any:
		best := no
		for _, e := range x {
			best = max(best, contains(e, v))
		}
		return best
	case map[string]any:
		if s, ok := x["set"]; ok {
			return contains(s, v)
		}
		if rg, ok := x["range"].([]any); ok && len(rg) == 2 {
			lo, ok1 := rg[0].(float64)
			hi, ok2 := rg[1].(float64)
			n, ok3 := v.(float64)
			if ok1 && ok2 && ok3 {
				if lo <= n && n <= hi {
					return yes
				}
				return no
			}
		}
		return maybe
	case string:
		if strings.HasPrefix(x, "@") {
			return maybe
		}
		if _, isNum := v.(float64); isNum {
			return maybe // a service name such as "http"
		}
		if x == v {
			return yes
		}
		return no
	default:
		if right == v {
			return yes
		}
		return no
	}
}

// vmapVerdict reads "ct state vmap { established : accept, … }" for a new
// connection. Other maps are not understood.
func vmapVerdict(raw json.RawMessage) (verdict, bool) {
	var m struct {
		Key struct {
			CT *struct{ Key string }
		}
		Data struct{ Set [][2]json.RawMessage }
	}
	if json.Unmarshal(raw, &m) != nil || m.Key.CT == nil || m.Key.CT.Key != "state" {
		return next, false
	}
	for _, e := range m.Data.Set {
		var state string
		var v map[string]any
		if json.Unmarshal(e[0], &state) != nil || json.Unmarshal(e[1], &v) != nil {
			return next, false
		}
		if state != "new" {
			continue
		}
		if _, ok := v["accept"]; ok {
			return accept, true
		}
		if _, ok := v["drop"]; ok {
			return drop, true
		}
		return next, false
	}
	return next, true
}
