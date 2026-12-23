// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
)

// ErrInUse is returned when deleting something that is still referenced,
// such as a role with grants.
var ErrInUse = say.New("still in use")

// ---- users ----

// ListUsers returns all accounts, ordered by name.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY username COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// CountActiveAdmins counts enabled administrators.
func (s *Store) CountActiveAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE is_admin = 1 AND disabled = 0`).Scan(&n)
	return n, err
}

// UpdateUserFlags sets is_admin and disabled. It refuses (ErrInUse) to
// leave the panel without an enabled administrator.
func (s *Store) UpdateUserFlags(ctx context.Context, id int64, isAdmin, disabled bool) (User, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()
	u, err := scanUser(tx.QueryRowContext(ctx,
		`UPDATE users SET is_admin = ?, disabled = ?, updated_at = ? WHERE id = ? RETURNING `+userCols,
		isAdmin, disabled, s.now(), id))
	if err != nil {
		return User{}, err
	}
	var admins int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE is_admin = 1 AND disabled = 0`).Scan(&admins); err != nil {
		return User{}, err
	}
	if admins == 0 {
		return User{}, ErrInUse
	}
	return u, tx.Commit()
}

// DeleteUser removes an account, its sessions and grants. It refuses
// (ErrInUse) to delete the last enabled administrator.
func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	var admins int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE is_admin = 1 AND disabled = 0`).Scan(&admins); err != nil {
		return err
	}
	if admins == 0 {
		return ErrInUse
	}
	return tx.Commit()
}

// ---- roles ----

// Role is a named set of permissions.
type Role struct {
	ID          int64
	Name        string
	Description string
	Permissions []string
	Builtin     bool
	// Grants is how many grants use the role.
	Grants int
}

const roleCols = `r.id, r.name, r.description, r.permissions, r.builtin,
	(SELECT count(*) FROM grants g WHERE g.role_id = r.id)`

func scanRole(row interface{ Scan(...any) error }) (Role, error) {
	var r Role
	var perms string
	err := row.Scan(&r.ID, &r.Name, &r.Description, &perms, &r.Builtin, &r.Grants)
	if errors.Is(err, sql.ErrNoRows) {
		return Role{}, ErrNotFound
	}
	if err != nil {
		return Role{}, err
	}
	if err := json.Unmarshal([]byte(perms), &r.Permissions); err != nil {
		return Role{}, err
	}
	return r, nil
}

// ListRoles returns all roles, built-in ones first.
func (s *Store) ListRoles(ctx context.Context) ([]Role, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+roleCols+` FROM roles r ORDER BY r.builtin DESC, r.id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Role{}
	for rows.Next() {
		r, err := scanRole(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RoleByID returns a role.
func (s *Store) RoleByID(ctx context.Context, id int64) (Role, error) {
	return scanRole(s.DB.QueryRowContext(ctx, `SELECT `+roleCols+` FROM roles r WHERE r.id = ?`, id))
}

// RoleByName returns a role, case-insensitively.
func (s *Store) RoleByName(ctx context.Context, name string) (Role, error) {
	return scanRole(s.DB.QueryRowContext(ctx, `SELECT `+roleCols+` FROM roles r WHERE r.name = ?`, name))
}

// CreateRole adds a custom role.
func (s *Store) CreateRole(ctx context.Context, name, description string, perms []string) (Role, error) {
	b, err := json.Marshal(perms)
	if err != nil {
		return Role{}, err
	}
	now := s.now()
	var id int64
	err = s.DB.QueryRowContext(ctx,
		`INSERT INTO roles (name, description, permissions, created_at, updated_at) VALUES (?, ?, ?, ?, ?) RETURNING id`,
		name, description, string(b), now, now).Scan(&id)
	if isUniqueViolation(err) {
		return Role{}, ErrConflict
	}
	if err != nil {
		return Role{}, err
	}
	return s.RoleByID(ctx, id)
}

// UpdateRole changes a custom role. Built-in roles are not found.
func (s *Store) UpdateRole(ctx context.Context, id int64, name, description string, perms []string) (Role, error) {
	b, err := json.Marshal(perms)
	if err != nil {
		return Role{}, err
	}
	res, err := s.DB.ExecContext(ctx,
		`UPDATE roles SET name = ?, description = ?, permissions = ?, updated_at = ? WHERE id = ? AND builtin = 0`,
		name, description, string(b), s.now(), id)
	if isUniqueViolation(err) {
		return Role{}, ErrConflict
	}
	if err != nil {
		return Role{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Role{}, ErrNotFound
	}
	return s.RoleByID(ctx, id)
}

// DeleteRole removes a custom role that no grant uses.
func (s *Store) DeleteRole(ctx context.Context, id int64) error {
	r, err := s.RoleByID(ctx, id)
	if err != nil {
		return err
	}
	if r.Builtin {
		return ErrNotFound
	}
	if r.Grants > 0 {
		return ErrInUse
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM roles WHERE id = ? AND builtin = 0`, id)
	return err
}

// ---- grants ----

// GrantRow is a role given to a user on one server or all ("" InstanceID).
type GrantRow struct {
	ID           int64
	UserID       int64
	Username     string
	RoleID       int64
	RoleName     string
	Permissions  []string
	InstanceID   string
	InstanceName string
}

const grantQuery = `SELECT g.id, g.user_id, u.username, g.role_id, r.name, r.permissions,
	COALESCE(g.instance_id, ''), COALESCE(i.name, '')
	FROM grants g JOIN users u ON u.id = g.user_id JOIN roles r ON r.id = g.role_id
	LEFT JOIN instances i ON i.id = g.instance_id`

func (s *Store) queryGrants(ctx context.Context, where string, args ...any) ([]GrantRow, error) {
	rows, err := s.DB.QueryContext(ctx, grantQuery+" WHERE "+where+" ORDER BY u.username COLLATE NOCASE, g.instance_id IS NOT NULL, i.name, r.name", args...) //nolint:gosec // where is a constant
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []GrantRow{}
	for rows.Next() {
		var g GrantRow
		var perms string
		if err := rows.Scan(&g.ID, &g.UserID, &g.Username, &g.RoleID, &g.RoleName, &perms, &g.InstanceID, &g.InstanceName); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(perms), &g.Permissions); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// UserGrants lists a user's grants.
func (s *Store) UserGrants(ctx context.Context, userID int64) ([]GrantRow, error) {
	return s.queryGrants(ctx, "g.user_id = ?", userID)
}

// AllGrants lists every grant.
func (s *Store) AllGrants(ctx context.Context) ([]GrantRow, error) {
	return s.queryGrants(ctx, "1 = 1")
}

// InstanceGrants lists the grants on one server (not those on all servers).
func (s *Store) InstanceGrants(ctx context.Context, instanceID string) ([]GrantRow, error) {
	return s.queryGrants(ctx, "g.instance_id = ?", instanceID)
}

// AddGrant gives a user a role ("" instanceID for all servers). Adding a
// grant that exists already is not an error.
func (s *Store) AddGrant(ctx context.Context, userID, roleID int64, instanceID string) error {
	var inst any
	if instanceID != "" {
		inst = instanceID
	}
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO grants (user_id, role_id, instance_id, created_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		userID, roleID, inst, s.now())
	if err != nil && isForeignKeyViolation(err) {
		return ErrNotFound
	}
	return err
}

// DeleteGrant removes a grant.
func (s *Store) DeleteGrant(ctx context.Context, id int64) (GrantRow, error) {
	gs, err := s.queryGrants(ctx, "g.id = ?", id)
	if err != nil {
		return GrantRow{}, err
	}
	if len(gs) == 0 {
		return GrantRow{}, ErrNotFound
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM grants WHERE id = ?`, id)
	return gs[0], err
}

// ---- invites ----

// Invite is a one-time link to create an account.
type Invite struct {
	ID           int64
	Note         string
	RoleID       *int64
	RoleName     string
	InstanceID   string
	InstanceName string
	CreatedBy    string
	CreatedAt    time.Time
	ExpiresAt    time.Time
	UsedAt       *time.Time
	UsedBy       string
}

// CreateInvite stores an invite by the hash of its token.
func (s *Store) CreateInvite(ctx context.Context, tokenHash []byte, note string, roleID *int64, instanceID string, createdBy int64, expires time.Time) (int64, error) {
	var inst any
	if instanceID != "" {
		inst = instanceID
	}
	var id int64
	err := s.DB.QueryRowContext(ctx,
		`INSERT INTO invites (token_hash, note, role_id, instance_id, created_by, created_at, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		tokenHash, note, roleID, inst, createdBy, s.now(), expires.Unix()).Scan(&id)
	if err != nil && isForeignKeyViolation(err) {
		return 0, ErrNotFound
	}
	return id, err
}

const inviteQuery = `SELECT v.id, v.note, v.role_id, COALESCE(r.name, ''), COALESCE(v.instance_id, ''), COALESCE(i.name, ''),
	COALESCE(c.username, ''), v.created_at, v.expires_at, v.used_at, COALESCE(u.username, '')
	FROM invites v LEFT JOIN roles r ON r.id = v.role_id LEFT JOIN instances i ON i.id = v.instance_id
	LEFT JOIN users c ON c.id = v.created_by LEFT JOIN users u ON u.id = v.used_by`

func scanInvite(row interface{ Scan(...any) error }) (Invite, error) {
	var v Invite
	var created, expires int64
	var used sql.NullInt64
	err := row.Scan(&v.ID, &v.Note, &v.RoleID, &v.RoleName, &v.InstanceID, &v.InstanceName, &v.CreatedBy, &created, &expires, &used, &v.UsedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return Invite{}, ErrNotFound
	}
	v.CreatedAt, v.ExpiresAt = time.Unix(created, 0), time.Unix(expires, 0)
	if used.Valid {
		t := time.Unix(used.Int64, 0)
		v.UsedAt = &t
	}
	return v, err
}

// ListInvites returns invites, newest first.
func (s *Store) ListInvites(ctx context.Context) ([]Invite, error) {
	rows, err := s.DB.QueryContext(ctx, inviteQuery+` ORDER BY v.id DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Invite{}
	for rows.Next() {
		v, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// InviteByHash returns an unused, unexpired invite.
func (s *Store) InviteByHash(ctx context.Context, tokenHash []byte) (Invite, error) {
	return scanInvite(s.DB.QueryRowContext(ctx,
		inviteQuery+` WHERE v.token_hash = ? AND v.used_at IS NULL AND v.expires_at > ?`, tokenHash, s.now()))
}

// DeleteInvite removes an invite.
func (s *Store) DeleteInvite(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM invites WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RedeemInvite creates the account and its grant and marks the invite
// used, all in one transaction, so a link works exactly once.
func (s *Store) RedeemInvite(ctx context.Context, tokenHash []byte, username, passwordHash string) (User, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()
	now := s.now()
	var id int64
	var roleID sql.NullInt64
	var inst sql.NullString
	err = tx.QueryRowContext(ctx,
		`SELECT id, role_id, instance_id FROM invites WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?`,
		tokenHash, now).Scan(&id, &roleID, &inst)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	u, err := scanUser(tx.QueryRowContext(ctx,
		`INSERT INTO users (username, password_hash, is_admin, created_at, updated_at, tour)
		 VALUES (?, ?, 0, ?, ?, ?) RETURNING `+userCols, username, passwordHash, now, now, newTour))
	if isUniqueViolation(err) {
		return User{}, ErrConflict
	}
	if err != nil {
		return User{}, err
	}
	if roleID.Valid {
		if _, err := tx.ExecContext(ctx, `INSERT INTO grants (user_id, role_id, instance_id, created_at) VALUES (?, ?, ?, ?)`,
			u.ID, roleID.Int64, inst, now); err != nil {
			return User{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE invites SET used_at = ?, used_by = ? WHERE id = ?`, now, u.ID, id); err != nil {
		return User{}, err
	}
	return u, tx.Commit()
}

// Permissions resolves what a user may do, from their admin flag and grants.
func (s *Store) Permissions(ctx context.Context, u User) (*rbac.Set, error) {
	if u.IsAdmin {
		return rbac.Resolve(true, nil), nil
	}
	rows, err := s.UserGrants(ctx, u.ID)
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
