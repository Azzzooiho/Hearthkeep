// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
)

// GameruleView is a game rule and its value. Yes/no rules use enabled,
// others number.
type GameruleView struct {
	Name           string `json:"name" doc:"The game's own name, which differs between versions"`
	Group          string `json:"group" enum:"players,mobs,world,drops,chat,other"`
	Words          string `json:"words,omitempty" doc:"Which description fits the rule; absent when the panel has none"`
	Enabled        *bool  `json:"enabled,omitempty"`
	Number         *int64 `json:"number,omitempty"`
	DefaultEnabled *bool  `json:"defaultEnabled,omitempty" doc:"Absent for a rule the panel does not know"`
	DefaultNumber  *int64 `json:"defaultNumber,omitempty"`
	Waiting        bool   `json:"waiting" doc:"Used from the next start on"`
}

// GameruleSetView is the rules of one dimension.
type GameruleSetView struct {
	Dimension string         `json:"dimension" doc:"Empty when the whole world shares its rules"`
	Rules     []GameruleView `json:"rules"`
}

type gamerulesOutput struct {
	Body struct {
		World string            `json:"world" doc:"Folder of the world in use"`
		Sets  []GameruleSetView `json:"sets" doc:"Empty before the server has made its world"`
	}
}

type gamerulesInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Changes []GameruleChange `json:"changes" minItems:"1" maxItems:"400"`
	}
}

// GameruleChange sets one rule to enabled or number.
type GameruleChange struct {
	Dimension string `json:"dimension,omitempty" maxLength:"100"`
	Rule      string `json:"rule" minLength:"1" maxLength:"100"`
	Enabled   *bool  `json:"enabled,omitempty"`
	Number    *int64 `json:"number,omitempty"`
}

func ruleView(v any) (b *bool, n *int64) {
	switch v := v.(type) {
	case bool:
		return &v, nil
	case int64:
		return nil, &v
	}
	return nil, nil
}

func (s *Server) gamerulesNow(ctx context.Context, id string) (*gamerulesOutput, error) {
	g, err := s.d.Instances.Gamerules(ctx, id)
	if err != nil {
		return nil, s.instErr(err)
	}
	out := &gamerulesOutput{}
	out.Body.World, out.Body.Sets = g.World, []GameruleSetView{}
	for _, set := range g.Sets {
		v := GameruleSetView{Dimension: set.Dimension, Rules: make([]GameruleView, 0, len(set.Rules))}
		for _, r := range set.Rules {
			rv := GameruleView{Name: r.Name, Group: r.Group, Words: r.Words, Waiting: r.Waiting}
			rv.Enabled, rv.Number = ruleView(r.Value)
			rv.DefaultEnabled, rv.DefaultNumber = ruleView(r.Default)
			v.Rules = append(v.Rules, rv)
		}
		out.Body.Sets = append(out.Body.Sets, v)
	}
	return out, nil
}

func (s *Server) registerGamerules(api huma.API) {
	tags := []string{"Instances"}
	huma.Register(api, huma.Operation{
		OperationID: "getGamerules", Method: http.MethodGet, Path: "/instances/{id}/gamerules", Tags: tags, Security: sessionSecurity,
		Summary: "Minecraft's game rules in the world in use", Errors: []int{401, 403, 404, 422},
	}, func(ctx context.Context, in *idPath) (*gamerulesOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Gamerules); err != nil {
			return nil, err
		}
		return s.gamerulesNow(ctx, in.ID)
	})
	huma.Register(api, huma.Operation{
		OperationID: "setGamerules", Method: http.MethodPut, Path: "/instances/{id}/gamerules", Tags: tags, Security: sessionSecurity,
		Summary:     "Change game rules",
		Description: "A running server uses them at once, others from their next start on.",
		Errors:      []int{401, 403, 404, 409, 422, 502},
	}, func(ctx context.Context, in *gamerulesInput) (*gamerulesOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Gamerules); err != nil {
			return nil, err
		}
		edits := make([]instances.GameruleEdit, 0, len(in.Body.Changes))
		var names []string
		for _, c := range in.Body.Changes {
			e := instances.GameruleEdit{Dimension: c.Dimension, Rule: c.Rule}
			switch {
			case c.Enabled != nil:
				e.Value = *c.Enabled
			case c.Number != nil:
				e.Value = *c.Number
			}
			edits = append(edits, e)
			if !slices.Contains(names, c.Rule) {
				names = append(names, c.Rule)
			}
		}
		if err := s.d.Instances.SetGamerules(ctx, in.ID, edits); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "gamerules.change", "instance:"+in.ID, map[string]any{"rules": names})
		return s.gamerulesNow(ctx, in.ID)
	})
}
