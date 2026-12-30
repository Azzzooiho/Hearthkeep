// SPDX-License-Identifier: AGPL-3.0-or-later

// Package sftpaccess decides who may use the SFTP server and which game
// servers they see there: the same accounts, passwords, sign-in limits and
// permissions as the web panel.
package sftpaccess

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/agent/sftpd"
	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
	"github.com/azzzooiho/hearthkeep/internal/controller/httpx"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// ErrDenied is the only reason a client is told about.
var ErrDenied = say.New("wrong username or password")

// Access implements sftpd.Auth.
type Access struct {
	Store   *store.Store
	Hasher  *auth.Hasher
	Limiter *auth.LoginLimiter
	// Box opens two-step login secrets.
	Box store.Sealer
	Log *slog.Logger
}

func (a *Access) audit(ctx context.Context, u *store.User, username, ip, action string) {
	e := store.AuditEntry{Username: username, IP: ip, Action: action}
	if u != nil {
		id := u.ID
		e.UserID = &id
	}
	var err error
	switch action {
	case "auth.sftp_login_failed", "auth.sftp_login_throttled":
		err = a.Store.AuditFold(ctx, e, httpx.Visitor(ip))
	default:
		err = a.Store.Audit(ctx, e)
	}
	if err != nil {
		a.Log.Error("audit write failed", "action", action, "err", err)
	}
}

// Login checks a panel username and password, with the same throttling as
// the web sign-in. Accounts with two-step login also need SecondFactor.
// An account the panel requires two-step login for, but that has not
// turned it on, is refused until it does.
func (a *Access) Login(ctx context.Context, username, password, ip string) (int64, bool, error) {
	if ok, _ := a.Limiter.Allow(ip, username); !ok {
		a.audit(ctx, nil, username, ip, "auth.sftp_login_throttled")
		return 0, false, ErrDenied
	}
	fail := func(u *store.User) (int64, bool, error) {
		a.Limiter.Failure(username)
		a.audit(ctx, u, username, ip, "auth.sftp_login_failed")
		return 0, false, ErrDenied
	}
	u, err := a.Store.UserByUsername(ctx, username)
	if errors.Is(err, store.ErrNotFound) {
		a.Hasher.DummyVerify(ctx, password)
		return fail(nil)
	}
	if err != nil {
		return 0, false, err
	}
	if _, err := a.Hasher.Verify(ctx, password, u.PasswordHash); err != nil || u.Disabled {
		return fail(&u)
	}
	if !u.TwoFactor && auth.TwoFactorRequired(auth.TwoFactorPolicy(ctx, a.Store), u) {
		a.audit(ctx, &u, u.Username, ip, "auth.sftp_login_refused_no_two_factor")
		return 0, false, ErrDenied
	}
	if u.TwoFactor {
		return u.ID, true, nil
	}
	a.Limiter.Success(username)
	a.audit(ctx, &u, u.Username, ip, "auth.sftp_login")
	return u.ID, false, nil
}

// SecondFactor checks the two-step code of a user whose password passed.
func (a *Access) SecondFactor(ctx context.Context, userID int64, username, code, ip string) error {
	u, err := a.Store.UserByID(ctx, userID)
	if err != nil {
		return ErrDenied
	}
	ok, _, err := auth.CheckSecondFactor(ctx, a.Store, a.Box, userID, code, time.Now())
	if err != nil {
		return err
	}
	if !ok {
		a.Limiter.Failure(username)
		a.audit(ctx, &u, username, ip, "auth.sftp_login_failed")
		return ErrDenied
	}
	a.Limiter.Success(username)
	a.audit(ctx, &u, u.Username, ip, "auth.sftp_login")
	return nil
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
		return nil, say.New("the account is disabled")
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
