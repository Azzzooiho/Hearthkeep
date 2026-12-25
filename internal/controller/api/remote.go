// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/tailscale"
)

// TailscaleHelper does the Tailscale jobs that need root.
type TailscaleHelper interface {
	TailscaleInstall(ctx context.Context) (helper.TailscaleState, error)
	Tailscale(ctx context.Context, action string) (helper.TailscaleState, error)
}

// RemoteView is the state of Tailscale on this machine.
type RemoteView struct {
	State        string     `json:"state" enum:"missing,installing,off,signed-out,approval,paused,starting,connected" doc:"off: installed, but its service is not running; approval: an admin of the Tailscale account has to approve the machine"`
	SignInURL    string     `json:"signInUrl,omitempty" doc:"Open this page to sign the machine in"`
	Address      string     `json:"address,omitempty" doc:"The machine's Tailscale address"`
	Name         string     `json:"name,omitempty" doc:"The machine's name on Tailscale"`
	Account      string     `json:"account,omitempty"`
	Online       bool       `json:"online" doc:"The machine is in touch with Tailscale right now"`
	KeyExpiry    *time.Time `json:"keyExpiry,omitempty" doc:"The machine has to sign in again after this; empty means never"`
	Problems     []string   `json:"problems" doc:"Tailscale's own warnings"`
	PanelURL     string     `json:"panelUrl,omitempty" doc:"The panel's address over Tailscale"`
	CanChange    bool       `json:"canChange" doc:"The helper service that installs and connects Tailscale is running"`
	InstallError string     `json:"installError,omitempty" doc:"Why the last installation failed"`
}

type remoteOutput struct{ Body RemoteView }

func (s *Server) remoteView(ctx context.Context) (RemoteView, error) {
	v := RemoteView{Problems: []string{}}
	inst, herr := s.d.TailscaleHelper.TailscaleInstall(ctx)
	v.CanChange, v.InstallError = herr == nil, inst.Error
	if s.d.Container {
		// Tailscale runs on the host, out of sight; its address is not.
		v.State = "missing"
		if ip := s.d.Network.Addresses(ctx).Tailscale; ip != "" {
			v.State, v.Online, v.Address = "connected", true, ip
			v.PanelURL = panelURL(s.d.Listen, s.d.ListenTLS, ip)
		}
		return v, nil
	}
	st, err := s.d.Tailscale.Status(ctx)
	if err != nil {
		return v, err
	}
	switch {
	case inst.Installing:
		v.State = "installing"
		return v, nil
	case !st.Installed:
		v.State = "missing"
		return v, nil
	case st.State == "":
		v.State = "off"
	case st.State == tailscale.NeedsLogin:
		v.State = "signed-out"
	case st.State == tailscale.NeedsApproval:
		v.State = "approval"
	case st.State == tailscale.Stopped:
		v.State = "paused"
	case st.State == tailscale.Running:
		v.State = "connected"
	default:
		v.State = "starting"
	}
	v.InstallError = ""
	v.SignInURL, v.Address, v.Name, v.Account = st.AuthURL, st.IP, st.Name, st.Network
	v.Online, v.KeyExpiry = st.Online, st.KeyExpiry
	if st.Problems != nil {
		v.Problems = st.Problems
	}
	if v.State == "connected" {
		v.PanelURL = panelURL(s.d.Listen, s.d.ListenTLS, st.IP)
	}
	return v, nil
}

// panelURL is the panel's address at ip, or empty when it does not listen
// there.
func panelURL(listen string, tls bool, ip string) string {
	host, port, err := net.SplitHostPort(listen)
	if a := net.ParseIP(host); err != nil || ip == "" || host != "" && host != ip && (a == nil || !a.IsUnspecified()) {
		return ""
	}
	scheme, usual := "http", "80"
	if tls {
		scheme, usual = "https", "443"
	}
	if port == usual {
		return scheme + "://" + ip
	}
	return scheme + "://" + net.JoinHostPort(ip, port)
}

func (s *Server) registerRemote(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "getRemoteAccess", Method: http.MethodGet, Path: "/system/remote", Tags: []string{"System"}, Security: sessionSecurity,
		Summary: "State of Tailscale on this machine", Errors: []int{401, 403},
	}, func(ctx context.Context, _ *struct{}) (*remoteOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		v, err := s.remoteView(ctx)
		if err != nil {
			return nil, err
		}
		return &remoteOutput{Body: v}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "remoteAccessAction", Method: http.MethodPost, Path: "/system/remote/{action}", Tags: []string{"System"}, Security: sessionSecurity,
		Summary: "Install or connect Tailscale",
		Description: "install runs in the background. sign-in answers with a page in signInUrl, on which the machine is added to a Tailscale account. " +
			"pause disconnects and resume connects again; sign-out also forgets the account.",
		Errors: []int{401, 403, 409, 503},
	}, func(ctx context.Context, in *struct {
		Action string `path:"action" enum:"install,sign-in,resume,pause,sign-out"`
	}) (*remoteOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if _, err := s.d.TailscaleHelper.Tailscale(ctx, in.Action); err != nil {
			var he interface{ HelperMessage() string }
			switch {
			case errors.As(err, &he):
				return nil, huma.Error409Conflict(sentence(he.HelperMessage()))
			case errors.Is(err, helper.ErrContainer):
				return nil, huma.Error409Conflict("Tailscale is outside Hearthkeep's container, so the panel cannot control it. Use the tailscale command on the machine itself.")
			case errors.Is(err, helper.ErrUnavailable):
				return nil, huma.Error503ServiceUnavailable("The helper service is not running on this machine, so the panel cannot do this.")
			}
			s.d.Log.Error("tailscale", "action", in.Action, "err", err)
			return nil, huma.Error503ServiceUnavailable("Tailscale did not do that. \"journalctl -u hearthkeep-helper\" on the machine says why.")
		}
		s.audit(ctx, "system.tailscale", "", map[string]any{"action": in.Action})
		v, err := s.remoteView(ctx)
		if err != nil {
			return nil, err
		}
		return &remoteOutput{Body: v}, nil
	})
}

// sentence turns an error message into a sentence.
func sentence(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}
