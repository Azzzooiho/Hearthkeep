// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/httpx"
	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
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

// JoinGuideView is one way to connect.
type JoinGuideView struct {
	Title   string   `json:"title"`
	Address string   `json:"address,omitempty" doc:"What players type; empty when host and port are apart or the server is searched by name"`
	Host    string   `json:"host,omitempty"`
	Port    int      `json:"port,omitempty"`
	Steps   []string `json:"steps"`
}

// JoinView is a server's "How to join" page and its settings.
type JoinView struct {
	Name      string          `json:"name"`
	Game      string          `json:"game"`
	Guides    []JoinGuideView `json:"guides"`
	Password  bool            `json:"password" doc:"The server asks for a password; it is never shown"`
	Place     string          `json:"place" enum:"home,internet,tailscale" doc:"Which address the page shows"`
	Places    []string        `json:"places" doc:"The addresses this machine has"`
	Available bool            `json:"available" doc:"False when the chosen address is not known"`
	Token     string          `json:"token,omitempty" doc:"The link is <panel>/join/<token>; empty while it is off"`
}

// PublicJoinView is what someone with the link sees.
type PublicJoinView struct {
	Name      string          `json:"name"`
	Game      string          `json:"game"`
	Guides    []JoinGuideView `json:"guides"`
	Available bool            `json:"available"`
}

type peopleOutput struct{ Body PeopleView }

type bridgeOutput struct{ Body BridgeView }

type joinOutput struct{ Body JoinView }

var errBadJoinLink = huma.Error404NotFound("This link does not work any more. Ask the owner of the server for a new one.")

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

// joinView fills in the page for a server.
func (s *Server) joinView(ctx context.Context, in store.Instance, page store.JoinPage) (JoinView, error) {
	v := JoinView{Name: in.Name, Game: in.TemplateID, Guides: []JoinGuideView{}, Place: page.Place, Places: []string{}, Token: page.Token}
	if t, ok := s.d.Instances.Templates().Get(in.TemplateID); ok {
		v.Game = t.Name
	}
	a := s.d.Network.Addresses(ctx)
	host := ""
	for _, h := range [][2]string{{"home", a.Home}, {"internet", a.Internet}, {"tailscale", a.Tailscale}} {
		if h[1] == "" {
			continue
		}
		v.Places = append(v.Places, h[0])
		if h[0] == page.Place {
			host = h[1]
		}
	}
	if host == "" {
		return v, nil
	}
	v.Available = true
	guides, password, err := s.d.Instances.JoinGuides(ctx, in.ID, host)
	if err != nil {
		return v, s.instErr(err)
	}
	v.Password = password
	for _, g := range guides {
		v.Guides = append(v.Guides, JoinGuideView(g))
	}
	return v, nil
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

	join := func(ctx context.Context, id string) (*joinOutput, error) {
		inst, err := m.Get(ctx, id)
		if err != nil {
			return nil, s.instErr(err)
		}
		page, err := s.d.Store.JoinPage(ctx, id)
		if err != nil {
			return nil, err
		}
		v, err := s.joinView(ctx, inst, page)
		return &joinOutput{Body: v}, err
	}

	huma.Register(api, reg(huma.Operation{
		OperationID: "getJoinPage", Method: http.MethodGet, Path: "/instances/{id}/join",
		Summary: "How players connect, and the link to share", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *idPath) (*joinOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		return join(ctx, in.ID)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "setJoinPage", Method: http.MethodPut, Path: "/instances/{id}/join",
		Summary:     "Choose the address to show and turn the link on or off",
		Description: "Turning the link off makes it stop working for good; turning it on again makes a new one.",
		Errors:      []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			Place string `json:"place" enum:"home,internet,tailscale"`
			Link  bool   `json:"link"`
		}
	}) (*joinOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Settings); err != nil {
			return nil, err
		}
		if _, err := m.Get(ctx, in.ID); err != nil {
			return nil, s.instErr(err)
		}
		page, err := s.d.Store.JoinPage(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		page.Place = in.Body.Place
		switch {
		case !in.Body.Link:
			page.Token = ""
		case page.Token == "":
			b := make([]byte, 18)
			if _, err := rand.Read(b); err != nil {
				return nil, err
			}
			page.Token = base64.RawURLEncoding.EncodeToString(b)
		}
		if err := s.d.Store.SetJoinPage(ctx, page); err != nil {
			return nil, err
		}
		s.audit(ctx, "instance.join_page", "instance:"+in.ID, map[string]any{"place": page.Place, "link": in.Body.Link})
		return join(ctx, in.ID)
	})

	// Opening the link needs no account.
	huma.Register(api, huma.Operation{
		OperationID: "openJoinPage", Method: http.MethodGet, Path: "/join/{token}",
		Summary: "The page players see", Description: "Shows only the server's name, address and steps.",
		Tags: []string{"Players"}, Errors: []int{404, 429},
	}, func(ctx context.Context, in *struct {
		Token string `path:"token" pattern:"^[A-Za-z0-9_-]{20,100}$"`
	}) (*struct{ Body PublicJoinView }, error) {
		// Its own allowance: opening the page must not use up sign-in tries.
		key := "join:" + httpx.Info(ctx).IP
		if ok, wait := s.d.Limiter.Allow(key, key); !ok {
			return nil, tooMany(wait)
		}
		page, err := s.d.Store.JoinPageByToken(ctx, in.Token)
		if errors.Is(err, store.ErrNotFound) {
			s.d.Limiter.Failure(key)
			return nil, errBadJoinLink
		}
		if err != nil {
			return nil, err
		}
		inst, err := m.Get(ctx, page.InstanceID)
		if err != nil {
			return nil, errBadJoinLink
		}
		v, err := s.joinView(ctx, inst, page)
		if err != nil {
			return nil, err
		}
		return &struct{ Body PublicJoinView }{PublicJoinView{Name: v.Name, Game: v.Game, Guides: v.Guides, Available: v.Available}}, nil
	})
}
