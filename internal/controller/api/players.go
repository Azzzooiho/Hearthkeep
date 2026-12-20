// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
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

// PackView is an add-on pack installed on a server.
type PackView struct {
	ID          string `json:"id" doc:"The pack's UUID"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     string `json:"version" doc:"For display, e.g. 1.0.0"`
	Kind        string `json:"kind" enum:"behavior,resource"`
	Folder      string `json:"folder"`
	Attached    bool   `json:"attached" doc:"Whether the server's world uses it"`
}

func packView(p instances.Pack) PackView {
	v := strings.Trim(string(p.Version), `"`)
	var parts []int
	if json.Unmarshal(p.Version, &parts) == nil {
		s := make([]string, len(parts))
		for i, n := range parts {
			s[i] = strconv.Itoa(n)
		}
		v = strings.Join(s, ".")
	}
	return PackView{ID: p.ID, Name: p.Name, Description: p.Description, Version: v, Kind: p.Kind, Folder: p.Folder, Attached: p.Attached}
}

type packsOutput struct {
	Body struct {
		Packs []PackView `json:"packs" nullable:"false"`
	}
}

type installPacksInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
	Body struct {
		Path   string `json:"path" minLength:"1" maxLength:"4096" doc:"An uploaded .mcpack, .mcaddon or .zip file; removed after installing"`
		Attach bool   `json:"attach" default:"true" doc:"Turn the packs on for the server's world"`
	}
}

type packInput struct {
	ID     string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
	PackID string `path:"pack" pattern:"^[0-9a-fA-F-]{36}$"`
}

type attachPackInput struct {
	ID     string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
	PackID string `path:"pack" pattern:"^[0-9a-fA-F-]{36}$"`
	Body   struct {
		Attached bool `json:"attached"`
	}
}

type packOutput struct{ Body PackView }

func (s *Server) registerPacks(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security = sessionSecurity
		op.Tags = []string{"Packs"}
		return op
	}
	m := func() *instances.Manager { return s.d.Instances }

	huma.Register(api, reg(huma.Operation{
		OperationID: "listPacks", Method: http.MethodGet, Path: "/instances/{id}/packs",
		Summary: "List add-on packs (Bedrock)", Description: "The game's own packs are not listed.",
		Errors: []int{401, 403, 404, 422, 502},
	}), func(ctx context.Context, in *idPath) (*packsOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		list, err := m().Packs(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		out := &packsOutput{}
		out.Body.Packs = make([]PackView, len(list))
		for i, p := range list {
			out.Body.Packs[i] = packView(p)
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "installPacks", Method: http.MethodPost, Path: "/instances/{id}/packs",
		Summary:     "Install the packs in an uploaded file",
		Description: "Upload the file with the file manager first (for example to .hearthkeep/uploads/). A pack that is already installed is replaced. Restart the server to use them.",
		Errors:      []int{401, 403, 404, 409, 422, 502},
	}), func(ctx context.Context, in *installPacksInput) (*packsOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		list, err := m().InstallPacks(ctx, in.ID, in.Body.Path, in.Body.Attach)
		if err != nil {
			return nil, s.instErr(err)
		}
		out := &packsOutput{}
		out.Body.Packs = make([]PackView, len(list))
		names := make([]string, len(list))
		for i, p := range list {
			out.Body.Packs[i] = packView(p)
			names[i] = p.Name
		}
		s.audit(ctx, "instance.packs.install", "instance:"+in.ID, map[string]any{"packs": names})
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "attachPack", Method: http.MethodPut, Path: "/instances/{id}/packs/{pack}/attached",
		Summary: "Turn a pack on or off for the world", Description: "Restart the server for the change to take effect.",
		Errors: []int{401, 403, 404, 422, 502},
	}), func(ctx context.Context, in *attachPackInput) (*packOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		p, err := m().SetPackAttached(ctx, in.ID, in.PackID, in.Body.Attached)
		if err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "instance.packs.attach", "instance:"+in.ID, map[string]any{"pack": p.Name, "attached": in.Body.Attached})
		return &packOutput{Body: packView(p)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deletePack", Method: http.MethodDelete, Path: "/instances/{id}/packs/{pack}", DefaultStatus: http.StatusNoContent,
		Summary: "Remove a pack", Errors: []int{401, 403, 404, 422, 502},
	}), func(ctx context.Context, in *packInput) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.FilesWrite); err != nil {
			return nil, err
		}
		if err := m().DeletePack(ctx, in.ID, in.PackID); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "instance.packs.delete", "instance:"+in.ID, map[string]any{"pack": in.PackID})
		return nil, nil
	})
}
