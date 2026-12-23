// SPDX-License-Identifier: AGPL-3.0-or-later

package network

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/netinfo"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

const (
	duckDNSURL = "https://www.duckdns.org/update"

	settingLookup    = "network_public_lookup" // "off" when turned off
	settingDuckName  = "duckdns_name"
	settingDuckToken = "duckdns_token"
	settingDuckState = "duckdns_state"
)

var publicLookups = []string{"https://api.ipify.org", "https://ipv4.icanhazip.com"}

// ipv4Client only connects over IPv4, because that is the address players
// and home routers use.
func ipv4Client() *http.Client {
	return &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp4", addr)
			},
			TLSHandshakeTimeout: 5 * time.Second,
			MaxIdleConns:        2,
			IdleConnTimeout:     30 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// get fetches a short text. Errors never contain the address, which may
// hold a token.
func (s *Service) get(ctx context.Context, u string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", errors.New("bad address")
	}
	req.Header.Set("User-Agent", "hearthkeep/"+version.Version)
	resp, err := s.d.HTTP.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return "", say.Errorf("%s did not answer: %w", req.URL.Host, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	return strings.TrimSpace(string(b)), nil
}

// ---- the home connection's public address ----

type publicAnswer struct {
	ip  netip.Addr
	err error
	at  time.Time
}

// LookupEnabled reports whether the panel may ask a website for the
// public address.
func (s *Service) LookupEnabled(ctx context.Context) bool {
	v, _ := s.d.Store.GetSetting(ctx, settingLookup)
	return v != "off"
}

// SetLookup turns the public address lookup on or off.
func (s *Service) SetLookup(ctx context.Context, on bool) error {
	v := "off"
	if on {
		v = "on"
	}
	return s.d.Store.SetSetting(ctx, settingLookup, v)
}

// PublicIP returns the home connection's public IPv4 address, at most age
// old. Failures are remembered for a minute.
func (s *Service) PublicIP(ctx context.Context, age time.Duration) (netip.Addr, error) {
	s.mu.Lock()
	a := s.public
	s.mu.Unlock()
	since := s.d.Now().Sub(a.at)
	if !a.at.IsZero() && (a.err == nil && since < age || a.err != nil && since < min(age, time.Minute)) {
		return a.ip, a.err
	}
	a = publicAnswer{at: s.d.Now()}
	for _, u := range s.d.Lookups {
		body, err := s.get(ctx, u)
		if err == nil {
			var ip netip.Addr
			if ip, err = netip.ParseAddr(body); err == nil && ip.Is4() && netinfo.Public(ip) {
				a.ip, a.err = ip, nil
				break
			}
			err = say.New("the answer was not a public address")
		}
		a.err = err
	}
	if ctx.Err() == nil {
		s.mu.Lock()
		s.public = a
		s.mu.Unlock()
	}
	return a.ip, a.err
}

// ---- DuckDNS ----

// DuckState is the last DuckDNS update.
type DuckState struct {
	IP netip.Addr `json:"ip,omitzero"`
	// UpdatedAt is the last success, CheckedAt the last try.
	UpdatedAt time.Time `json:"updatedAt,omitzero"`
	CheckedAt time.Time `json:"checkedAt,omitzero"`
	Error     string    `json:"error,omitempty"`
}

// Duck is the DuckDNS setup; the token itself is never returned.
type Duck struct {
	Name     string // without .duckdns.org
	HasToken bool
	State    DuckState
}

var (
	duckName  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	duckToken = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)
)

// Duck returns the DuckDNS setup.
func (s *Service) Duck(ctx context.Context) Duck {
	var d Duck
	d.Name, _ = s.d.Store.GetSetting(ctx, settingDuckName)
	tok, _ := s.d.Store.SecretSetting(ctx, s.d.Box, settingDuckToken)
	d.HasToken = tok != ""
	if v, _ := s.d.Store.GetSetting(ctx, settingDuckState); v != "" {
		_ = json.Unmarshal([]byte(v), &d.State)
	}
	return d
}

// DuckName is the DuckDNS name in use, without .duckdns.org, or "".
func (s *Service) DuckName(ctx context.Context) string {
	if d := s.Duck(ctx); d.HasToken {
		return d.Name
	}
	return ""
}

// SetDuck saves the name and, unless it is empty, the token, and tries
// them. An empty name turns DuckDNS off and forgets the token.
func (s *Service) SetDuck(ctx context.Context, name, token string) error {
	name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".duckdns.org")
	token = strings.TrimSpace(token)
	old := s.Duck(ctx)
	switch {
	case name == "":
		if err := s.d.Store.SetSecretSetting(ctx, s.d.Box, settingDuckToken, ""); err != nil {
			return err
		}
	case !duckName.MatchString(name):
		return say.Errorf("%w: the name is the part before .duckdns.org: letters, digits and dashes", ErrInvalid)
	case token == "" && !old.HasToken:
		return say.Errorf("%w: the token is missing", ErrInvalid)
	case token != "" && !duckToken.MatchString(token):
		return say.Errorf("%w: that does not look like a DuckDNS token; copy it from the top of duckdns.org", ErrInvalid)
	case token != "":
		if err := s.d.Store.SetSecretSetting(ctx, s.d.Box, settingDuckToken, token); err != nil {
			return err
		}
	}
	if err := s.d.Store.SetSetting(ctx, settingDuckName, name); err != nil {
		return err
	}
	if err := s.saveDuckState(ctx, DuckState{}); err != nil || name == "" {
		return err
	}
	s.UpdateDuck(ctx, true)
	return nil
}

func (s *Service) saveDuckState(ctx context.Context, st DuckState) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return s.d.Store.SetSetting(ctx, settingDuckState, string(b))
}

func (s *Service) duckTick(ctx context.Context) {
	if d := s.Duck(ctx); d.Name != "" && d.HasToken {
		s.UpdateDuck(ctx, false)
	}
}

// UpdateDuck points the DuckDNS name at this connection when its address
// changed, once a day anyway, or always when force is set. The result is
// kept in the state.
func (s *Service) UpdateDuck(ctx context.Context, force bool) {
	s.duck.Lock()
	defer s.duck.Unlock()
	d := s.Duck(ctx)
	st, now := d.State, s.d.Now()
	st.CheckedAt = now
	err := func() error {
		tok, err := s.d.Store.SecretSetting(ctx, s.d.Box, settingDuckToken)
		if err != nil || tok == "" || d.Name == "" {
			return say.New("the DuckDNS name or token is missing")
		}
		ip, err := s.PublicIP(ctx, time.Minute)
		if err != nil {
			return say.Errorf("your public address could not be found: %w", err)
		}
		if !force && st.Error == "" && ip == st.IP && now.Sub(st.UpdatedAt) < 24*time.Hour {
			return nil
		}
		q := url.Values{"domains": {d.Name}, "token": {tok}, "ip": {ip.String()}}
		body, err := s.get(ctx, s.d.DuckDNS+"?"+q.Encode())
		if err != nil {
			return err
		}
		if !strings.HasPrefix(body, "OK") {
			return say.New("DuckDNS refused the name or the token: check both on duckdns.org")
		}
		if ip != st.IP {
			s.d.Log.Info("DuckDNS updated", "name", d.Name, "ip", ip)
		}
		st.IP, st.UpdatedAt = ip, now
		return nil
	}()
	if ctx.Err() != nil {
		return
	}
	st.Error = ""
	if err != nil {
		st.Error = err.Error()
		s.d.Log.Warn("DuckDNS", "err", err)
	}
	if err := s.saveDuckState(ctx, st); err != nil {
		s.d.Log.Error("save DuckDNS state", "err", err)
	}
}

// SetDuckText puts a text on the DuckDNS name, or removes it when it is
// empty. Let's Encrypt reads it to see that the name is ours.
func (s *Service) SetDuckText(ctx context.Context, text string) error {
	name := s.Duck(ctx).Name
	tok, err := s.d.Store.SecretSetting(ctx, s.d.Box, settingDuckToken)
	if err != nil || tok == "" || name == "" {
		return say.New("the DuckDNS name or token is missing")
	}
	q := url.Values{"domains": {name}, "token": {tok}}
	if text == "" {
		q.Set("txt", "removed") // DuckDNS wants one, also to remove it
		q.Set("clear", "true")
	} else {
		q.Set("txt", text)
	}
	body, err := s.get(ctx, s.d.DuckDNS+"?"+q.Encode())
	if err != nil {
		return err
	}
	if !strings.HasPrefix(body, "OK") {
		return say.New("DuckDNS refused the name or the token: check both on duckdns.org")
	}
	return nil
}

func resolve(ctx context.Context, name string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip4", name)
}

// ---- addresses for players ----

// IPs returns this machine's addresses that players can reach, for servers
// that hand them out themselves. The public one is left out when unknown, and
// so are addresses nobody can use: Geyser lets no one in if it is given one.
func (s *Service) IPs(ctx context.Context) []string {
	in := s.d.Net()
	out := []string{}
	add := func(ip netip.Addr) {
		usable := ip.IsPrivate() || ip == in.Tailscale || netinfo.Public(ip)
		if ip.IsValid() && usable && !slices.Contains(out, ip.String()) {
			out = append(out, ip.String())
		}
	}
	add(in.LAN)
	if d := s.Duck(ctx); s.LookupEnabled(ctx) || d.Name != "" && d.HasToken {
		ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		if ip, err := s.PublicIP(ctx, 10*time.Minute); err == nil {
			add(ip)
		}
	}
	add(in.Tailscale)
	return out
}

// Addresses are the hosts players can use; empty ones are unknown.
type Addresses struct {
	Home, Internet, Tailscale string
	// InternetError says why Internet is missing.
	InternetError string
}

// Addresses returns the hosts to give to players.
func (s *Service) Addresses(ctx context.Context) Addresses {
	in := s.d.Net()
	var a Addresses
	if in.LAN.IsValid() {
		a.Home = in.LAN.String()
	}
	if in.Tailscale.IsValid() {
		a.Tailscale = in.Tailscale.String()
	}
	if d := s.Duck(ctx); d.Name != "" && d.HasToken {
		a.Internet = d.Name + ".duckdns.org"
		return a
	}
	if !s.LookupEnabled(ctx) {
		return a
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	ip, err := s.PublicIP(ctx, 10*time.Minute)
	if err != nil {
		a.InternetError = "Your public address could not be looked up right now."
		return a
	}
	a.Internet = ip.String()
	return a
}
