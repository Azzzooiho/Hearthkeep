// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/free-amp/internal/controller/instances"
	"github.com/azzzooiho/free-amp/internal/controller/rbac"
)

// SeenPlayerView is a player who has joined the server.
type SeenPlayerView struct {
	Name      string    `json:"name"`
	AccountID string    `json:"accountId" doc:"The game's account ID (Bedrock: XUID); empty when the game does not say"`
	FirstSeen time.Time `json:"firstSeen"`
	LastSeen  time.Time `json:"lastSeen"`
}

// AccessView is a server's allow list and permissions.
type AccessView struct {
	Allowlist   []instances.AllowEntry      `json:"allowlist" nullable:"false"`
	Permissions []instances.PermissionEntry `json:"permissions" nullable:"false"`
	Levels      []string                    `json:"levels" doc:"Permission levels, lowest first" nullable:"false"`
	Seen        []SeenPlayerView            `json:"seen" doc:"Players who joined, most recent first" nullable:"false"`
}

type accessOutput struct{ Body AccessView }

type allowlistInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
	Body struct {
		Entries []instances.AllowEntry `json:"entries" maxItems:"1000"`
	}
}

type permissionsInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
	Body struct {
		Entries []instances.PermissionEntry `json:"entries" maxItems:"1000"`
	}
}

func (s *Server) registerAccess(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security = sessionSecurity
		op.Tags = []string{"Players"}
		return op
	}
	m := func() *instances.Manager { return s.d.Instances }
	view := func(ctx context.Context, id string) (*accessOutput, error) {
		inst, err := m().Get(ctx, id)
		if err != nil {
			return nil, s.instErr(err)
		}
		t, err := m().Template(inst)
		if err != nil {
			return nil, s.instErr(err)
		}
		a, err := m().Access(ctx, id)
		if err != nil {
			return nil, s.instErr(err)
		}
		out := &accessOutput{Body: AccessView{Allowlist: a.Allowlist, Permissions: a.Permissions, Levels: []string{}, Seen: []SeenPlayerView{}}}
		if t.Access != nil && t.Access.Levels != nil {
			out.Body.Levels = t.Access.Levels
		}
		for _, p := range a.Seen {
			out.Body.Seen = append(out.Body.Seen, SeenPlayerView{Name: p.Name, AccountID: p.AccountID, FirstSeen: p.FirstSeen, LastSeen: p.LastSeen})
		}
		return out, nil
	}

	huma.Register(api, reg(huma.Operation{
		OperationID: "getInstanceAccess", Method: http.MethodGet, Path: "/instances/{id}/access",
		Summary: "The allow list, permissions and players seen", Errors: []int{401, 403, 404, 422, 502},
	}), func(ctx context.Context, in *idPath) (*accessOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		return view(ctx, in.ID)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "setInstanceAllowlist", Method: http.MethodPut, Path: "/instances/{id}/access/allowlist",
		Summary:     "Replace the allow list",
		Description: "A running server is told to read the list again. Turn the list on in the server's settings for it to take effect.",
		Errors:      []int{401, 403, 404, 422, 502},
	}), func(ctx context.Context, in *allowlistInput) (*accessOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Settings); err != nil {
			return nil, err
		}
		if in.Body.Entries == nil {
			in.Body.Entries = []instances.AllowEntry{}
		}
		if err := m().SetAllowlist(ctx, in.ID, in.Body.Entries); err != nil {
			return nil, s.instErr(err)
		}
		names := make([]string, len(in.Body.Entries))
		for i, e := range in.Body.Entries {
			names[i] = e.Name
		}
		s.audit(ctx, "instance.allowlist", "instance:"+in.ID, map[string]any{"players": names})
		return view(ctx, in.ID)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "setInstancePermissions", Method: http.MethodPut, Path: "/instances/{id}/access/permissions",
		Summary:     "Replace the player permissions",
		Description: "Players are identified by account ID, which the server learns when they first join.",
		Errors:      []int{401, 403, 404, 422, 502},
	}), func(ctx context.Context, in *permissionsInput) (*accessOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Settings); err != nil {
			return nil, err
		}
		if in.Body.Entries == nil {
			in.Body.Entries = []instances.PermissionEntry{}
		}
		if err := m().SetPermissions(ctx, in.ID, in.Body.Entries); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "instance.permissions", "instance:"+in.ID, map[string]any{"entries": in.Body.Entries})
		return view(ctx, in.ID)
	})
}
