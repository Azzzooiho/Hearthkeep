// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
	"github.com/azzzooiho/hearthkeep/internal/controller/httpx"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Invite links last a week unless the admin picks otherwise.
const (
	inviteDefaultHours = 7 * 24
	inviteMaxHours     = 30 * 24
)

// RoleView is a named set of permissions.
type RoleView struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	Builtin     bool     `json:"builtin" doc:"Built-in roles cannot be changed or deleted."`
	Grants      int      `json:"grants" doc:"How many grants use the role."`
}

func roleView(r store.Role) RoleView {
	ps := r.Permissions
	if ps == nil {
		ps = []string{}
	}
	return RoleView{ID: r.ID, Name: r.Name, Description: r.Description, Permissions: ps, Builtin: r.Builtin, Grants: r.Grants}
}

// GrantView gives a user a role on one server, or on all servers when
// instanceId is empty.
type GrantView struct {
	ID           int64    `json:"id"`
	UserID       int64    `json:"userId"`
	Username     string   `json:"username"`
	RoleID       int64    `json:"roleId"`
	RoleName     string   `json:"roleName"`
	Permissions  []string `json:"permissions"`
	InstanceID   string   `json:"instanceId,omitempty" doc:"Empty for a grant on all servers."`
	InstanceName string   `json:"instanceName,omitempty"`
}

func grantView(g store.GrantRow) GrantView {
	ps := g.Permissions
	if ps == nil {
		ps = []string{}
	}
	return GrantView{
		ID: g.ID, UserID: g.UserID, Username: g.Username, RoleID: g.RoleID, RoleName: g.RoleName,
		Permissions: ps, InstanceID: g.InstanceID, InstanceName: g.InstanceName,
	}
}

func grantViews(gs []store.GrantRow) []GrantView {
	out := make([]GrantView, 0, len(gs))
	for _, g := range gs {
		out = append(out, grantView(g))
	}
	return out
}

// AccountView is a user as an administrator sees it.
type AccountView struct {
	ID        int64       `json:"id"`
	Username  string      `json:"username"`
	IsAdmin   bool        `json:"isAdmin"`
	Disabled  bool        `json:"disabled"`
	TwoFactor bool        `json:"twoFactor" doc:"Two-step login is on."`
	CreatedAt time.Time   `json:"createdAt"`
	Grants    []GrantView `json:"grants"`
}

// InviteView is an invitation link. The link itself is only shown once,
// when it is created.
type InviteView struct {
	ID           int64      `json:"id"`
	Note         string     `json:"note"`
	RoleID       *int64     `json:"roleId,omitempty"`
	RoleName     string     `json:"roleName,omitempty"`
	InstanceID   string     `json:"instanceId,omitempty"`
	InstanceName string     `json:"instanceName,omitempty"`
	CreatedBy    string     `json:"createdBy"`
	CreatedAt    time.Time  `json:"createdAt"`
	ExpiresAt    time.Time  `json:"expiresAt"`
	UsedAt       *time.Time `json:"usedAt,omitempty"`
	UsedBy       string     `json:"usedBy,omitempty"`
	Status       string     `json:"status" enum:"open,used,expired"`
}

func inviteView(v store.Invite, now time.Time) InviteView {
	st := "open"
	switch {
	case v.UsedAt != nil:
		st = "used"
	case !now.Before(v.ExpiresAt):
		st = "expired"
	}
	return InviteView{
		ID: v.ID, Note: v.Note, RoleID: v.RoleID, RoleName: v.RoleName, InstanceID: v.InstanceID,
		InstanceName: v.InstanceName, CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt, ExpiresAt: v.ExpiresAt,
		UsedAt: v.UsedAt, UsedBy: v.UsedBy, Status: st,
	}
}

func inviteHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

type userIDPath struct {
	UserID int64 `path:"userId" minimum:"1"`
}

type roleIDPath struct {
	RoleID int64 `path:"roleId" minimum:"1"`
}

type roleBody struct {
	Name        string   `json:"name" minLength:"1" maxLength:"40"`
	Description string   `json:"description,omitempty" maxLength:"200"`
	Permissions []string `json:"permissions" maxItems:"32" uniqueItems:"true"`
}

type tokenPath struct {
	Token string `path:"token" pattern:"^[A-Za-z0-9_-]{20,100}$"`
}

// validateRole checks a role's name and permissions.
func validateRole(b *roleBody) error {
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" {
		return huma.Error422UnprocessableEntity("the role needs a name")
	}
	for _, p := range b.Permissions {
		if !rbac.Known(rbac.Perm(p)) {
			return problem(422, say.Errorf("unknown permission %q", p))
		}
	}
	if b.Permissions == nil {
		b.Permissions = []string{}
	}
	return nil
}

// accessErr maps store errors from the access endpoints.
func accessErr(err error, what string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrNotFound):
		return problem(404, say.Errorf("%s was not found", what))
	case errors.Is(err, store.ErrConflict):
		return problem(409, say.Errorf("%s already exists", what))
	}
	return err
}

func (s *Server) accounts(ctx context.Context) ([]AccountView, error) {
	us, err := s.d.Store.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	gs, err := s.d.Store.AllGrants(ctx)
	if err != nil {
		return nil, err
	}
	by := map[int64][]GrantView{}
	for _, g := range gs {
		by[g.UserID] = append(by[g.UserID], grantView(g))
	}
	out := make([]AccountView, 0, len(us))
	for _, u := range us {
		a := AccountView{ID: u.ID, Username: u.Username, IsAdmin: u.IsAdmin, Disabled: u.Disabled, TwoFactor: u.TwoFactor, CreatedAt: u.CreatedAt, Grants: by[u.ID]}
		if a.Grants == nil {
			a.Grants = []GrantView{}
		}
		out = append(out, a)
	}
	return out, nil
}

func (s *Server) account(ctx context.Context, id int64) (AccountView, error) {
	all, err := s.accounts(ctx)
	if err != nil {
		return AccountView{}, err
	}
	for _, a := range all {
		if a.ID == id {
			return a, nil
		}
	}
	return AccountView{}, huma.Error404NotFound("user not found")
}

func (s *Server) registerUsers(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security = sessionSecurity
		op.Tags = []string{"Users"}
		return op
	}

	// ---- permissions and roles ----

	huma.Register(api, reg(huma.Operation{
		OperationID: "listPermissions", Method: http.MethodGet, Path: "/permissions",
		Summary: "List the permissions a role can hold", Errors: []int{401},
	}), func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Permissions []rbac.Info `json:"permissions"`
		}
	}, error) {
		if _, err := requireUser(ctx); err != nil {
			return nil, err
		}
		out := &struct {
			Body struct {
				Permissions []rbac.Info `json:"permissions"`
			}
		}{}
		out.Body.Permissions = rbac.All
		return out, nil
	})

	type rolesOut struct {
		Body struct {
			Roles []RoleView `json:"roles"`
		}
	}
	huma.Register(api, reg(huma.Operation{
		OperationID: "listRoles", Method: http.MethodGet, Path: "/roles",
		Summary: "List roles", Errors: []int{401, 403},
	}), func(ctx context.Context, _ *struct{}) (*rolesOut, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		rs, err := s.d.Store.ListRoles(ctx)
		if err != nil {
			return nil, err
		}
		out := &rolesOut{}
		out.Body.Roles = make([]RoleView, 0, len(rs))
		for _, r := range rs {
			out.Body.Roles = append(out.Body.Roles, roleView(r))
		}
		return out, nil
	})

	type roleOut struct{ Body RoleView }
	huma.Register(api, reg(huma.Operation{
		OperationID: "createRole", Method: http.MethodPost, Path: "/roles", DefaultStatus: http.StatusCreated,
		Summary: "Create a role", Errors: []int{401, 403, 409, 422},
	}), func(ctx context.Context, in *struct{ Body roleBody }) (*roleOut, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if err := validateRole(&in.Body); err != nil {
			return nil, err
		}
		r, err := s.d.Store.CreateRole(ctx, in.Body.Name, in.Body.Description, in.Body.Permissions)
		if err != nil {
			return nil, accessErr(err, "a role with this name")
		}
		s.audit(ctx, "role.create", "role:"+strconv.FormatInt(r.ID, 10), map[string]any{"name": r.Name, "permissions": r.Permissions})
		return &roleOut{Body: roleView(r)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "updateRole", Method: http.MethodPut, Path: "/roles/{roleId}",
		Summary:     "Change a role",
		Description: "Takes effect at once for everyone who has the role. Built-in roles cannot be changed.",
		Errors:      []int{401, 403, 404, 409, 422},
	}), func(ctx context.Context, in *struct {
		RoleID int64 `path:"roleId" minimum:"1"`
		Body   roleBody
	}) (*roleOut, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if err := validateRole(&in.Body); err != nil {
			return nil, err
		}
		old, err := s.d.Store.RoleByID(ctx, in.RoleID)
		if err != nil {
			return nil, accessErr(err, "role")
		}
		if old.Builtin {
			return nil, huma.Error409Conflict("built-in roles cannot be changed; create your own role instead")
		}
		r, err := s.d.Store.UpdateRole(ctx, in.RoleID, in.Body.Name, in.Body.Description, in.Body.Permissions)
		if err != nil {
			return nil, accessErr(err, "a role with this name")
		}
		s.audit(ctx, "role.update", "role:"+strconv.FormatInt(r.ID, 10), map[string]any{"name": r.Name, "permissions": r.Permissions})
		return &roleOut{Body: roleView(r)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteRole", Method: http.MethodDelete, Path: "/roles/{roleId}", DefaultStatus: http.StatusNoContent,
		Summary: "Delete a role that nobody has", Errors: []int{401, 403, 404, 409},
	}), func(ctx context.Context, in *roleIDPath) (*struct{}, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		r, err := s.d.Store.RoleByID(ctx, in.RoleID)
		if err != nil {
			return nil, accessErr(err, "role")
		}
		if r.Builtin {
			return nil, huma.Error409Conflict("built-in roles cannot be deleted")
		}
		if err := s.d.Store.DeleteRole(ctx, in.RoleID); err != nil {
			if errors.Is(err, store.ErrInUse) {
				return nil, huma.Error409Conflict("the role is still given to someone; remove those grants first")
			}
			return nil, accessErr(err, "role")
		}
		s.audit(ctx, "role.delete", "role:"+strconv.FormatInt(r.ID, 10), map[string]any{"name": r.Name})
		return nil, nil
	})

	// ---- users ----

	type usersOut struct {
		Body struct {
			Users []AccountView `json:"users"`
		}
	}
	huma.Register(api, reg(huma.Operation{
		OperationID: "listUsers", Method: http.MethodGet, Path: "/users",
		Summary: "List users and what they may do", Errors: []int{401, 403},
	}), func(ctx context.Context, _ *struct{}) (*usersOut, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		all, err := s.accounts(ctx)
		if err != nil {
			return nil, err
		}
		out := &usersOut{}
		out.Body.Users = all
		return out, nil
	})

	type accountOut struct{ Body AccountView }
	huma.Register(api, reg(huma.Operation{
		OperationID: "updateUser", Method: http.MethodPatch, Path: "/users/{userId}",
		Summary:     "Make a user an administrator, or disable the account",
		Description: "Disabling an account signs it out everywhere. The panel always keeps one enabled administrator.",
		Errors:      []int{401, 403, 404, 409},
	}), func(ctx context.Context, in *struct {
		UserID int64 `path:"userId" minimum:"1"`
		Body   struct {
			IsAdmin  *bool `json:"isAdmin,omitempty"`
			Disabled *bool `json:"disabled,omitempty"`

			YourPassword string `json:"yourPassword,omitempty" maxLength:"512" doc:"Your own password. Needed to make someone an administrator."`
		}
	}) (*accountOut, error) {
		cur, err := requireAdmin(ctx)
		if err != nil {
			return nil, err
		}
		u, err := s.d.Store.UserByID(ctx, in.UserID)
		if err != nil {
			return nil, accessErr(err, "user")
		}
		isAdmin, disabled := u.IsAdmin, u.Disabled
		if in.Body.IsAdmin != nil {
			isAdmin = *in.Body.IsAdmin
		}
		if in.Body.Disabled != nil {
			disabled = *in.Body.Disabled
		}
		if isAdmin && !u.IsAdmin {
			if err := s.checkOwnPassword(ctx, cur.User, in.Body.YourPassword); err != nil {
				return nil, err
			}
		}
		if u.ID == cur.User.ID && disabled {
			return nil, huma.Error409Conflict("you cannot disable your own account")
		}
		if _, err := s.d.Store.UpdateUserFlags(ctx, u.ID, isAdmin, disabled); err != nil {
			if errors.Is(err, store.ErrInUse) {
				return nil, huma.Error409Conflict("the panel needs at least one enabled administrator")
			}
			return nil, accessErr(err, "user")
		}
		if disabled && !u.Disabled {
			if err := s.d.Store.DeleteUserSessions(ctx, u.ID); err != nil {
				return nil, err
			}
		}
		s.audit(ctx, "user.update", "user:"+strconv.FormatInt(u.ID, 10), map[string]any{"user": u.Username, "is_admin": isAdmin, "disabled": disabled})
		a, err := s.account(ctx, u.ID)
		if err != nil {
			return nil, err
		}
		return &accountOut{Body: a}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteUser", Method: http.MethodDelete, Path: "/users/{userId}", DefaultStatus: http.StatusNoContent,
		Summary: "Delete a user", Description: "Their servers and files stay; only the account and its access go.",
		Errors: []int{401, 403, 404, 409},
	}), func(ctx context.Context, in *userIDPath) (*struct{}, error) {
		cur, err := requireAdmin(ctx)
		if err != nil {
			return nil, err
		}
		if in.UserID == cur.User.ID {
			return nil, huma.Error409Conflict("you cannot delete your own account")
		}
		u, err := s.d.Store.UserByID(ctx, in.UserID)
		if err != nil {
			return nil, accessErr(err, "user")
		}
		if err := s.d.Store.DeleteUser(ctx, u.ID); err != nil {
			if errors.Is(err, store.ErrInUse) {
				return nil, huma.Error409Conflict("the panel needs at least one enabled administrator")
			}
			return nil, accessErr(err, "user")
		}
		s.audit(ctx, "user.delete", "user:"+strconv.FormatInt(u.ID, 10), map[string]any{"user": u.Username})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "resetUserPassword", Method: http.MethodPut, Path: "/users/{userId}/password", DefaultStatus: http.StatusNoContent,
		Summary: "Set a user's password", Description: "Signs the user out everywhere.",
		Errors: []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *struct {
		UserID int64 `path:"userId" minimum:"1"`
		Body   struct {
			Password     string `json:"password" minLength:"10" maxLength:"512"`
			YourPassword string `json:"yourPassword,omitempty" maxLength:"512" doc:"Your own password"`
		}
	}) (*struct{}, error) {
		cur, err := requireAdmin(ctx)
		if err != nil {
			return nil, err
		}
		if err := s.checkOwnPassword(ctx, cur.User, in.Body.YourPassword); err != nil {
			return nil, err
		}
		u, err := s.d.Store.UserByID(ctx, in.UserID)
		if err != nil {
			return nil, accessErr(err, "user")
		}
		if err := s.setPassword(ctx, u.ID, in.Body.Password); err != nil {
			return nil, err
		}
		if u.ID == cur.User.ID {
			err = s.d.Store.DeleteOtherSessions(ctx, u.ID, cur.Session.IDHash)
		} else {
			err = s.d.Store.DeleteUserSessions(ctx, u.ID)
		}
		if err != nil {
			return nil, err
		}
		s.audit(ctx, "user.password_reset", "user:"+strconv.FormatInt(u.ID, 10), map[string]any{"user": u.Username})
		return nil, nil
	})

	// ---- grants ----

	type grantsOut struct {
		Body struct {
			Grants []GrantView `json:"grants"`
		}
	}
	huma.Register(api, reg(huma.Operation{
		OperationID: "addGrant", Method: http.MethodPost, Path: "/users/{userId}/grants", DefaultStatus: http.StatusCreated,
		Summary:     "Give a user a role on one server or on all servers",
		Description: "Leave instanceId empty for all servers, including ones created later.",
		Errors:      []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *struct {
		UserID int64 `path:"userId" minimum:"1"`
		Body   struct {
			RoleID     int64  `json:"roleId" minimum:"1"`
			InstanceID string `json:"instanceId,omitempty" pattern:"^([a-z0-9][a-z0-9-]{0,39})?$"`
		}
	}) (*grantsOut, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		u, err := s.d.Store.UserByID(ctx, in.UserID)
		if err != nil {
			return nil, accessErr(err, "user")
		}
		r, err := s.d.Store.RoleByID(ctx, in.Body.RoleID)
		if err != nil {
			return nil, accessErr(err, "role")
		}
		if in.Body.InstanceID != "" && onlyGlobal(r.Permissions) {
			return nil, huma.Error422UnprocessableEntity("this role only has permissions that count on all servers")
		}
		if err := s.d.Store.AddGrant(ctx, u.ID, r.ID, in.Body.InstanceID); err != nil {
			return nil, accessErr(err, "server")
		}
		s.audit(ctx, "grant.add", "user:"+strconv.FormatInt(u.ID, 10), map[string]any{"user": u.Username, "role": r.Name, "instance": in.Body.InstanceID})
		gs, err := s.d.Store.UserGrants(ctx, u.ID)
		if err != nil {
			return nil, err
		}
		out := &grantsOut{}
		out.Body.Grants = grantViews(gs)
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteGrant", Method: http.MethodDelete, Path: "/grants/{grantId}", DefaultStatus: http.StatusNoContent,
		Summary: "Take a role away", Description: "Open consoles of the user close within a few seconds.",
		Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *struct {
		GrantID int64 `path:"grantId" minimum:"1"`
	}) (*struct{}, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		g, err := s.d.Store.DeleteGrant(ctx, in.GrantID)
		if err != nil {
			return nil, accessErr(err, "grant")
		}
		s.audit(ctx, "grant.delete", "user:"+strconv.FormatInt(g.UserID, 10), map[string]any{"user": g.Username, "role": g.RoleName, "instance": g.InstanceID})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "listInstanceGrants", Method: http.MethodGet, Path: "/instances/{id}/grants",
		Summary: "Who has access to one server", Description: "Grants on all servers are not listed.",
		Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *idPath) (*grantsOut, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if _, err := s.d.Instances.Get(ctx, in.ID); err != nil {
			return nil, s.instErr(err)
		}
		gs, err := s.d.Store.InstanceGrants(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		out := &grantsOut{}
		out.Body.Grants = grantViews(gs)
		return out, nil
	})

	// ---- invites ----

	type invitesOut struct {
		Body struct {
			Invites []InviteView `json:"invites"`
		}
	}
	huma.Register(api, reg(huma.Operation{
		OperationID: "listInvites", Method: http.MethodGet, Path: "/invites",
		Summary: "List invitation links", Errors: []int{401, 403},
	}), func(ctx context.Context, _ *struct{}) (*invitesOut, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		vs, err := s.d.Store.ListInvites(ctx)
		if err != nil {
			return nil, err
		}
		now := time.Now()
		out := &invitesOut{}
		out.Body.Invites = make([]InviteView, 0, len(vs))
		for _, v := range vs {
			out.Body.Invites = append(out.Body.Invites, inviteView(v, now))
		}
		return out, nil
	})

	type inviteCreated struct {
		Body struct {
			Invite InviteView `json:"invite"`
			Token  string     `json:"token" doc:"Shown only now. The link is <panel>/invite/<token>."`
		}
	}
	huma.Register(api, reg(huma.Operation{
		OperationID: "createInvite", Method: http.MethodPost, Path: "/invites", DefaultStatus: http.StatusCreated,
		Summary:     "Create a one-time invitation link",
		Description: "Whoever opens the link can create one account, with the role given here.",
		Errors:      []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *struct {
		Body struct {
			Note           string `json:"note,omitempty" maxLength:"200" doc:"Who the link is for; only admins see it."`
			RoleID         *int64 `json:"roleId,omitempty" doc:"Role for the new account. Without one, the account can sign in but sees nothing."`
			InstanceID     string `json:"instanceId,omitempty" pattern:"^([a-z0-9][a-z0-9-]{0,39})?$" doc:"Give the role on this server only. Empty: on all servers."`
			ExpiresInHours int    `json:"expiresInHours,omitempty" minimum:"1" maximum:"720" doc:"Default 168 (7 days)."`
		}
	}) (*inviteCreated, error) {
		cur, err := requireAdmin(ctx)
		if err != nil {
			return nil, err
		}
		b := in.Body
		var roleName string
		if b.RoleID != nil {
			r, err := s.d.Store.RoleByID(ctx, *b.RoleID)
			if err != nil {
				return nil, accessErr(err, "role")
			}
			if b.InstanceID != "" && onlyGlobal(r.Permissions) {
				return nil, huma.Error422UnprocessableEntity("this role only has permissions that count on all servers")
			}
			roleName = r.Name
		} else if b.InstanceID != "" {
			return nil, huma.Error422UnprocessableEntity("pick the role the new account gets on this server")
		}
		if b.InstanceID != "" {
			if _, err := s.d.Instances.Get(ctx, b.InstanceID); err != nil {
				return nil, s.instErr(err)
			}
		}
		hours := b.ExpiresInHours
		if hours == 0 {
			hours = inviteDefaultHours
		}
		token := auth.RandomToken(32)
		id, err := s.d.Store.CreateInvite(ctx, inviteHash(token), strings.TrimSpace(b.Note), b.RoleID, b.InstanceID, cur.User.ID,
			time.Now().Add(time.Duration(hours)*time.Hour))
		if err != nil {
			return nil, accessErr(err, "server or role")
		}
		s.audit(ctx, "invite.create", "invite:"+strconv.FormatInt(id, 10), map[string]any{"note": b.Note, "role": roleName, "instance": b.InstanceID, "hours": hours})
		vs, err := s.d.Store.ListInvites(ctx)
		if err != nil {
			return nil, err
		}
		out := &inviteCreated{}
		out.Body.Token = token
		for _, v := range vs {
			if v.ID == id {
				out.Body.Invite = inviteView(v, time.Now())
			}
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteInvite", Method: http.MethodDelete, Path: "/invites/{inviteId}", DefaultStatus: http.StatusNoContent,
		Summary: "Delete an invitation link", Description: "An unused link stops working.",
		Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *struct {
		InviteID int64 `path:"inviteId" minimum:"1"`
	}) (*struct{}, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if err := s.d.Store.DeleteInvite(ctx, in.InviteID); err != nil {
			return nil, accessErr(err, "invite")
		}
		s.audit(ctx, "invite.delete", "invite:"+strconv.FormatInt(in.InviteID, 10), nil)
		return nil, nil
	})

	// Opening an invitation needs no account.
	type inviteInfo struct {
		Body struct {
			RoleName     string    `json:"roleName,omitempty"`
			InstanceName string    `json:"instanceName,omitempty"`
			AllServers   bool      `json:"allServers" doc:"The role applies to all servers."`
			ExpiresAt    time.Time `json:"expiresAt"`
		}
	}
	huma.Register(api, huma.Operation{
		OperationID: "getInvite", Method: http.MethodGet, Path: "/invite/{token}",
		Summary: "What an invitation link gives", Tags: []string{"Auth"}, Errors: []int{404, 429},
	}, func(ctx context.Context, in *tokenPath) (*inviteInfo, error) {
		v, err := s.lookupInvite(ctx, in.Token)
		if err != nil {
			return nil, err
		}
		out := &inviteInfo{}
		out.Body.RoleName, out.Body.InstanceName, out.Body.ExpiresAt = v.RoleName, v.InstanceName, v.ExpiresAt
		out.Body.AllServers = v.RoleName != "" && v.InstanceID == ""
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "acceptInvite", Method: http.MethodPost, Path: "/invite/{token}/accept", DefaultStatus: http.StatusCreated,
		Summary: "Create an account with an invitation link", Description: "Signs the new account in.",
		Tags: []string{"Auth"}, Errors: []int{404, 409, 422, 429},
	}, func(ctx context.Context, in *struct {
		Token string `path:"token" pattern:"^[A-Za-z0-9_-]{20,100}$"`
		Body  struct {
			Username string `json:"username" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{2,31}$" doc:"3-32 characters: letters, digits, '.', '-', '_'."`
			Password string `json:"password" minLength:"10" maxLength:"512"`
		}
	}) (*sessionOutput, error) {
		if _, err := s.lookupInvite(ctx, in.Token); err != nil {
			return nil, err
		}
		if err := auth.ValidatePassword(in.Body.Password); err != nil {
			return nil, problem(422, err)
		}
		hash, err := s.d.Hasher.Hash(ctx, in.Body.Password)
		if err != nil {
			return nil, err
		}
		u, err := s.d.Store.RedeemInvite(ctx, inviteHash(in.Token), in.Body.Username, hash)
		switch {
		case errors.Is(err, store.ErrConflict):
			return nil, huma.Error409Conflict("that username is taken")
		case errors.Is(err, store.ErrNotFound):
			return nil, errBadInvite
		case err != nil:
			return nil, err
		}
		out, err := s.startSession(ctx, u)
		if err != nil {
			return nil, err
		}
		uid := u.ID
		ri := httpx.Info(ctx)
		if err := s.d.Store.Audit(ctx, store.AuditEntry{UserID: &uid, Username: u.Username, IP: ri.IP, Action: "invite.accepted",
			Target: "user:" + strconv.FormatInt(u.ID, 10)}); err != nil {
			s.d.Log.Error("audit write failed", "err", err)
		}
		return out, nil
	})

	// ---- own account ----

	huma.Register(api, huma.Operation{
		OperationID: "changePassword", Method: http.MethodPut, Path: "/auth/password", DefaultStatus: http.StatusNoContent,
		Summary: "Change your password", Description: "Signs you out on every other device.",
		Tags: []string{"Auth"}, Security: sessionSecurity, Errors: []int{401, 422, 429},
	}, func(ctx context.Context, in *struct {
		Body struct {
			CurrentPassword string `json:"currentPassword" minLength:"1" maxLength:"512"`
			NewPassword     string `json:"newPassword" minLength:"10" maxLength:"512"`
		}
	}) (*struct{}, error) {
		cur, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		ri := httpx.Info(ctx)
		key := "password:" + cur.User.Username
		if ok, wait := s.d.Limiter.Allow(ri.IP, key); !ok {
			return nil, tooMany(wait)
		}
		if _, err := s.d.Hasher.Verify(ctx, in.Body.CurrentPassword, cur.User.PasswordHash); err != nil {
			if errors.Is(err, auth.ErrMismatch) {
				s.d.Limiter.Failure(key)
				s.audit(ctx, "auth.password_change_failed", "", nil)
				return nil, huma.Error422UnprocessableEntity("your current password is not correct")
			}
			return nil, err
		}
		s.d.Limiter.Success(key)
		if err := s.setPassword(ctx, cur.User.ID, in.Body.NewPassword); err != nil {
			return nil, err
		}
		if err := s.d.Store.DeleteOtherSessions(ctx, cur.User.ID, cur.Session.IDHash); err != nil {
			return nil, err
		}
		s.audit(ctx, "auth.password_changed", "user:"+strconv.FormatInt(cur.User.ID, 10), nil)
		return nil, nil
	})
}

var errBadInvite = huma.Error404NotFound("this invitation link is not valid: it may have been used, deleted or have expired")

// lookupInvite finds an open invite, throttling guesses per address.
func (s *Server) lookupInvite(ctx context.Context, token string) (store.Invite, error) {
	ip := httpx.Info(ctx).IP
	key := "invite:" + ip
	if ok, wait := s.d.Limiter.Allow(ip, key); !ok {
		return store.Invite{}, tooMany(wait)
	}
	v, err := s.d.Store.InviteByHash(ctx, inviteHash(token))
	if errors.Is(err, store.ErrNotFound) {
		s.d.Limiter.Failure(key)
		return store.Invite{}, errBadInvite
	}
	return v, err
}

func (s *Server) setPassword(ctx context.Context, userID int64, pw string) error {
	if err := auth.ValidatePassword(pw); err != nil {
		return problem(422, err)
	}
	hash, err := s.d.Hasher.Hash(ctx, pw)
	if err != nil {
		return err
	}
	return s.d.Store.SetPasswordHash(ctx, userID, hash)
}

// onlyGlobal reports whether every permission in a role only counts on all
// servers, so granting it on one server would give nothing.
func onlyGlobal(perms []string) bool {
	if len(perms) == 0 {
		return false
	}
	for _, p := range perms {
		if !rbac.IsGlobalOnly(rbac.Perm(p)) {
			return false
		}
	}
	return true
}
