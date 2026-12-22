// SPDX-License-Identifier: AGPL-3.0-or-later

// Package tailscale reads the state of the Tailscale service on this
// machine. Reading needs no special rights; changing anything does, and is
// the helper's job.
//
// Sources (checked December 2026, Tailscale 1.106): the service answers
// every local user's read requests on its socket (ipn/localapi,
// ipn/ipnauth), and the answer is ipn/ipnstate.Status.
package tailscale

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Locations on Debian, from the official package.
const (
	SocketPath = "/run/tailscale/tailscaled.sock"
	Program    = "/usr/bin/tailscale"
)

// States of the service (ipn.State).
const (
	NeedsLogin    = "NeedsLogin"
	NeedsApproval = "NeedsMachineAuth"
	Stopped       = "Stopped"
	Starting      = "Starting"
	Running       = "Running"
)

// Status is what the panel shows.
type Status struct {
	Installed bool
	// State is one of the states above, or empty when the service does
	// not answer.
	State string
	// AuthURL is the page to sign this machine in, while it waits for that.
	AuthURL string
	// IP is the machine's Tailscale IPv4 address, Name its name there.
	IP, Name string
	// Network is the account's network, usually its email address.
	Network string
	Online  bool
	// KeyExpiry is when the machine has to sign in again; nil is never.
	KeyExpiry *time.Time
	// Problems are the service's own warnings.
	Problems []string
}

// Client reads the state.
type Client struct {
	program string
	hc      *http.Client
}

// New returns a client; empty arguments mean the usual locations.
func New(socket, program string) *Client {
	if socket == "" {
		socket = SocketPath
	}
	if program == "" {
		program = Program
	}
	return &Client{program: program, hc: &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}},
	}}
}

type wireStatus struct {
	BackendState string
	AuthURL      string
	Health       []string
	Self         *struct {
		DNSName      string
		HostName     string
		Online       bool
		TailscaleIPs []string
		KeyExpiry    *time.Time
	}
	CurrentTailnet *struct{ Name string }
}

// Status asks the service. A machine without Tailscale is no error.
func (c *Client) Status(ctx context.Context) (Status, error) {
	var out Status
	if _, err := os.Stat(c.program); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return out, nil
		}
		return out, err
	}
	out.Installed = true
	// The service insists on this host name.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://local-tailscaled.sock/localapi/v0/status?peers=false", nil)
	if err != nil {
		return out, err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		return out, nil // installed, but not running
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("the Tailscale service answered %s", resp.Status)
	}
	var w wireStatus
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&w); err != nil {
		return out, fmt.Errorf("the Tailscale service's answer: %w", err)
	}
	out.State = w.BackendState
	if out.State == "NoState" {
		out.State = Starting
	}
	// It becomes a link in the browser, so only a web page will do.
	if u, err := url.Parse(w.AuthURL); err == nil && u.Scheme == "https" && u.Host != "" {
		out.AuthURL = w.AuthURL
	}
	if s := w.Self; s != nil && out.State != NeedsLogin {
		out.Name, out.Online, out.KeyExpiry = strings.TrimSuffix(s.DNSName, "."), s.Online, s.KeyExpiry
		if out.Name == "" {
			out.Name = s.HostName
		}
		for _, ip := range s.TailscaleIPs {
			if a := net.ParseIP(ip); a != nil && a.To4() != nil {
				out.IP = ip
				break
			}
		}
	}
	if w.CurrentTailnet != nil {
		out.Network = w.CurrentTailnet.Name
	}
	if out.State == Running {
		out.Problems = w.Health // otherwise they only repeat the state
	}
	return out, nil
}
