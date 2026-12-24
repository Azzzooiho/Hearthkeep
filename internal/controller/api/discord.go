// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/discord"
)

// DiscordView is how messages to Discord are set up. The link is a secret
// and never shown again.
type DiscordView struct {
	Connected    bool       `json:"connected"`
	JoinRequests bool       `json:"joinRequests" doc:"Say when someone asks to join"`
	Crashes      bool       `json:"crashes" doc:"Say when a server crashes"`
	Backups      bool       `json:"backups" doc:"Say when a backup or its copy fails"`
	Problem      string     `json:"problem,omitempty" doc:"Why the last message could not be sent"`
	SentAt       *time.Time `json:"sentAt,omitempty" doc:"When the last message was sent since the panel started"`
}

type discordOutput struct{ Body DiscordView }

func (s *Server) discordView(ctx context.Context) (*discordOutput, error) {
	v, err := s.d.Discord.View(ctx)
	if err != nil {
		return nil, err
	}
	out := &discordOutput{DiscordView{Connected: v.Set, JoinRequests: true, Crashes: true, Backups: true}}
	for _, k := range v.Off {
		switch k {
		case discord.JoinRequests:
			out.Body.JoinRequests = false
		case discord.Crashes:
			out.Body.Crashes = false
		case discord.Backups:
			out.Body.Backups = false
		}
	}
	if v.Problem != nil {
		out.Body.Problem = v.Problem.Error()
	}
	if !v.SentAt.IsZero() {
		out.Body.SentAt = &v.SentAt
	}
	return out, nil
}

func (s *Server) registerDiscord(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security = sessionSecurity
		op.Tags = []string{"Messages"}
		return op
	}

	huma.Register(api, reg(huma.Operation{
		OperationID: "getDiscord", Method: http.MethodGet, Path: "/messages/discord",
		Summary: "Show how messages to Discord are set up", Errors: []int{401, 403},
	}), func(ctx context.Context, _ *struct{}) (*discordOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		return s.discordView(ctx)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "connectDiscord", Method: http.MethodPut, Path: "/messages/discord/link",
		Summary: "Connect a Discord channel", Description: "Sends a first message; the link is saved only when that worked.",
		Errors: []int{401, 403, 422, 502},
	}), func(ctx context.Context, in *struct {
		Body struct {
			Link string `json:"link" minLength:"1" maxLength:"500" doc:"The channel's webhook link"`
		}
	}) (*discordOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if _, err := discord.ParseLink(in.Body.Link); err != nil {
			return nil, problem(http.StatusUnprocessableEntity, err)
		}
		if err := s.d.Discord.Set(ctx, in.Body.Link); err != nil {
			return nil, problem(http.StatusBadGateway, err)
		}
		s.audit(ctx, "messages.discord_connect", "", nil)
		return s.discordView(ctx)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "disconnectDiscord", Method: http.MethodDelete, Path: "/messages/discord/link",
		Summary: "Forget the Discord link", Errors: []int{401, 403},
	}), func(ctx context.Context, _ *struct{}) (*discordOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if err := s.d.Discord.Remove(ctx); err != nil {
			return nil, err
		}
		s.audit(ctx, "messages.discord_disconnect", "", nil)
		return s.discordView(ctx)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "setDiscord", Method: http.MethodPut, Path: "/messages/discord",
		Summary: "Choose which messages are sent", Errors: []int{401, 403},
	}), func(ctx context.Context, in *struct {
		Body struct {
			JoinRequests bool `json:"joinRequests"`
			Crashes      bool `json:"crashes"`
			Backups      bool `json:"backups"`
		}
	}) (*discordOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		off := []string{}
		for _, k := range []struct {
			kind string
			on   bool
		}{{discord.JoinRequests, in.Body.JoinRequests}, {discord.Crashes, in.Body.Crashes}, {discord.Backups, in.Body.Backups}} {
			if !k.on {
				off = append(off, k.kind)
			}
		}
		if err := s.d.Discord.SetOff(ctx, off); err != nil {
			return nil, err
		}
		s.audit(ctx, "messages.discord_settings", "", map[string]any{"off": off})
		return s.discordView(ctx)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "testDiscord", Method: http.MethodPost, Path: "/messages/discord/test",
		Summary: "Send a test message", Errors: []int{401, 403, 409, 502},
	}), func(ctx context.Context, _ *struct{}) (*discordOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if err := s.d.Discord.Test(ctx); err != nil {
			return nil, problem(http.StatusBadGateway, err)
		}
		return s.discordView(ctx)
	})
}
