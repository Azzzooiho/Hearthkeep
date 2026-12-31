// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
	"github.com/azzzooiho/hearthkeep/internal/controller/httpx"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/say"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

// UserView is a user as returned by the API.
type UserView struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	IsAdmin   bool   `json:"isAdmin"`
	TwoFactor bool   `json:"twoFactor" doc:"Two-step login is on."`
}

func userView(u store.User) UserView {
	return UserView{ID: u.ID, Username: u.Username, IsAdmin: u.IsAdmin, TwoFactor: u.TwoFactor}
}

// SessionBody is returned after login and by GET /auth/session.
type SessionBody struct {
	User      UserView `json:"user"`
	CSRFToken string   `json:"csrfToken" doc:"Send this in the X-CSRF-Token header on state-changing requests."`
	Version   string   `json:"version" doc:"Panel version."`
	// Permissions the user holds on every server, and panel-wide ones such
	// as instances.create. Per-server permissions are on each server.
	Permissions []string `json:"permissions"`
	// TwoFactorSetupRequired is set when the panel requires two-step login
	// for this user and it is not on yet. Until it is, only the account's
	// two-step login settings work.
	TwoFactorSetupRequired bool `json:"twoFactorSetupRequired"`
}

type sessionOutput struct {
	SetCookie string `header:"Set-Cookie"`
	Body      SessionBody
}

type loginInput struct {
	Body struct {
		Username string `json:"username" minLength:"1" maxLength:"64"`
		Password string `json:"password" minLength:"1" maxLength:"512"`
		Code     string `json:"code,omitempty" maxLength:"32" doc:"The 6-digit code from the authenticator app, or a recovery code, for accounts with two-step login. Without it such accounts get a 401 whose errors name body.code."`
	}
}

type setupInput struct {
	Body struct {
		Token    string `json:"token" minLength:"1" maxLength:"64" doc:"One-time setup token from 'sudo hearthkeep setup-token'."`
		Username string `json:"username" pattern:"^[A-Za-z0-9][A-Za-z0-9._-]{2,31}$" doc:"3-32 characters: letters, digits, '.', '-', '_'."`
		Password string `json:"password" minLength:"10" maxLength:"512"`
	}
}

type logoutOutput struct {
	SetCookie string `header:"Set-Cookie"`
}

func tooMany(wait time.Duration) error {
	secs := int(math.Ceil(wait.Seconds()))
	if secs < 1 {
		secs = 1
	}
	return huma.ErrorWithHeaders(
		problem(429, say.Errorf("too many attempts, try again in %s", time.Duration(secs)*time.Second)),
		http.Header{"Retry-After": {strconv.Itoa(secs)}},
	)
}

var errBadLogin = huma.Error401Unauthorized("invalid username or password")

func (s *Server) registerAuth(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "completeSetup",
		Method:      http.MethodPost,
		Path:        "/setup",
		Summary:     "Create the first admin account",
		Description: "Only works while no account exists, and only with the one-time setup token stored on the host.",
		Tags:        []string{"Auth"},
		Errors:      []int{401, 409, 429},
	}, s.completeSetup)

	huma.Register(api, huma.Operation{
		OperationID: "login",
		Method:      http.MethodPost,
		Path:        "/auth/login",
		Summary:     "Sign in",
		Tags:        []string{"Auth"},
		Errors:      []int{401, 429},
	}, s.login)

	huma.Register(api, huma.Operation{
		OperationID:   "logout",
		Method:        http.MethodPost,
		Path:          "/auth/logout",
		Summary:       "Sign out",
		Tags:          []string{"Auth"},
		DefaultStatus: http.StatusNoContent,
		Security:      sessionSecurity,
	}, s.logout)

	huma.Register(api, huma.Operation{
		OperationID: "getSession",
		Method:      http.MethodGet,
		Path:        "/auth/session",
		Summary:     "Get the current session",
		Description: "Returns the signed-in user and the CSRF token. Responds 401 when not signed in.",
		Tags:        []string{"Auth"},
		Security:    sessionSecurity,
		Errors:      []int{401},
	}, func(ctx context.Context, _ *struct{}) (*sessionOutput, error) {
		c, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		return &sessionOutput{Body: s.sessionBody(ctx, c.User, c.CSRFToken)}, nil
	})
}

func (s *Server) startSession(ctx context.Context, u store.User) (*sessionOutput, error) {
	ri := httpx.Info(ctx)
	// Prevent session fixation: drop any session the browser already had.
	if c := current(ctx); c != nil {
		_ = s.d.Store.DeleteSession(ctx, c.Session.IDHash)
	}
	id, csrf, err := s.d.Sessions.Create(ctx, u.ID, ri.IP, ri.UserAgent)
	if err != nil {
		return nil, err
	}
	return &sessionOutput{
		SetCookie: s.d.Sessions.Cookie(id, ri.Secure).String(),
		Body:      s.sessionBody(ctx, u, csrf),
	}, nil
}

func (s *Server) completeSetup(ctx context.Context, in *setupInput) (*sessionOutput, error) {
	ri := httpx.Info(ctx)
	n, err := s.d.Store.CountUsers(ctx)
	if err != nil {
		return nil, err
	}
	if n > 0 {
		return nil, huma.Error409Conflict("setup is already complete")
	}
	limiterKey := "setup:" + ri.IP
	if ok, wait := s.d.Limiter.Allow(ri.IP, limiterKey); !ok {
		return nil, tooMany(wait)
	}
	if !s.d.SetupToken.Check(in.Body.Token) {
		s.d.Limiter.Failure(limiterKey)
		s.audit(ctx, "setup.token_rejected", "", nil)
		if s.d.Container {
			return nil, huma.Error401Unauthorized("The setup token is not correct. Run 'docker compose exec hearthkeep hearthkeep setup-token' in the folder with compose.yaml to see it.")
		}
		return nil, huma.Error401Unauthorized("the setup token is not correct; run 'sudo hearthkeep setup-token' on the server to see it")
	}
	if err := auth.ValidatePassword(in.Body.Password); err != nil {
		return nil, problem(422, err)
	}
	hash, err := s.d.Hasher.Hash(ctx, in.Body.Password)
	if err != nil {
		return nil, err
	}
	u, err := s.d.Store.CreateFirstAdmin(ctx, in.Body.Username, hash)
	if errors.Is(err, store.ErrConflict) {
		return nil, huma.Error409Conflict("setup is already complete")
	}
	if err != nil {
		return nil, err
	}
	if err := s.d.SetupToken.Remove(); err != nil {
		s.d.Log.Warn("could not remove setup token file", "err", err)
	}
	s.d.Limiter.Success(limiterKey)
	if err := s.d.Gate.FirstOwner(ctx, visitorAddr(ctx)); err != nil {
		s.d.Log.Error("decide who reaches the panel", "err", err)
	}
	out, err := s.startSession(ctx, u)
	if err != nil {
		return nil, err
	}
	s.audit(ctx, "setup.completed", "user:"+strconv.FormatInt(u.ID, 10), map[string]any{"username": u.Username})
	s.d.Log.Info("first-run setup complete", "admin", u.Username, "ip", ri.IP)
	return out, nil
}

func (s *Server) login(ctx context.Context, in *loginInput) (*sessionOutput, error) {
	ri := httpx.Info(ctx)
	name := in.Body.Username
	if ok, wait := s.d.Limiter.Allow(ri.IP, name); !ok {
		s.audit(ctx, "auth.login_throttled", "", map[string]any{"username": name})
		return nil, tooMany(wait)
	}
	fail := func() (*sessionOutput, error) {
		s.d.Limiter.Failure(name)
		s.audit(ctx, "auth.login_failed", "", map[string]any{"username": name})
		return nil, errBadLogin
	}
	u, err := s.d.Store.UserByUsername(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		s.d.Hasher.DummyVerify(ctx, in.Body.Password)
		return fail()
	}
	if err != nil {
		return nil, err
	}
	rehash, err := s.d.Hasher.Verify(ctx, in.Body.Password, u.PasswordHash)
	if errors.Is(err, auth.ErrMismatch) || (err == nil && u.Disabled) {
		return fail()
	}
	if err != nil {
		return nil, err
	}
	recovery := false
	if u.TwoFactor {
		if in.Body.Code == "" {
			// The password was right; ask for the code without counting a
			// failure.
			return nil, errCodeRequired
		}
		ok, rec, err := s.checkSecondFactor(ctx, u, in.Body.Code)
		if err != nil {
			return nil, err
		}
		if !ok {
			s.d.Limiter.Failure(name)
			s.audit(ctx, "auth.login_failed", "", map[string]any{"username": name, "reason": "two-step code"})
			return nil, errBadCode
		}
		recovery = rec
	}
	s.d.Limiter.Success(name)
	if rehash {
		if h, err := s.d.Hasher.Hash(ctx, in.Body.Password); err == nil {
			_ = s.d.Store.SetPasswordHash(ctx, u.ID, h)
		}
	}
	out, err := s.startSession(ctx, u)
	if err != nil {
		return nil, err
	}
	uid := u.ID
	var details map[string]any
	if recovery {
		details = map[string]any{"recoveryCode": true}
	}
	if err := s.d.Store.Audit(ctx, store.AuditEntry{UserID: &uid, Username: u.Username, IP: ri.IP, Action: "auth.login", Details: details}); err != nil {
		s.d.Log.Error("audit write failed", "err", err)
	}
	return out, nil
}

func (s *Server) logout(ctx context.Context, _ *struct{}) (*logoutOutput, error) {
	ri := httpx.Info(ctx)
	if c := current(ctx); c != nil {
		if err := s.d.Store.DeleteSession(ctx, c.Session.IDHash); err != nil {
			return nil, err
		}
		s.audit(ctx, "auth.logout", "", nil)
	}
	return &logoutOutput{SetCookie: auth.ClearCookie(ri.Secure).String()}, nil
}

func (s *Server) sessionBody(ctx context.Context, u store.User, csrf string) SessionBody {
	b := SessionBody{User: userView(u), CSRFToken: csrf, Version: version.Version, Permissions: []string{}}
	// Not the cached set: at sign-in the request has no session yet.
	set, err := s.perms(context.WithValue(ctx, permKey{}, (*permCache)(nil)), &auth.Current{User: u})
	if err != nil {
		s.d.Log.Error("could not load permissions", "user", u.Username, "err", err)
		return b
	}
	b.Permissions = permStrings(set.Panel())
	b.TwoFactorSetupRequired = s.mustSetUpTwoFactor(ctx, u)
	return b
}
