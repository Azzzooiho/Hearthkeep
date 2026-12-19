// SPDX-License-Identifier: AGPL-3.0-or-later

// Package sftpaccess decides who may use the SFTP server and which game
// servers they see there: the same accounts, passwords, sign-in limits and
// permissions as the web panel.
package sftpaccess

import (
	"context"
	"errors"
	"log/slog"

	"github.com/azzzooiho/free-amp/internal/agent/sftpd"
	"github.com/azzzooiho/free-amp/internal/controller/auth"
	"github.com/azzzooiho/free-amp/internal/controller/rbac"
	"github.com/azzzooiho/free-amp/internal/controller/store"
)

// ErrDenied is the only reason a client is told about.
var ErrDenied = errors.New("wrong username or password")

// Access implements sftpd.Auth.
type Access struct {
	Store   *store.Store
	Hasher  *auth.Hasher
	Limiter *auth.LoginLimiter
	Log     *slog.Logger
}

func (a *Access) audit(ctx context.Context, u *store.User, username, ip, action string) {
	e := store.AuditEntry{Username: username, IP: ip, Action: action}
	if u != nil {
		id := u.ID
		e.UserID = &id
	}
	if err := a.Store.Audit(ctx, e); err != nil {
		a.Log.Error("audit write failed", "action", action, "err", err)
	}
}

// Login checks a panel username and password, with the same throttling as
// the web sign-in.
func (a *Access) Login(ctx context.Context, username, password, ip string) (int64, error) {
	if ok, _ := a.Limiter.Allow(ip, username); !ok {
		a.audit(ctx, nil, username, ip, "auth.sftp_login_throttled")
		return 0, ErrDenied
	}
	fail := func(u *store.User) (int64, error) {
		a.Limiter.Failure(username)
		a.audit(ctx, u, username, ip, "auth.sftp_login_failed")
		return 0, ErrDenied
	}
	u, err := a.Store.UserByUsername(ctx, username)
	if errors.Is(err, store.ErrNotFound) {
		a.Hasher.DummyVerify(ctx, password)
		return fail(nil)
	}
	if err != nil {
		return 0, err
	}
	if _, err := a.Hasher.Verify(ctx, password, u.PasswordHash); err != nil || u.Disabled {
		return fail(&u)
	}
	a.Limiter.Success(username)
	a.audit(ctx, &u, u.Username, ip, "auth.sftp_login")
	return u.ID, nil
}

// Folders lists the servers whose files the user may read, writable where
// they may change files. It is asked again during a session, so taking
// access away or disabling the account takes effect within seconds.
func (a *Access) Folders(ctx context.Context, userID int64) ([]sftpd.Folder, error) {
	u, err := a.Store.UserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if u.Disabled {
		return nil, errors.New("the account is disabled")
	}
	set, err := a.Store.Permissions(ctx, u)
	if err != nil {
		return nil, err
	}
	all, err := a.Store.Instances(ctx)
	if err != nil {
		return nil, err
	}
	out := []sftpd.Folder{}
	for _, in := range all {
		if set.Can(in.ID, rbac.FilesRead) {
			out = append(out, sftpd.Folder{Name: in.Name, InstanceID: in.ID, Write: set.Can(in.ID, rbac.FilesWrite)})
		}
	}
	return out, nil
}
