// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/say"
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
	load := func() (*rbac.Set, error) { return s.d.Store.Permissions(ctx, cur.User) }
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
		return nil, nil, problem(403, say.Errorf("you do not have the %s permission on this server", p))
	}
	s.noteUse(ctx, cur, instanceID, p)
	return cur, set, nil
}

// noteUse remembers, once a day, that someone used a permission. The safety
// check finds access that nobody needs with it. Administrators may do
// everything, and everybody looks.
func (s *Server) noteUse(ctx context.Context, cur *auth.Current, instanceID string, p rbac.Perm) {
	if cur.User.IsAdmin || p == rbac.View {
		return
	}
	k := permissionUse{cur.User.ID, instanceID, p}
	day := time.Now().Unix() / 86400
	s.usedMu.Lock()
	seen := s.used[k] == day
	if !seen {
		if s.used == nil {
			s.used = map[permissionUse]int64{}
		}
		s.used[k] = day
	}
	s.usedMu.Unlock()
	if seen {
		return
	}
	if err := s.d.Store.NotePermission(ctx, cur.User.ID, instanceID, string(p), day); err != nil {
		s.d.Log.Debug("note permission use", "err", err)
	}
}

type permissionUse struct {
	user     int64
	instance string
	perm     rbac.Perm
}

// authorizeGlobal checks a panel-wide permission such as instances.create.
func (s *Server) authorizeGlobal(ctx context.Context, p rbac.Perm) (*auth.Current, *rbac.Set, error) { //nolint:unparam // more such permissions may come
	cur, err := requireUser(ctx)
	if err != nil {
		return nil, nil, err
	}
	set, err := s.perms(ctx, cur)
	if err != nil {
		return nil, nil, err
	}
	if !set.Can("", p) {
		return nil, nil, problem(403, say.Errorf("you do not have the %s permission", p))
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
	set, ok, err := s.freshPerms(ctx, cur)
	if err != nil {
		// Keep what the socket had; a passing database error should not
		// drop every console.
		return true, true
	}
	return ok && set.Can(instanceID, rbac.ConsoleRead), ok && set.Can(instanceID, rbac.ConsoleWrite)
}

// stillCan checks a permission of someone whose session was read earlier.
func (s *Server) stillCan(ctx context.Context, cur *auth.Current, instanceID string, p rbac.Perm) bool {
	set, ok, err := s.freshPerms(ctx, cur)
	return err == nil && ok && set.Can(instanceID, p)
}

// freshPerms reads a session, its account and its grants again. ok is false
// when the session ended or the account is disabled.
func (s *Server) freshPerms(ctx context.Context, cur *auth.Current) (set *rbac.Set, ok bool, err error) {
	sess, err := s.d.Store.SessionByHash(ctx, cur.Session.IDHash)
	if err != nil || time.Now().After(sess.ExpiresAt) {
		return nil, false, nil //nolint:nilerr // no session, no access
	}
	u, err := s.d.Store.UserByID(ctx, cur.User.ID)
	if err != nil || u.Disabled {
		return nil, false, nil //nolint:nilerr // no account, no access
	}
	fresh := *cur
	fresh.User = u
	set, err = s.perms(context.WithValue(ctx, permKey{}, (*permCache)(nil)), &fresh)
	return set, err == nil, err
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
