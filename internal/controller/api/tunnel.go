// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/gates"
	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/network"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/tunnels"
)

// TunnelNotice is a message of the provider for the account's owner.
type TunnelNotice struct {
	Text   string `json:"text"`
	Link   string `json:"link,omitempty"`
	Urgent bool   `json:"urgent"`
}

// TunnelAccountView is the connection to playit.gg. The key is never returned.
type TunnelAccountView struct {
	Connected bool           `json:"connected"`
	LinkURL   string         `json:"linkUrl,omitempty" doc:"The page on playit.gg where the owner approves this machine"`
	LinkState string         `json:"linkState,omitempty" enum:"waiting,opened,approved,rejected,expired"`
	LinkError string         `json:"linkError,omitempty"`
	Known     bool           `json:"known" doc:"Whether the account was read since the panel started"`
	Paid      bool           `json:"paid"`
	Verified  bool           `json:"verified" doc:"The account's email address is confirmed"`
	Guest     bool           `json:"guest" doc:"The account has no email address, so it can get lost"`
	Notices   []TunnelNotice `json:"notices"`
	Used      int            `json:"used" doc:"Tunnels on this connection, also those made by hand"`
	Problem   string         `json:"problem,omitempty"`
	Message   string         `json:"message,omitempty" doc:"The problem in plain words"`
	Detail    string         `json:"detail,omitempty" doc:"The provider's own word for it"`
	Running   bool           `json:"running"`
	Servers   []string       `json:"servers" doc:"Servers with the switch on"`
}

// TunnelPortView is one tunnel of a server.
type TunnelPortView struct {
	Name         string `json:"name"`
	Label        string `json:"label"`
	Protocol     string `json:"protocol" enum:"tcp,udp,both"`
	Port         int    `json:"port"`
	Address      string `json:"address,omitempty"`
	Host         string `json:"host,omitempty"`
	JoinPort     int    `json:"joinPort,omitempty"`
	NeedsPaid    bool   `json:"needsPaid"`
	Experimental bool   `json:"experimental" doc:"playit.gg calls this kind of tunnel experimental"`
	Untested     bool   `json:"untested" doc:"Hearthkeep's maker never tried this game through a tunnel"`
	NewPort      int    `json:"newPort,omitempty" doc:"The port the server gets at its next start, because the game needs the same number on both sides"`
	Pending      bool   `json:"pending"`
	Problem      string `json:"problem,omitempty"`
	Message      string `json:"message,omitempty"`
	Detail       string `json:"detail,omitempty"`
}

// ServerTunnelView is a server's "Let friends join from anywhere".
type ServerTunnelView struct {
	Possible  bool `json:"possible" doc:"False for games without a port for players"`
	Connected bool `json:"connected" doc:"Whether an account is connected"`
	Closed    bool `json:"closed" doc:"The gates are closed"`
	On        bool `json:"on"`
	Real      bool `json:"real" doc:"The game sees players' real addresses; nobody can join directly"`
	Geyser    bool `json:"geyser" doc:"Bedrock players of a Java server come through the tunnel; they cannot join directly"`
	CanReal   bool `json:"canReal"`
	CanGeyser bool `json:"canGeyser"`
	Running   bool `json:"running"`
	Restart   bool `json:"restart" doc:"The running server does not know about the tunnel yet"`
	Ready     bool `json:"ready" doc:"Friends can join now"`

	Problem string           `json:"problem,omitempty"`
	Message string           `json:"message,omitempty"`
	Detail  string           `json:"detail,omitempty"`
	Ports   []TunnelPortView `json:"ports"`

	JoinSite bool `json:"joinSite" doc:"The public join page is on, which still shows the home address"`
}

func (s *Server) tunnelErr(err error) error {
	switch {
	case errors.Is(err, tunnels.ErrPaid):
		return huma.Error409Conflict(tunnels.ProblemPaid.Text())
	case errors.Is(err, tunnels.ErrConnected), errors.Is(err, tunnels.ErrNoAccount):
		return problem(http.StatusConflict, err)
	}
	return s.netErr(err)
}

func (s *Server) tunnelAccount(ctx context.Context) (*tunnelAccountOutput, error) {
	st, err := s.d.Tunnels.Status(ctx)
	if err != nil {
		return nil, err
	}
	v := TunnelAccountView{
		Connected: st.Connected, LinkURL: st.LinkURL, LinkState: string(st.LinkState), LinkError: st.LinkError, Notices: []TunnelNotice{},
		Problem: string(st.Problem), Message: st.Problem.Text(), Detail: st.Detail, Running: st.Running, Servers: st.Servers,
	}
	if a := st.Account; a != nil {
		v.Known, v.Paid, v.Verified, v.Guest, v.Used = true, a.Paid, a.Verified, a.Guest, len(a.Tunnels)
		for _, n := range a.Notices {
			v.Notices = append(v.Notices, TunnelNotice(n))
		}
	}
	return &tunnelAccountOutput{Body: v}, nil
}

type tunnelAccountOutput struct{ Body TunnelAccountView }

type serverTunnelOutput struct{ Body ServerTunnelView }

func (s *Server) serverTunnel(ctx context.Context, id string) (*serverTunnelOutput, error) {
	t, err := s.d.Tunnels.Server(ctx, id)
	if err != nil {
		return nil, s.instErr(err)
	}
	st, err := s.d.Tunnels.Status(ctx)
	if err != nil {
		return nil, err
	}
	v := ServerTunnelView{
		Possible: t.Possible, Connected: st.Connected, Closed: st.Closed, On: t.View.Choice.On, Real: t.View.Choice.Real, Geyser: t.View.Choice.Geyser,
		CanReal: t.View.Can.Real, CanGeyser: t.View.Can.Geyser, Running: t.View.Running, Restart: t.View.Restart, Ready: t.Ready,
		Problem: string(t.Problem), Message: t.Problem.Text(), Detail: t.Detail, Ports: []TunnelPortView{},
		JoinSite: s.d.JoinSite != nil && s.d.JoinSite.Settings(ctx).On,
	}
	for _, p := range t.Ports {
		v.Ports = append(v.Ports, TunnelPortView{
			Name: p.Name, Label: p.Label, Protocol: p.Protocol, Port: p.Port, Address: p.Address, Host: p.Host, JoinPort: p.JoinPort,
			NeedsPaid: p.NeedsPaid, Experimental: p.Experimental, Untested: p.Untested, NewPort: p.NewPort, Pending: p.Pending,
			Problem: string(p.Problem), Message: p.Problem.Text(), Detail: p.Detail,
		})
	}
	return &serverTunnelOutput{Body: v}, nil
}

// through returns where players find a server's ports, or nil when it does
// not use the tunnel.
func (s *Server) through(ctx context.Context, in store.Instance) (map[string]instances.At, error) {
	if !in.Tunnel || s.d.Tunnels == nil {
		return nil, nil
	}
	return s.d.Tunnels.Addresses(ctx, in.ID)
}

func (s *Server) registerTunnels(api huma.API) {
	op := func(id, method, path, tag, summary, description string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Description: description,
			Tags: []string{tag}, Security: sessionSecurity, Errors: []int{401, 403, 404, 409, 422}}
	}
	account := func(o huma.Operation, do func(ctx context.Context) error) {
		huma.Register(api, o, func(ctx context.Context, _ *struct{}) (*tunnelAccountOutput, error) {
			if _, err := requireAdmin(ctx); err != nil {
				return nil, err
			}
			if do != nil {
				if err := do(ctx); err != nil {
					return nil, s.tunnelErr(err)
				}
			}
			return s.tunnelAccount(ctx)
		})
	}
	account(op("getTunnelAccount", http.MethodGet, "/network/tunnel", "System", "The connection to playit.gg (admins)", ""), nil)
	account(op("connectTunnelAccount", http.MethodPost, "/network/tunnel/connect", "System", "Start connecting a playit.gg account (admins)",
		"Answers with a page on playit.gg where the owner approves this machine. The panel never sees their password."),
		func(ctx context.Context) error { _, err := s.d.Tunnels.Connect(ctx); return err })
	account(op("cancelTunnelAccount", http.MethodDelete, "/network/tunnel/connect", "System", "Stop connecting (admins)", ""),
		func(context.Context) error { s.d.Tunnels.StopConnecting(); return nil })

	type disconnectOutput struct {
		Body struct {
			Left bool `json:"left" doc:"playit.gg could not be asked, so tunnels may be left there"`
		}
	}
	huma.Register(api, op("disconnectTunnelAccount", http.MethodDelete, "/network/tunnel", "System", "Remove the panel's tunnels and forget the account (admins)", ""),
		func(ctx context.Context, _ *struct{}) (*disconnectOutput, error) {
			if _, err := requireAdmin(ctx); err != nil {
				return nil, err
			}
			left, err := s.d.Tunnels.Disconnect(context.WithoutCancel(ctx))
			if err != nil {
				return nil, s.tunnelErr(err)
			}
			s.audit(ctx, "tunnel.disconnected", "", nil)
			out := &disconnectOutput{}
			out.Body.Left = left
			return out, nil
		})

	huma.Register(api, op("getInstanceTunnel", http.MethodGet, "/instances/{id}/tunnel", "Instances", "Whether friends can join from anywhere", ""),
		func(ctx context.Context, in *idPath) (*serverTunnelOutput, error) {
			if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
				return nil, err
			}
			return s.serverTunnel(ctx, in.ID)
		})
	huma.Register(api, op("setInstanceTunnel", http.MethodPut, "/instances/{id}/tunnel", "Instances", "Let friends join from anywhere, or stop it",
		"Makes a tunnel through playit.gg for the game's ports and nothing else. real and geyser change how the game itself works, so the server must be stopped for them."),
		func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body struct {
				On     bool `json:"on"`
				Real   bool `json:"real"`
				Geyser bool `json:"geyser"`
			}
		}) (*serverTunnelOutput, error) {
			if _, _, err := s.authorize(ctx, in.ID, rbac.Tunnels); err != nil {
				return nil, err
			}
			c := instances.TunnelChoice{On: in.Body.On, Real: in.Body.Real, Geyser: in.Body.Geyser}
			if err := s.d.Tunnels.Set(ctx, in.ID, c); err != nil {
				return nil, s.tunnelErr(err)
			}
			s.audit(ctx, "instance.tunnel", "instance:"+in.ID, map[string]any{"enabled": c.On, "real": c.Real, "geyser": c.Geyser})
			return s.serverTunnel(ctx, in.ID)
		})

	type oldPort struct {
		Protocol string `json:"protocol" enum:"tcp,udp"`
		Port     int    `json:"port"`
		Result   string `json:"result" enum:"open,closed,unknown" doc:"closed is only said when the server answers here and a website that can test the port got no answer"`
	}
	type oldPortsOutput struct {
		Body struct {
			Ports []oldPort `json:"ports"`
		}
	}
	huma.Register(api, op("checkOldPorts", http.MethodPost, "/instances/{id}/network/old-ports", "Instances", "Whether the ports opened for a server on the router are closed again (admins)",
		"Sends the home's public address and the ports to a website (mcstatus.io or check-host.net) that tries to connect."),
		func(ctx context.Context, in *idPath) (*oldPortsOutput, error) {
			if _, err := requireAdmin(ctx); err != nil {
				return nil, err
			}
			if !s.checking.TryLock() {
				return nil, huma.Error409Conflict("Another connection check is running. Try again in a moment.")
			}
			defer s.checking.Unlock()
			ctx, cancel := context.WithTimeout(ctx, 100*time.Second)
			defer cancel()
			ports, err := s.d.Network.OldPorts(ctx, in.ID)
			if err != nil {
				return nil, s.netErr(err)
			}
			out := &oldPortsOutput{}
			out.Body.Ports = []oldPort{}
			for _, p := range ports {
				out.Body.Ports = append(out.Body.Ports, oldPort(p))
			}
			return out, nil
		})
}

// ---- the gates ----

// GateStep is what became of one way in.
type GateStep struct {
	ID     string `json:"id" enum:"firewall,tunnels,router,join_site,panel"`
	Result string `json:"result" enum:"done,nothing,failed,skipped"`
	Detail string `json:"detail,omitempty"`
	Count  int    `json:"count,omitempty" doc:"Rules on the router: removed, or left when it failed"`
}

// GateWay is something public that closing shuts and opening brings back.
type GateWay struct {
	Kind string `json:"kind" enum:"tunnel,router,game,join_site,panel"`
	Name string `json:"name,omitempty" doc:"The server"`
	Port int    `json:"port,omitempty"`
}

// GatesView is the emergency button.
type GatesView struct {
	Closed bool       `json:"closed"`
	At     *time.Time `json:"at,omitempty"`
	By     string     `json:"by,omitempty"`
	Steps  []GateStep `json:"steps"`
	Ways   []GateWay  `json:"ways" doc:"What closing shuts, or opening brings back"`
}

type gatesOutput struct{ Body GatesView }

func (s *Server) gatesView(ctx context.Context) (*gatesOutput, error) {
	st := s.d.Gates.State()
	v := GatesView{Closed: st.Closed, At: timeOrNil(st.At), By: st.By, Steps: []GateStep{}, Ways: []GateWay{}}
	for _, x := range st.Steps {
		v.Steps = append(v.Steps, GateStep(x))
	}
	all, err := s.d.Instances.List(ctx)
	if err != nil {
		return nil, err
	}
	ts, err := s.d.Tunnels.Status(ctx)
	if err != nil {
		return nil, err
	}
	for _, in := range all {
		if in.Tunnel && ts.Connected {
			v.Ways = append(v.Ways, GateWay{Kind: "tunnel", Name: in.Name})
		}
		if in.AutoForward {
			v.Ways = append(v.Ways, GateWay{Kind: "router", Name: in.Name})
		}
		for _, p := range in.Ports {
			if p.Public {
				v.Ways = append(v.Ways, GateWay{Kind: "game", Name: in.Name, Port: p.Port})
				break // one line a server
			}
		}
	}
	if j := s.d.JoinSite.Settings(ctx); j.On {
		v.Ways = append(v.Ways, GateWay{Kind: "join_site", Port: j.Port})
	}
	if !s.d.Gate.PanelClosed() {
		v.Ways = append(v.Ways, GateWay{Kind: "panel"})
	}
	return &gatesOutput{Body: v}, nil
}

func (s *Server) registerGates(api huma.API) {
	reg := func(id, method, path, summary, description string, do func(ctx context.Context, by string) error) {
		huma.Register(api, huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary, Description: description,
			Tags: []string{"Safety"}, Security: sessionSecurity, Errors: []int{401, 403, 409},
		}, func(ctx context.Context, _ *struct{}) (*gatesOutput, error) {
			c, err := requireAdmin(ctx)
			if err != nil {
				return nil, err
			}
			if do != nil {
				// Finish even if the browser goes away.
				if err := do(context.WithoutCancel(ctx), c.User.Username); err != nil {
					if errors.Is(err, gates.ErrClosed) || errors.Is(err, gates.ErrOpen) {
						return nil, problem(http.StatusConflict, err)
					}
					return nil, err
				}
			}
			return s.gatesView(ctx)
		})
	}
	reg("getGates", http.MethodGet, "/safety/gates", "Whether everything public is shut off, and what is public", "", nil)
	reg("closeGates", http.MethodPost, "/safety/gates/close", "Shut off everything public at once",
		"Stops tunnels, takes the panel's rules off the router, closes the public join page and blocks players from the internet, also on ports that were opened on the router by hand. Game servers keep running, and the home network and Tailscale keep working. It stays closed after a restart of the machine.",
		func(ctx context.Context, by string) error {
			_, err := s.d.Gates.Close(ctx, by, visitorAddr(ctx))
			if err == nil {
				s.audit(ctx, "gates.closed", "", nil)
			}
			return err
		})
	reg("retryGates", http.MethodPost, "/safety/gates/retry", "Try the steps again that failed", "",
		func(ctx context.Context, _ string) error { _, err := s.d.Gates.Again(ctx); return err })
	reg("openGates", http.MethodPost, "/safety/gates/open", "Bring back exactly what was on before", "",
		func(ctx context.Context, _ string) error {
			err := s.d.Gates.Open(ctx)
			if errors.Is(err, gates.ErrOpen) {
				return err
			}
			if err != nil {
				s.d.Log.Error("the firewall after opening the gates; trying again", "err", err)
			}
			s.audit(ctx, "gates.opened", "", nil)
			return nil
		})
}

// tunnelState tells the network doctor about a server's tunnel.
func tunnelState(ctx context.Context, svc *tunnels.Service, id string) (*network.Tunnel, error) {
	t, err := svc.Server(ctx, id)
	if err != nil || !t.View.Choice.On {
		return nil, err
	}
	out := &network.Tunnel{Problem: t.Problem.Text()}
	for _, p := range t.Ports {
		switch {
		case p.Problem != "" && out.Problem == "":
			out.Problem = p.Problem.Text()
		case p.Address != "":
			out.Ports = append(out.Ports, network.TunnelPort{Name: p.Name, Address: p.Address, Host: p.Host, Port: p.JoinPort})
		case p.Pending:
			out.Waiting = true
		}
	}
	return out, nil
}

// TunnelState is tunnelState for the app's wiring.
func TunnelState(svc func() *tunnels.Service) func(ctx context.Context, id string) (*network.Tunnel, error) {
	return func(ctx context.Context, id string) (*network.Tunnel, error) { return tunnelState(ctx, svc(), id) }
}
