// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

var nextPort = 30000

func mustInstance(t *testing.T, s *Store, id string) {
	t.Helper()
	nextPort++
	if err := s.CreateInstance(context.Background(), testInstance(id, nextPort)); err != nil {
		t.Fatal(err)
	}
}

func TestRolesAndGrants(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	admin, _ := s.CreateFirstAdmin(ctx, "admin", "h")
	bob, err := s.CreateUser(ctx, "bob", "h", false)
	if err != nil {
		t.Fatal(err)
	}
	roles, err := s.ListRoles(ctx)
	if err != nil || len(roles) != 4 || !roles[0].Builtin {
		t.Fatalf("built-in roles: %+v, %v", roles, err)
	}
	op, err := s.RoleByName(ctx, "operator")
	if err != nil || len(op.Permissions) == 0 {
		t.Fatalf("operator: %+v %v", op, err)
	}
	if _, err := s.UpdateRole(ctx, op.ID, "x", "", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("editing a built-in role: %v", err)
	}
	custom, err := s.CreateRole(ctx, "Backup bot", "", []string{"backups"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRole(ctx, "backup BOT", "", nil); !errors.Is(err, ErrConflict) {
		t.Errorf("duplicate role name: %v", err)
	}

	mustInstance(t, s, "srv1")
	if err := s.AddGrant(ctx, bob.ID, op.ID, "srv1"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGrant(ctx, bob.ID, op.ID, "srv1"); err != nil {
		t.Fatalf("duplicate grant should be a no-op: %v", err)
	}
	if err := s.AddGrant(ctx, bob.ID, custom.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGrant(ctx, bob.ID, custom.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGrant(ctx, bob.ID, op.ID, "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("grant on a missing server: %v", err)
	}
	gs, err := s.UserGrants(ctx, bob.ID)
	if err != nil || len(gs) != 2 {
		t.Fatalf("grants: %+v %v", gs, err)
	}
	if gs[0].InstanceID != "" || gs[1].InstanceName != "Server srv1" {
		t.Errorf("order/names: %+v", gs)
	}
	if err := s.DeleteRole(ctx, custom.ID); !errors.Is(err, ErrInUse) {
		t.Errorf("deleting a role in use: %v", err)
	}
	// Deleting the server removes its grants.
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM instances WHERE id = 'srv1'`); err != nil {
		t.Fatal(err)
	}
	if gs, _ := s.UserGrants(ctx, bob.ID); len(gs) != 1 {
		t.Errorf("grants after server delete: %+v", gs)
	}

	// The last admin cannot be demoted, disabled or deleted.
	if _, err := s.UpdateUserFlags(ctx, admin.ID, false, false); !errors.Is(err, ErrInUse) {
		t.Errorf("demote last admin: %v", err)
	}
	if err := s.DeleteUser(ctx, admin.ID); !errors.Is(err, ErrInUse) {
		t.Errorf("delete last admin: %v", err)
	}
	if _, err := s.UpdateUserFlags(ctx, bob.ID, true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateUserFlags(ctx, admin.ID, true, true); err != nil {
		t.Errorf("disable one of two admins: %v", err)
	}
}

func TestInvites(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	admin, _ := s.CreateFirstAdmin(ctx, "admin", "h")
	op, _ := s.RoleByName(ctx, "Operator")
	mustInstance(t, s, "srv1")
	if _, err := s.CreateInvite(ctx, []byte("tok"), "for Sam", &op.ID, "srv1", admin.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateInvite(ctx, []byte("old"), "", nil, "", admin.ID, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InviteByHash(ctx, []byte("old")); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired invite found: %v", err)
	}
	v, err := s.InviteByHash(ctx, []byte("tok"))
	if err != nil || v.RoleName != "Operator" || v.InstanceName != "Server srv1" || v.CreatedBy != "admin" {
		t.Fatalf("invite: %+v %v", v, err)
	}
	if _, err := s.RedeemInvite(ctx, []byte("tok"), "ADMIN", "h"); !errors.Is(err, ErrConflict) {
		t.Errorf("taken username: %v", err)
	}
	sam, err := s.RedeemInvite(ctx, []byte("tok"), "sam", "h")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemInvite(ctx, []byte("tok"), "sam2", "h"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second use: %v", err)
	}
	gs, _ := s.UserGrants(ctx, sam.ID)
	if len(gs) != 1 || gs[0].RoleName != "Operator" || gs[0].InstanceID != "srv1" {
		t.Errorf("grant from invite: %+v", gs)
	}
	list, _ := s.ListInvites(ctx)
	if len(list) != 2 || list[1].UsedBy != "sam" || list[1].UsedAt == nil {
		t.Errorf("invites: %+v", list)
	}
}

// An invite for one server must not turn into access to every server when
// that server is deleted.
func TestInviteDiesWithItsServer(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	admin, _ := s.CreateFirstAdmin(ctx, "admin", "h")
	op, _ := s.RoleByName(ctx, "Operator")
	mustInstance(t, s, "srv1")
	if _, err := s.CreateInvite(ctx, []byte("tok"), "", &op.ID, "srv1", admin.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteInstance(ctx, "srv1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemInvite(ctx, []byte("tok"), "sam", "h"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("invite for a deleted server still works: %v", err)
	}
}

func TestDeleteOtherSessions(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	u, _ := s.CreateFirstAdmin(ctx, "admin", "h")
	exp := time.Now().Add(time.Hour)
	for _, h := range []string{"a", "b", "c"} {
		if err := s.CreateSession(ctx, Session{IDHash: []byte(h), UserID: u.ID, CSRFToken: h, CreatedAt: time.Now(), LastSeenAt: time.Now(), ExpiresAt: exp}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteOtherSessions(ctx, u.ID, []byte("b")); err != nil {
		t.Fatal(err)
	}
	for h, want := range map[string]bool{"a": false, "b": true, "c": false} {
		_, err := s.SessionByHash(ctx, []byte(h))
		if (err == nil) != want {
			t.Errorf("session %s kept=%v, want %v", h, err == nil, want)
		}
	}
}
