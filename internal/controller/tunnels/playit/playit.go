// SPDX-License-Identifier: AGPL-3.0-or-later

// Package playit talks to playit.gg.
//
// Sources, all checked 2026-12-31:
//   - https://github.com/playit-cloud/playit-agent, version 2.1.1
//     (packages/api_client/src/api.rs) for the calls and their answers, and
//     packages/playit-cli/src/main.rs for connecting an account.
//   - playit.gg's own add-on for another panel, for creating tunnels with an
//     agent's key and for the meaning of refusals.
//   - https://playit.gg/support/playit-premium/ for what is not free.
//
// Connecting an account is the way of playit.gg's own program: the panel
// makes up a code, the owner opens playit.gg/claim/CODE and approves it, and
// the panel fetches a key for this one "computer". The owner's password is
// typed on playit.gg only.
package playit

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/controller/tunnels"
)

const (
	maxAnswer = 4 << 20
	// claimVersion names the program on playit.gg's page. "self-managed" is
	// a program that creates its own tunnels.
	claimVersion = "Hearthkeep"
	claimType    = "self-managed"
)

// Where playit.gg is. Only test builds change it (go build -ldflags -X).
var (
	apiURL  = "https://api.playit.gg"
	siteURL = "https://playit.gg"
)

// Client talks to playit.gg.
type Client struct {
	API  string // https://api.playit.gg
	NXS  string // where servers with a "nethernet" tunnel sign in
	Site string // https://playit.gg
	HTTP *http.Client
}

// New returns a client for the real service.
func New() *Client {
	return &Client{
		API: apiURL, Site: siteURL, NXS: "https://nethernet.playit.gg",
		HTTP: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse // the key goes to playit.gg only
		}},
	}
}

var _ tunnels.Provider = (*Client)(nil)

// Name implements tunnels.Provider.
func (*Client) Name() string { return "playit" }

// NewCode implements tunnels.Provider. playit.gg's page refuses codes of more
// than 20 characters (seen 2026-12-31); its own program uses 10.
func (*Client) NewCode() (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// ApprovalURL implements tunnels.Provider.
func (c *Client) ApprovalURL(code string) string { return c.Site + "/claim/" + code }

// NeedsPaid implements tunnels.Provider: TCP is free only for the games
// that playit.gg can tell apart on one shared port.
func (*Client) NeedsPaid(k tunnels.Kind) bool {
	return typeOf(k) == "" && k.Protocol != "udp"
}

// typeOf is playit.gg's name for a game.
func typeOf(k tunnels.Kind) string {
	switch k.Game {
	case templates.TunnelJava:
		return "minecraft-java"
	case templates.TunnelBedrock:
		return "nethernet-with-signaling"
	case templates.TunnelGeyser:
		return "nethernet"
	}
	return ""
}

// apiError is a "no" from playit.gg. Fail codes belong to a call; errors,
// such as a key that is not valid, can come from any.
type apiError struct{ kind, code string }

func (e *apiError) Error() string { return "playit.gg: " + e.kind + ": " + e.code }

func isCode(err error, codes ...string) bool {
	var e *apiError
	return errors.As(err, &e) && slices.Contains(codes, e.code)
}

func (c *Client) call(ctx context.Context, path, key string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.API+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Hearthkeep")
	if key != "" {
		req.Header.Set("Authorization", "Agent-Key "+key)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("reach playit.gg: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if err != nil {
		return fmt.Errorf("reach playit.gg: %w", err)
	}
	// Refusals come with other codes than 200, so the text decides.
	var env struct {
		Status string          `json:"status"`
		Data   json.RawMessage `json:"data"`
	}
	if json.Unmarshal(data, &env) != nil {
		return fmt.Errorf("playit.gg answered something else (HTTP %d)", res.StatusCode)
	}
	switch env.Status {
	case "success":
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("playit.gg answered something the panel does not understand: %w", err)
		}
		return nil
	case "fail":
		return &apiError{kind: "fail", code: codeOf(env.Data)}
	case "error":
		var e struct {
			Type    string          `json:"type"`
			Message json.RawMessage `json:"message"`
		}
		_ = json.Unmarshal(env.Data, &e)
		return &apiError{kind: e.Type, code: codeOf(e.Message)}
	}
	return fmt.Errorf("playit.gg answered something else (HTTP %d)", res.StatusCode)
}

func codeOf(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		s = string(raw)
	}
	return clean(s, 200)
}

// clean makes text from playit.gg fit for a page and a log line.
func clean(s string, limit int) string {
	s = strings.Join(strings.FieldsFunc(strings.ToValidUTF8(s, "?"), func(r rune) bool { return r < ' ' || r == 0x7f }), " ")
	if r := []rune(s); len(r) > limit {
		s = string(r[:limit]) + "…"
	}
	return s
}

// keyRe is what a key looks like: hexadecimal.
var keyRe = regexp.MustCompile(`^[A-Za-z0-9]{16,256}$`)

// Poll implements tunnels.Provider.
func (c *Client) Poll(ctx context.Context, code string) (tunnels.LinkState, string, error) {
	var state string
	err := c.call(ctx, "/claim/setup", "", map[string]string{"code": code, "agent_type": claimType, "version": claimVersion}, &state)
	switch {
	case isCode(err, "CodeExpired"):
		return tunnels.LinkExpired, "", nil
	case err != nil:
		return "", "", err
	}
	switch state {
	case "WaitingForUserVisit":
		return tunnels.LinkWaiting, "", nil
	case "WaitingForUser":
		return tunnels.LinkOpened, "", nil
	case "UserRejected":
		return tunnels.LinkRejected, "", nil
	case "UserAccepted":
	default:
		return "", "", fmt.Errorf("playit.gg answered an unknown state %q", clean(state, 40))
	}
	var out struct {
		SecretKey string `json:"secret_key"`
	}
	switch err := c.call(ctx, "/claim/exchange", "", map[string]string{"code": code}, &out); {
	case isCode(err, "CodeExpired", "CodeNotFound"):
		return tunnels.LinkExpired, "", nil
	case isCode(err, "UserRejected"):
		return tunnels.LinkRejected, "", nil
	case isCode(err, "NotAccepted", "NotSetup"):
		return tunnels.LinkOpened, "", nil
	case err != nil:
		return "", "", err
	}
	if !keyRe.MatchString(out.SecretKey) {
		return "", "", errors.New("playit.gg sent a key the panel does not understand")
	}
	return tunnels.LinkApproved, out.SecretKey, nil
}

type field struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type config struct {
	Fields []field `json:"fields"`
}

func (c config) get(name string) string {
	for _, f := range c.Fields {
		if f.Name == name {
			return f.Value
		}
	}
	return ""
}

func (c config) target() tunnels.Target {
	port, _ := strconv.Atoi(c.get("local_port"))
	return tunnels.Target{Host: c.get("local_ip"), Port: port, RealAddresses: c.get("proxy_protocol") != ""}
}

func configOf(t tunnels.Target) config {
	c := config{Fields: []field{{"local_ip", t.Host}, {"local_port", strconv.Itoa(t.Port)}}}
	if t.RealAddresses {
		c.Fields = append(c.Fields, field{"proxy_protocol", "proxy-protocol-v2"})
	}
	return c
}

type runData struct {
	AgentID string `json:"agent_id"`
	Tunnels []struct {
		ID             string `json:"id"`
		DisplayAddress string `json:"display_address"`
		DisabledReason string `json:"disabled_reason"`
	} `json:"tunnels"`
	Pending []struct {
		ID        string `json:"id"`
		StatusMsg string `json:"status_msg"`
	} `json:"pending"`
	Notices []struct {
		Priority    string `json:"priority"`
		Message     string `json:"message"`
		ResolveLink string `json:"resolve_link"`
	} `json:"notices"`
	Permissions struct {
		HasPremium    bool   `json:"has_premium"`
		AccountStatus string `json:"account_status"`
	} `json:"permissions"`
}

type tunnelList struct {
	Tunnels []listed `json:"tunnels"`
}

type listed struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	UserEnabled    bool     `json:"user_enabled"`
	OfflineReasons []string `json:"offline_reasons"`
	TunnelType     string   `json:"tunnel_type"`
	PortType       string   `json:"port_type"`
	PortCount      int      `json:"port_count"`
	Origin         struct {
		Type    string `json:"type"`
		Details struct {
			AgentID    string `json:"agent_id"`
			ConfigData config `json:"config_data"`
		} `json:"details"`
	} `json:"origin"`
	Requests []struct {
		Status string `json:"status"`
	} `json:"port_allocation_requests"`
	Allocations []struct {
		Type    string `json:"type"`
		Details struct {
			IPHostname string `json:"ip_hostname"`
			AutoDomain string `json:"auto_domain"`
			Port       int    `json:"port"`
		} `json:"details"`
	} `json:"public_allocations"`
	Token string `json:"nethernet_token"`
}

// Account implements tunnels.Provider.
func (c *Client) Account(ctx context.Context, key string) (tunnels.Account, error) {
	var run runData
	if err := c.call(ctx, "/v1/agents/rundata", key, struct{}{}, &run); err != nil {
		return tunnels.Account{}, refusal(err)
	}
	var list tunnelList
	if err := c.call(ctx, "/v1/tunnels/list", key, struct{}{}, &list); err != nil {
		return tunnels.Account{}, refusal(err)
	}
	a := tunnels.Account{
		Paid: run.Permissions.HasPremium, Guest: run.Permissions.AccountStatus == "guest",
		Verified: run.Permissions.AccountStatus == "verified",
	}
	for _, n := range run.Notices {
		x := tunnels.Notice{Text: clean(n.Message, 400), Urgent: n.Priority == "Critical" || n.Priority == "High"}
		// Only their own pages; the panel shows this as a link.
		if strings.HasPrefix(n.ResolveLink, "https://playit.gg/") {
			x.Link = n.ResolveLink
		}
		if x.Text != "" {
			a.Notices = append(a.Notices, x)
		}
	}
	for _, l := range list.Tunnels {
		if l.Origin.Type != "agent" || l.Origin.Details.AgentID != "" && !strings.EqualFold(l.Origin.Details.AgentID, run.AgentID) {
			continue // another computer's
		}
		r := remote(l, run)
		if r.Token != "" {
			r.TokenEndpoint = c.NXS
		}
		a.Tunnels = append(a.Tunnels, r)
	}
	return a, nil
}

func remote(l listed, run runData) tunnels.Remote {
	r := tunnels.Remote{
		ID: l.ID, Name: l.Name, To: l.Origin.Details.ConfigData.target(), Token: l.Token, Pending: true,
	}
	for _, a := range l.Allocations {
		if a.Type == "PortAllocation" && a.Details.Port > 0 {
			r.Host, r.Port = a.Details.AutoDomain, a.Details.Port
			if r.Host == "" {
				r.Host = a.Details.IPHostname
			}
		}
	}
	for _, t := range run.Tunnels {
		if t.ID != l.ID {
			continue
		}
		r.Pending = false
		r.Address = clean(t.DisplayAddress, 253)
		// Their address may be the owner's own name for it.
		if h, p, err := net.SplitHostPort(r.Address); err == nil {
			if n, err := strconv.Atoi(p); err == nil {
				r.Host, r.Port = h, n
			}
		} else if r.Address != "" {
			r.Host = r.Address
		}
		switch {
		case t.DisabledReason == "":
		case strings.Contains(t.DisabledReason, "premium"):
			r.Problem = tunnels.ProblemPaid
		case strings.Contains(t.DisabledReason, "limit"):
			r.Problem = tunnels.ProblemLimit
		default:
			r.Problem, r.Detail = tunnels.ProblemOther, clean(t.DisabledReason, 200)
		}
	}
	if r.Address == "" && r.Host != "" {
		r.Address = net.JoinHostPort(r.Host, strconv.Itoa(r.Port))
	}
	for _, q := range l.Requests {
		switch q.Status {
		case "AccountPortLimitReached":
			r.Problem = tunnels.ProblemLimit
		case "RanOutOfPorts", "PublicPortNotAvailable", "NoPortsAvailableOnIp":
			r.Problem, r.Detail = tunnels.ProblemOther, q.Status
		}
	}
	if !l.UserEnabled {
		r.Problem = tunnels.ProblemDisabled
	}
	for _, why := range l.OfflineReasons {
		switch why {
		case "TunnelDisabled", "TunnelDisabledByUser", "AgentDisabled":
			r.Problem = tunnels.ProblemDisabled
		case "RequiresTunnelDescription":
			r.Problem = tunnels.ProblemDescribe
		case "TunnelDisabledByAdmin":
			r.Problem = tunnels.ProblemFlagged
		case "AgentOverLimit":
			r.Problem = tunnels.ProblemLimit
		case "SubscriptionEnded", "SubscriptionNotStarted", "FirewallRequiresPremium":
			r.Problem = tunnels.ProblemPaid
		case "PublicAllocationPending", "PublicAllocationMissing":
			r.Pending = true
		default:
			if r.Problem == "" {
				r.Problem, r.Detail = tunnels.ProblemOther, clean(why, 200)
			}
		}
	}
	if r.Pending && r.Detail == "" {
		for _, p := range run.Pending {
			if p.ID == l.ID {
				r.Detail = clean(p.StatusMsg, 200)
				if strings.Contains(strings.ToLower(p.StatusMsg), "limit") {
					r.Problem = tunnels.ProblemLimit
				}
			}
		}
	}
	return r
}

type tagged struct {
	Type    string `json:"type"`
	Details any    `json:"details"`
}

type origin struct {
	Type string `json:"type"`
	Data struct {
		AgentID *string `json:"agent_id"` // null is the one that asks
		Config  config  `json:"config"`
	} `json:"data"`
}

// Create implements tunnels.Provider.
//
// playit.gg describes this call in two ways: its add-on of November 2026
// sends "protocol" and "endpoint", its agent 2.1.1 "ports" and "alloc". The
// newer one goes first; the other is tried only when playit.gg says that it
// could not read the question, so nothing is created twice.
func (c *Client) Create(ctx context.Context, key string, w tunnels.Want) (string, error) {
	var from origin
	from.Type, from.Data.Config = "agent", configOf(w.To)
	anywhere := tagged{"region", map[string]any{"region": "global", "port": nil}}
	game := typeOf(w.Kind)
	protocol, ports := tagged{"tunnel-type", game}, tagged{"tunnel-type", game}
	if game == "" {
		protocol = tagged{"raw-ports", map[string]any{"port_type": w.Kind.Protocol, "port_count": w.Kind.Count, "software_description": cmp.Or(w.Software, "Game server")}}
		ports = tagged{"custom-" + w.Kind.Protocol, w.Kind.Count}
	}
	var out struct {
		ID string `json:"id"`
	}
	err := c.call(ctx, "/v1/tunnels/create", key, map[string]any{
		"name": w.Name, "protocol": protocol, "origin": from, "endpoint": anywhere, "enabled": true,
	}, &out)
	var e *apiError
	if errors.As(err, &e) && (e.kind == "validation" || e.kind == "parse" || e.kind == "bad-request") {
		err = c.call(ctx, "/v1/tunnels/create", key, map[string]any{
			"name": w.Name, "ports": ports, "origin": from, "alloc": anywhere, "enabled": true, "firewall_id": nil,
		}, &out)
	}
	if err != nil {
		return "", refusal(err)
	}
	if out.ID == "" {
		return "", errors.New("playit.gg did not say which tunnel it created")
	}
	return out.ID, nil
}

// Point implements tunnels.Provider.
func (c *Client) Point(ctx context.Context, key, id string, t tunnels.Target) error {
	return refusal(c.call(ctx, "/v1/tunnels/config", key, map[string]any{"tunnel_id": id, "new_agent_id": nil, "new_config": configOf(t)}, nil))
}

// Delete implements tunnels.Provider.
func (c *Client) Delete(ctx context.Context, key, id string) error {
	return refusal(c.call(ctx, "/tunnels/delete", key, map[string]string{"tunnel_id": id}, nil))
}

// refusal says what a "no" of playit.gg means for the owner.
func refusal(err error) error {
	var e *apiError
	if !errors.As(err, &e) {
		return err // nil, or playit.gg could not be reached
	}
	p := tunnels.ProblemOther
	switch e.code {
	case "TunnelNotFound":
		return tunnels.ErrGone
	case "InvalidAgentKey", "NoLongerValid":
		p = tunnels.ProblemKey
	case "NotAllowedWithReadOnly": // an "assignable" agent; Poll asks for a self-managed one
		p = tunnels.ProblemReadOnly
	case "RequiresPlayitPremium", "RegionRequiresPlayitPremium", "PublicPortRequiresPlayitPremium":
		p = tunnels.ProblemPaid
	case "RequiresVerifiedAccount":
		p = tunnels.ProblemUnverified
	case "AccountTunnelLimitReached", "AccountUnassignedTunnelLimitReached", "AccountPortLimitReached":
		p = tunnels.ProblemLimit
	case "AccountHasFlaggedTunnel":
		p = tunnels.ProblemFlagged
	case "AgentVersionTooOld", "AgentNotFound":
		p = tunnels.ProblemNotReady // its program was never connected
	}
	return &tunnels.Refusal{Problem: p, Code: e.code}
}
