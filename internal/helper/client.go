// SPDX-License-Identifier: AGPL-3.0-or-later

package helper

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// ErrUnavailable means the helper is not installed or does not answer.
var ErrUnavailable = errors.New("the helper service is not running on this machine")

// ErrContainer means the panel runs in a container, where there is no
// helper: nothing in it may change the machine.
var ErrContainer = fmt.Errorf("the panel runs in a container: %w", ErrUnavailable)

// NoHost answers for the helper when the panel runs in a container.
type NoHost struct{}

// Firewall returns ErrContainer.
func (NoHost) Firewall(context.Context, FirewallRequest) (FirewallResult, error) {
	return FirewallResult{}, ErrContainer
}

// Gate reports that the firewall is out of reach.
func (NoHost) Gate(context.Context, GateRequest) (GateState, error) {
	return GateState{}, ErrContainer
}

// TailscaleInstall returns ErrContainer.
func (NoHost) TailscaleInstall(context.Context) (TailscaleState, error) {
	return TailscaleState{}, ErrContainer
}

// Tailscale returns ErrContainer.
func (NoHost) Tailscale(context.Context, string) (TailscaleState, error) {
	return TailscaleState{}, ErrContainer
}

// Memory returns ErrContainer.
func (NoHost) Memory(context.Context) (MemoryState, error) { return MemoryState{}, ErrContainer }

// SetMemory returns ErrContainer.
func (NoHost) SetMemory(context.Context, bool) (MemoryState, error) {
	return MemoryState{}, ErrContainer
}

// Client talks to the helper; the panel uses it.
type Client struct{ hc *http.Client }

// NewClient returns a client for the helper's socket.
func NewClient(socket string) *Client {
	return &Client{hc: &http.Client{
		Timeout: 3 * time.Minute,
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", socket)
			},
		},
	}}
}

// UpdateStatus returns the state of the last update.
func (c *Client) UpdateStatus(ctx context.Context) (Status, error) {
	var s Status
	return s, c.do(ctx, http.MethodGet, "update", nil, &s)
}

// Update asks the helper to install a staged release.
func (c *Client) Update(ctx context.Context, r UpdateRequest) (State, error) {
	var s State
	return s, c.do(ctx, http.MethodPost, "update", r, &s)
}

// Firewall asks what the firewall does with a game port, or changes it.
func (c *Client) Firewall(ctx context.Context, r FirewallRequest) (FirewallResult, error) {
	var s FirewallResult
	return s, c.do(ctx, http.MethodPost, "firewall", r, &s)
}

// Gate reads or sets Hearthkeep's own firewall block.
func (c *Client) Gate(ctx context.Context, r GateRequest) (GateState, error) {
	var s GateState
	return s, c.do(ctx, http.MethodPost, "gate", r, &s)
}

// TailscaleInstall returns the state of Tailscale's installation.
func (c *Client) TailscaleInstall(ctx context.Context) (TailscaleState, error) {
	var s TailscaleState
	return s, c.do(ctx, http.MethodGet, "tailscale", nil, &s)
}

// Tailscale asks for one of the Tailscale actions.
func (c *Client) Tailscale(ctx context.Context, action string) (TailscaleState, error) {
	var s TailscaleState
	return s, c.do(ctx, http.MethodPost, "tailscale", TailscaleRequest{Action: action}, &s)
}

// Memory asks whether the machine compresses memory.
func (c *Client) Memory(ctx context.Context) (MemoryState, error) {
	var s MemoryState
	return s, c.do(ctx, http.MethodGet, "compressed-memory", nil, &s)
}

// SetMemory turns the machine's compressed memory on or off.
func (c *Client) SetMemory(ctx context.Context, on bool) (MemoryState, error) {
	var s MemoryState
	return s, c.do(ctx, http.MethodPost, "compressed-memory", MemoryRequest{On: on}, &s)
}

func (c *Client) do(ctx context.Context, method, job string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://helper/v1/"+job, body)
	if err != nil {
		return err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	dec := json.NewDecoder(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		var e errorBody
		if dec.Decode(&e) != nil || e.Error == "" {
			return fmt.Errorf("the helper answered %s", resp.Status)
		}
		return userError{e.Error}
	}
	return dec.Decode(out)
}
