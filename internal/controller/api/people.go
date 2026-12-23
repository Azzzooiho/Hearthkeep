// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
)

// PersonView is someone who played on the server or is on one of its lists.
type PersonView struct {
	Name        string     `json:"name"`
	AccountID   string     `json:"accountId,omitempty" doc:"The game's ID for the account, when known"`
	Online      bool       `json:"online"`
	PlaySeconds int64      `json:"playSeconds" doc:"Time played since the panel started counting"`
	FirstSeen   *time.Time `json:"firstSeen,omitempty" doc:"Missing for someone who never joined"`
	LastSeen    *time.Time `json:"lastSeen,omitempty"`
	Allowed     bool       `json:"allowed" doc:"On the whitelist"`
	Operator    bool       `json:"operator"`
	Banned      bool       `json:"banned"`
}

// PeopleView is what the Players page shows.
type PeopleView struct {
	Players      []PersonView `json:"players"`
	Online       int          `json:"online"`
	Max          int          `json:"max"`
	KnowsNames   bool         `json:"knowsNames" doc:"False for games that only tell how many players are online"`
	KnowsBans    bool         `json:"knowsBans" doc:"False when the panel cannot see who is banned"`
	Actions      []string     `json:"actions" doc:"What can be done to a player: kick, ban, unban, op, deop, allow, disallow"`
	HasAllowlist bool         `json:"hasAllowlist"`
	AllowlistOn  bool         `json:"allowlistOn" doc:"Whether only players on the whitelist can join"`
	Editions     []string     `json:"editions" doc:"Whose names the whitelist takes: java, bedrock"`
}

// BridgeView says whether Bedrock players can join a Java server.
type BridgeView struct {
	Supported bool             `json:"supported" doc:"Whether this server type can do it"`
	Enabled   bool             `json:"enabled"`
	Ports     []BridgePortView `json:"ports" doc:"What Bedrock players connect to"`
	Addons    []string         `json:"addons" doc:"The add-ons that do it"`
	Missing   []string         `json:"missing" doc:"Add-ons that were removed or turned off by hand"`
	Flavors   []string         `json:"flavors" doc:"Server types that can do it; empty when the game never can"`
}

// BridgePortView is a port Bedrock players use.
type BridgePortView struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol" enum:"tcp,udp"`
}

type peopleOutput struct{ Body PeopleView }

type bridgeOutput struct{ Body BridgeView }

func (s *Server) peopleView(ctx context.Context, id string) (*peopleOutput, error) {
	p, err := s.d.Instances.People(ctx, id)
	if err != nil {
		return nil, s.instErr(err)
	}
	out := &peopleOutput{Body: PeopleView{
		Players: make([]PersonView, len(p.Players)), Online: p.Online, Max: p.Max, KnowsNames: p.Names, KnowsBans: p.KnowsBans,
		Actions: p.Actions, HasAllowlist: p.HasAllowlist, AllowlistOn: p.AllowlistOn, Editions: p.Editions,
	}}
	for i, x := range p.Players {
		out.Body.Players[i] = PersonView{
			Name: x.Name, AccountID: x.AccountID, Online: x.Online, PlaySeconds: int64(x.PlayTime / time.Second),
			FirstSeen: timeOrNil(x.FirstSeen), LastSeen: timeOrNil(x.LastSeen), Allowed: x.Allowed, Operator: x.Operator, Banned: x.IsBanned,
		}
	}
	return out, nil
}

func (s *Server) registerPeople(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security, op.Tags = sessionSecurity, []string{"Players"}
		return op
	}
	m := s.d.Instances

	huma.Register(api, reg(huma.Operation{
		OperationID: "getInstancePeople", Method: http.MethodGet, Path: "/instances/{id}/people",
		Summary: "Everyone who played on the server or is on one of its lists", Errors: []int{401, 403, 404, 422, 502},
	}), func(ctx context.Context, in *idPath) (*peopleOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		return s.peopleView(ctx, in.ID)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "instancePlayerAction", Method: http.MethodPost, Path: "/instances/{id}/people/action",
		Summary:     "Kick, ban, make operator or put on the whitelist",
		Description: "Needs the console permission; allow and disallow also work with the settings permission.",
		Errors:      []int{401, 403, 404, 409, 422, 502},
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			Action    string `json:"action" enum:"kick,ban,unban,op,deop,allow,disallow"`
			Name      string `json:"name" minLength:"1" maxLength:"64"`
			AccountID string `json:"accountId,omitempty" maxLength:"64"`
			Edition   string `json:"edition,omitempty" enum:"java,bedrock" doc:"For allow: whose name it is"`
		}
	}) (*struct {
		Body struct {
			Reply string `json:"reply,omitempty" doc:"What the server answered, if it did"`
		}
	}, error) {
		_, _, err := s.authorize(ctx, in.ID, rbac.ConsoleWrite)
		if err != nil && (in.Body.Action == instances.ActionAllow || in.Body.Action == instances.ActionDisallow) {
			_, _, err = s.authorize(ctx, in.ID, rbac.Settings)
		}
		if err != nil {
			return nil, err
		}
		reply, err := m.PlayerAction(ctx, in.ID, instances.PlayerRequest{
			Action: in.Body.Action, Name: in.Body.Name, AccountID: in.Body.AccountID, Edition: in.Body.Edition,
		})
		if err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "player."+in.Body.Action, "instance:"+in.ID, map[string]any{"player": in.Body.Name})
		out := &struct {
			Body struct {
				Reply string `json:"reply,omitempty" doc:"What the server answered, if it did"`
			}
		}{}
		out.Body.Reply = reply
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "checkPlayerName", Method: http.MethodGet, Path: "/instances/{id}/people/lookup",
		Summary:     "Check that a player name exists",
		Description: "Asks Mojang (Java) or GeyserMC (Xbox gamertags). GeyserMC only knows people who have used Geyser before.",
		Errors:      []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *struct {
		ID      string `path:"id"`
		Edition string `query:"edition" enum:"java,bedrock" required:"true"`
		Name    string `query:"name" minLength:"1" maxLength:"64" required:"true"`
	}) (*struct {
		Body struct {
			Status string `json:"status" enum:"found,unknown,invalid,unchecked" doc:"unchecked: the site did not answer"`
			Name   string `json:"name" doc:"Spelled as the account has it, when found"`
		}
	}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.ConsoleWrite); err != nil {
			if _, _, err := s.authorize(ctx, in.ID, rbac.Settings); err != nil {
				return nil, err
			}
		}
		c := m.CheckName(ctx, in.Edition, in.Name)
		out := &struct {
			Body struct {
				Status string `json:"status" enum:"found,unknown,invalid,unchecked" doc:"unchecked: the site did not answer"`
				Name   string `json:"name" doc:"Spelled as the account has it, when found"`
			}
		}{}
		out.Body.Status, out.Body.Name = c.Status, c.Name
		return out, nil
	})

	bridge := func(ctx context.Context, id string) (*bridgeOutput, error) {
		b, err := m.Bridge(ctx, id)
		if err != nil {
			return nil, s.modErr(err)
		}
		nn := func(l []string) []string { return append([]string{}, l...) }
		ports := make([]BridgePortView, len(b.Ports))
		for i, p := range b.Ports {
			ports[i] = BridgePortView{Port: p.Port, Protocol: p.Protocol}
		}
		return &bridgeOutput{Body: BridgeView{Supported: b.Supported, Enabled: b.Enabled, Ports: ports,
			Addons: nn(b.Names), Missing: nn(b.Missing), Flavors: nn(b.Flavors)}}, nil
	}

	huma.Register(api, reg(huma.Operation{
		OperationID: "getBridge", Method: http.MethodGet, Path: "/instances/{id}/bridge",
		Summary: "Whether Bedrock players can join this Java server", Errors: []int{401, 403, 404, 502},
	}), func(ctx context.Context, in *idPath) (*bridgeOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		return bridge(ctx, in.ID)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "setBridge", Method: http.MethodPut, Path: "/instances/{id}/bridge",
		Summary:     "Let Bedrock players join, or stop doing so",
		Description: "Installs or removes Geyser and Floodgate and gives the server a TCP and a UDP port for them. The server must be stopped. Needs the settings and files permissions.",
		Errors:      []int{401, 403, 404, 409, 422, 502},
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			Enabled bool `json:"enabled"`
		}
	}) (*bridgeOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.Settings)
		if err != nil {
			return nil, err
		}
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		// Finish even if the browser goes away half-way.
		if err := m.SetBridge(context.WithoutCancel(ctx), in.ID, in.Body.Enabled, cur.User.Username); err != nil {
			return nil, s.modErr(err)
		}
		s.audit(ctx, "instance.bridge", "instance:"+in.ID, map[string]any{"enabled": in.Body.Enabled})
		return bridge(ctx, in.ID)
	})
}
