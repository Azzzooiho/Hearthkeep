// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/free-amp/internal/controller/auth"
	"github.com/azzzooiho/free-amp/internal/controller/rbac"
)

// permCache resolves the signed-in user's permissions once per request.
type permCache struct {
	once sync.Once
	set  *rbac.Set
	err  error
}

type permKey struct{}

func withPermCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, permKey{}, &permCache{})
}

// perms returns what the signed-in user may do.
func (s *Server) perms(ctx context.Context, cur *auth.Current) (*rbac.Set, error) {
	load := func() (*rbac.Set, error) {
		if cur.User.IsAdmin {
			return rbac.Resolve(true, nil), nil
		}
		rows, err := s.d.Store.UserGrants(ctx, cur.User.ID)
		if err != nil {
			return nil, err
		}
		grants := make([]rbac.Grant, 0, len(rows))
		for _, g := range rows {
			ps := make([]rbac.Perm, 0, len(g.Permissions))
			for _, p := range g.Permissions {
				ps = append(ps, rbac.Perm(p))
			}
			grants = append(grants, rbac.Grant{InstanceID: g.InstanceID, Perms: ps})
		}
		return rbac.Resolve(false, grants), nil
	}
	pc, _ := ctx.Value(permKey{}).(*permCache)
	if pc == nil {
		return load()
	}
	pc.once.Do(func() { pc.set, pc.err = load() })
	return pc.set, pc.err
}

// errNoInstance hides whether a server exists from users who cannot see it.
var errNoInstance = huma.Error404NotFound("instance not found")

// authorize checks that the signed-in user has p on a server. Users who
// cannot see the server get 404, the same as for a missing one.
func (s *Server) authorize(ctx context.Context, instanceID string, p rbac.Perm) (*auth.Current, *rbac.Set, error) {
	cur, err := requireUser(ctx)
	if err != nil {
		return nil, nil, err
	}
	set, err := s.perms(ctx, cur)
	if err != nil {
		return nil, nil, err
	}
	if !set.Can(instanceID, rbac.View) {
		return nil, nil, errNoInstance
	}
	if !set.Can(instanceID, p) {
		return nil, nil, huma.Error403Forbidden("you do not have the " + string(p) + " permission on this server")
	}
	return cur, set, nil
}

// authorizeGlobal checks a panel-wide permission such as instances.create.
func (s *Server) authorizeGlobal(ctx context.Context, p rbac.Perm) (*auth.Current, *rbac.Set, error) {
	cur, err := requireUser(ctx)
	if err != nil {
		return nil, nil, err
	}
	set, err := s.perms(ctx, cur)
	if err != nil {
		return nil, nil, err
	}
	if !set.Can("", p) {
		return nil, nil, huma.Error403Forbidden("you do not have the " + string(p) + " permission")
	}
	return cur, set, nil
}

func permStrings(ps []rbac.Perm) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, string(p))
	}
	return out
}

// consoleAccess re-reads a console user's session, account and grants. A
// console socket stays open for hours, so it is checked again while open:
// signing out, disabling the account or removing a grant closes it.
func (s *Server) consoleAccess(ctx context.Context, cur *auth.Current, instanceID string) (read, write bool) {
	sess, err := s.d.Store.SessionByHash(ctx, cur.Session.IDHash)
	if err != nil || time.Now().After(sess.ExpiresAt) {
		return false, false
	}
	u, err := s.d.Store.UserByID(ctx, cur.User.ID)
	if err != nil || u.Disabled {
		return false, false
	}
	fresh := *cur
	fresh.User = u
	set, err := s.perms(context.WithValue(ctx, permKey{}, (*permCache)(nil)), &fresh)
	if err != nil {
		// Keep what the socket had; a passing database error should not
		// drop every console.
		return true, true
	}
	return set.Can(instanceID, rbac.ConsoleRead), set.Can(instanceID, rbac.ConsoleWrite)
}

// grantCreator gives a non-admin the Manager role on a server they created,
// unless they can already manage every server.
func (s *Server) grantCreator(ctx context.Context, cur *auth.Current, set *rbac.Set, instanceID string) {
	if set.Admin || set.Can("", rbac.InstanceManage) {
		return
	}
	role, err := s.d.Store.RoleByName(ctx, rbac.ManagerRole)
	if err == nil {
		err = s.d.Store.AddGrant(ctx, cur.User.ID, role.ID, instanceID)
	}
	if err != nil {
		s.d.Log.Error("could not give the creator access to the new server", "instance", instanceID, "user", cur.User.Username, "err", err)
	}
}
