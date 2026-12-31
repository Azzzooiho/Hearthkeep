// SPDX-License-Identifier: AGPL-3.0-or-later

// Package playittest is a stand-in for playit.gg in tests. It speaks the
// part of its interface that the panel uses, checked against the add-on and
// the agent that playit.gg publishes (December 2026).
package playittest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
)

// Key is the key the stand-in hands out.
const Key = "0123456789abcdef0123456789abcdef"

// AgentID is the "computer" the key belongs to.
const AgentID = "11111111-2222-4333-8444-555555555555"

// Tunnel is a tunnel as the stand-in keeps it.
type Tunnel struct {
	ID, Name, Type, Protocol string
	Software                 string
	Count                    int
	Host                     string
	Port                     int // at home
	Proxy                    bool
	Public                   int
	Enabled                  bool
	Ready                    bool
}

// Server is the stand-in. Its fields may be changed under Lock.
type Server struct {
	sync.Mutex
	// Claim is what /claim/setup answers.
	Claim string
	// Down makes every call fail as if playit.gg had an outage.
	Down bool
	// Removed makes the key invalid.
	Removed bool
	// Refuse is a fail code for the next creations.
	Refuse string
	// OldFormat understands only the agent's way of creating tunnels.
	OldFormat bool
	Premium   bool
	Status    string // of the account
	Notice    string
	Slow      bool // new tunnels wait for an address
	Tunnels   []*Tunnel
	Calls     []string
	Codes     []string
	next      int
	// Where makes a tunnel's public host; tests can lead it somewhere real.
	Where func(t *Tunnel) (host string, port int)
}

// New returns a stand-in with a verified free account.
func New() *Server { return &Server{Claim: "WaitingForUserVisit", Status: "verified", next: 1} }

func answer(w http.ResponseWriter, status string, data any) {
	w.Header().Set("Content-Type", "application/json")
	if status != "success" {
		w.WriteHeader(http.StatusBadRequest)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"status": status, "data": data})
}

func bad(w http.ResponseWriter, kind, msg string) {
	answer(w, "error", map[string]any{"type": kind, "message": msg})
}

type cfg struct {
	Fields []struct{ Name, Value string } `json:"fields"`
}

func (c cfg) apply(t *Tunnel) {
	t.Host, t.Port, t.Proxy = "", 0, false
	for _, f := range c.Fields {
		switch f.Name {
		case "local_ip":
			t.Host = f.Value
		case "local_port":
			_, _ = fmt.Sscan(f.Value, &t.Port)
		case "proxy_protocol":
			t.Proxy = f.Value == "proxy-protocol-v2"
		}
	}
}

func (s *Server) find(id string) *Tunnel {
	for _, t := range s.Tunnels {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Lock()
	defer s.Unlock()
	if s.Down {
		http.Error(w, "<html>bad gateway</html>", http.StatusBadGateway)
		return
	}
	s.Calls = append(s.Calls, r.URL.Path)
	var in map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		bad(w, "parse", err.Error())
		return
	}
	text := func(k string) (v string) { _ = json.Unmarshal(in[k], &v); return v }
	switch r.URL.Path {
	case "/claim/setup":
		// The real page says this to the owner, once they open the link.
		if len(text("code")) > 20 {
			bad(w, "validation", "Claim code must be at most 20 characters.")
			return
		}
		s.Codes = append(s.Codes, text("code"))
		answer(w, "success", s.Claim)
		return
	case "/claim/exchange":
		if s.Claim != "UserAccepted" {
			answer(w, "fail", "NotAccepted")
			return
		}
		answer(w, "success", map[string]any{"secret_key": Key})
		return
	}
	if r.Header.Get("Authorization") != "Agent-Key "+Key || s.Removed {
		bad(w, "auth", "InvalidAgentKey")
		return
	}
	switch r.URL.Path {
	case "/v1/agents/rundata":
		s.runData(w)
	case "/v1/tunnels/list":
		s.list(w)
	case "/v1/tunnels/create":
		s.create(w, in, text("name"))
	case "/v1/tunnels/config":
		t := s.find(text("tunnel_id"))
		var c cfg
		if t == nil || json.Unmarshal(in["new_config"], &c) != nil {
			answer(w, "fail", "TunnelNotFound")
			return
		}
		c.apply(t)
		answer(w, "success", nil)
	case "/tunnels/delete":
		t := s.find(text("tunnel_id"))
		if t == nil {
			answer(w, "fail", "TunnelNotFound")
			return
		}
		for i := range s.Tunnels {
			if s.Tunnels[i] == t {
				s.Tunnels = append(s.Tunnels[:i:i], s.Tunnels[i+1:]...)
				break
			}
		}
		answer(w, "success", nil)
	default:
		bad(w, "path", "not found")
	}
}

func (s *Server) at(t *Tunnel) (string, int) {
	if s.Where != nil {
		return s.Where(t)
	}
	return fmt.Sprintf("friends-%d.example.net", t.Public), t.Public
}

func (s *Server) runData(w http.ResponseWriter) {
	run, pending, notices := []any{}, []any{}, []any{}
	for _, t := range s.Tunnels {
		if !t.Ready {
			pending = append(pending, map[string]any{"id": t.ID, "status_msg": "waiting for an address"})
			continue
		}
		host, port := s.at(t)
		show := fmt.Sprintf("%s:%d", host, port)
		if t.Type == "minecraft-java" {
			show = host
		}
		var why any
		if !t.Enabled {
			why = "disabled by user"
		}
		run = append(run, map[string]any{"id": t.ID, "display_address": show, "disabled_reason": why})
	}
	if s.Notice != "" {
		notices = append(notices, map[string]any{"priority": "High", "message": s.Notice, "resolve_link": "https://playit.gg/account"})
	}
	answer(w, "success", map[string]any{
		"agent_id": AgentID, "tunnels": run, "pending": pending, "notices": notices,
		"permissions": map[string]any{"has_premium": s.Premium, "account_status": s.Status},
	})
}

func (s *Server) list(w http.ResponseWriter) {
	out := []any{}
	for _, t := range s.Tunnels {
		fields := []any{map[string]any{"name": "local_ip", "value": t.Host}, map[string]any{"name": "local_port", "value": fmt.Sprint(t.Port)}}
		if t.Proxy {
			fields = append(fields, map[string]any{"name": "proxy_protocol", "value": "proxy-protocol-v2"})
		}
		alloc := []any{}
		if t.Ready {
			host, port := s.at(t)
			alloc = append(alloc, map[string]any{"type": "PortAllocation", "details": map[string]any{"ip_hostname": host, "auto_domain": host, "port": port}})
		}
		x := map[string]any{
			"id": t.ID, "name": t.Name, "user_enabled": t.Enabled, "offline_reasons": []string{}, "tunnel_type": t.Type, "port_type": t.Protocol,
			"port_count": t.Count, "public_allocations": alloc, "port_allocation_requests": []any{},
			"origin": map[string]any{"type": "agent", "details": map[string]any{"agent_id": AgentID, "config_data": map[string]any{"fields": fields}}},
		}
		if t.Type == "nethernet" {
			x["nethernet_token"] = "token-" + t.ID
		}
		out = append(out, x)
	}
	answer(w, "success", map[string]any{"tunnels": out})
}

func (s *Server) create(w http.ResponseWriter, in map[string]json.RawMessage, name string) {
	type tagged struct {
		Type    string          `json:"type"`
		Details json.RawMessage `json:"details"`
	}
	var what, where tagged
	field, place := "protocol", "endpoint"
	if s.OldFormat {
		field, place = "ports", "alloc"
	}
	if json.Unmarshal(in[field], &what) != nil || json.Unmarshal(in[place], &where) != nil || where.Type != "region" {
		bad(w, "validation", "missing field "+field)
		return
	}
	t := &Tunnel{Name: name, Enabled: true, Ready: !s.Slow, Count: 1}
	var raw struct {
		PortType  string `json:"port_type"`
		PortCount int    `json:"port_count"`
		Software  string `json:"software_description"`
	}
	switch what.Type {
	case "tunnel-type":
		_ = json.Unmarshal(what.Details, &t.Type)
	case "raw-ports":
		_ = json.Unmarshal(what.Details, &raw)
		t.Protocol, t.Count, t.Software = raw.PortType, raw.PortCount, raw.Software
	case "custom-tcp", "custom-udp", "custom-both":
		t.Protocol = what.Type[len("custom-"):]
		_ = json.Unmarshal(what.Details, &t.Count)
	default:
		bad(w, "validation", "unknown "+field)
		return
	}
	var o struct {
		Type string `json:"type"`
		Data struct {
			Config cfg `json:"config"`
		} `json:"data"`
	}
	if json.Unmarshal(in["origin"], &o) != nil || o.Type != "agent" || len(name) < 3 || len(name) > 64 {
		bad(w, "validation", "origin")
		return
	}
	switch {
	case s.Refuse != "":
		answer(w, "fail", s.Refuse)
		return
	case t.Type == "" && t.Protocol != "udp" && !s.Premium:
		answer(w, "fail", "RequiresPlayitPremium")
		return
	}
	o.Data.Config.apply(t)
	t.ID = fmt.Sprintf("00000000-0000-4000-8000-%012d", s.next)
	t.Public = 40000 + s.next
	s.next++
	s.Tunnels = append(s.Tunnels, t)
	answer(w, "success", map[string]any{"id": t.ID})
}
