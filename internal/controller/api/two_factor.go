// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"rsc.io/qr"

	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

const recoveryCodeCount = 10

var (
	errCodeRequired = &huma.ErrorModel{
		Status: http.StatusUnauthorized, Title: "Two-step code required",
		Detail: "enter the code from your authenticator app",
		Errors: []*huma.ErrorDetail{{Location: "body.code", Message: "required"}},
	}
	errBadCode = &huma.ErrorModel{
		Status: http.StatusUnauthorized, Title: "Unauthorized",
		Detail: "the two-step code is not correct",
		Errors: []*huma.ErrorDetail{{Location: "body.code", Message: "not correct"}},
	}
)

// TwoFactorPolicy returns who must use two-step login.
func (s *Server) TwoFactorPolicy(ctx context.Context) string {
	if p := s.policy.Load(); p != nil {
		return *p
	}
	v := auth.TwoFactorPolicy(ctx, s.d.Store)
	s.policy.Store(&v)
	return v
}

func (s *Server) twoFactorRequiredFor(ctx context.Context, u store.User) bool {
	return auth.TwoFactorRequired(s.TwoFactorPolicy(ctx), u)
}

func (s *Server) mustSetUpTwoFactor(ctx context.Context, u store.User) bool {
	return !u.TwoFactor && s.twoFactorRequiredFor(ctx, u)
}

// twoFactorGate lets a signed-in user who must turn on two-step login use
// only their session and two-step login settings until they do.
func (s *Server) twoFactorGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := current(r.Context())
		if cur != nil && !gateExempt(r.URL.Path) && s.mustSetUpTwoFactor(r.Context(), cur.User) {
			writeProblem(w, http.StatusForbidden, "turn on two-step login for your account first (Your account page)")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// gateExempt lists what someone who still has to turn on two-step login
// may use: the sign-in and two-step setup endpoints and the panel status.
func gateExempt(p string) bool {
	p = path.Clean(p)
	return strings.HasPrefix(p, Prefix+"/auth/") || p == Prefix+"/status"
}

// checkSecondFactor checks a code from the app or a recovery code.
func (s *Server) checkSecondFactor(ctx context.Context, u store.User, code string) (ok, recovery bool, err error) {
	ok, recovery, err = auth.CheckSecondFactor(ctx, s.d.Store, s.d.Box, u.ID, code, time.Now())
	if recovery {
		left, _ := s.d.Store.RecoveryCodesLeft(ctx, u.ID)
		s.audit(ctx, "auth.recovery_code_used", "user:"+strconv.FormatInt(u.ID, 10), map[string]any{"username": u.Username, "left": left})
	}
	return ok, recovery, err
}

// checkPassword verifies the signed-in user's password for a sensitive
// change, with the login throttle.
func (s *Server) checkPassword(ctx context.Context, u store.User, password string) error {
	key := u.Username
	if ok, wait := s.d.Limiter.Allow("user:"+key, key); !ok {
		return tooMany(wait)
	}
	if _, err := s.d.Hasher.Verify(ctx, password, u.PasswordHash); err != nil {
		if errors.Is(err, auth.ErrMismatch) {
			s.d.Limiter.Failure(key)
			return huma.Error401Unauthorized("the password is not correct")
		}
		return err
	}
	return nil
}

func newRecoveryCodes() ([]string, [][]byte) {
	codes := auth.NewRecoveryCodes(recoveryCodeCount)
	hashes := make([][]byte, len(codes))
	for i, c := range codes {
		hashes[i] = auth.HashRecoveryCode(c)
	}
	return codes, hashes
}

// checkOwnPassword asks an administrator for their own password before
// something that would hand the panel to whoever sits at their computer.
func (s *Server) checkOwnPassword(ctx context.Context, u store.User, password string) error {
	if password == "" {
		return huma.Error422UnprocessableEntity("enter your own password to do this")
	}
	if err := s.checkPassword(ctx, u, password); err != nil {
		return err
	}
	s.d.Limiter.Success(u.Username)
	return nil
}

// checkBoth asks for the password and a second step. With the password alone,
// someone who found it out could switch the second step off.
func (s *Server) checkBoth(ctx context.Context, u store.User, password, code string) error {
	if err := s.checkPassword(ctx, u, password); err != nil {
		return err
	}
	if !u.TwoFactor {
		s.d.Limiter.Success(u.Username)
		return nil
	}
	if code == "" {
		return huma.Error422UnprocessableEntity("enter a code from your app, or a recovery code")
	}
	ok, _, err := s.checkSecondFactor(ctx, u, code)
	if err != nil {
		return err
	}
	if !ok {
		s.d.Limiter.Failure(u.Username)
		return huma.Error422UnprocessableEntity("the code is not correct; check the phone's clock and try the newest code")
	}
	s.d.Limiter.Success(u.Username)
	return nil
}

type passwordCodeBody struct {
	Body struct {
		Password string `json:"password" minLength:"1" maxLength:"512"`
		Code     string `json:"code,omitempty" maxLength:"32" doc:"From the app, or a recovery code. Needed while two-step login is on."`
	}
}

type passwordBody struct {
	Body struct {
		Password string `json:"password" minLength:"1" maxLength:"512"`
	}
}

type recoveryCodesOut struct {
	Body struct {
		RecoveryCodes []string `json:"recoveryCodes" doc:"Shown only now. Each works once instead of a code."`
	}
}

func (s *Server) registerTwoFactor(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Tags = []string{"Auth"}
		op.Security = sessionSecurity
		return op
	}

	type statusOut struct {
		Body struct {
			Enabled           bool `json:"enabled"`
			Required          bool `json:"required" doc:"The panel requires two-step login for this account."`
			RecoveryCodesLeft int  `json:"recoveryCodesLeft"`
		}
	}
	huma.Register(api, reg(huma.Operation{
		OperationID: "getTwoFactor", Method: http.MethodGet, Path: "/auth/two-factor",
		Summary: "Your two-step login status", Errors: []int{401},
	}), func(ctx context.Context, _ *struct{}) (*statusOut, error) {
		cur, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		out := &statusOut{}
		out.Body.Enabled = cur.User.TwoFactor
		out.Body.Required = s.twoFactorRequiredFor(ctx, cur.User)
		if cur.User.TwoFactor {
			if out.Body.RecoveryCodesLeft, err = s.d.Store.RecoveryCodesLeft(ctx, cur.User.ID); err != nil {
				return nil, err
			}
		}
		return out, nil
	})

	type setupOut struct {
		Body struct {
			Secret string `json:"secret" doc:"For typing into the app by hand."`
			URI    string `json:"uri" doc:"otpauth:// link, as in the QR code."`
			QRCode string `json:"qrCode" doc:"The link as a PNG data: URL."`
		}
	}
	huma.Register(api, reg(huma.Operation{
		OperationID: "setUpTwoFactor", Method: http.MethodPost, Path: "/auth/two-factor/setup",
		Summary:     "Start turning on two-step login",
		Description: "Makes a new secret for an authenticator app. It is used once confirmed with POST /auth/two-factor/enable.",
		Errors:      []int{401, 409, 429},
	}), func(ctx context.Context, in *passwordBody) (*setupOut, error) {
		cur, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		if cur.User.TwoFactor {
			return nil, huma.Error409Conflict("two-step login is already on; turn it off first to use a new app")
		}
		if err := s.checkPassword(ctx, cur.User, in.Body.Password); err != nil {
			return nil, err
		}
		secret := auth.NewTOTPSecret()
		if err := s.d.Store.SetPendingTOTP(ctx, s.d.Box, cur.User.ID, secret); err != nil {
			return nil, err
		}
		uri := auth.TOTPURI("Hearthkeep", cur.User.Username, secret)
		code, err := qr.Encode(uri, qr.M)
		if err != nil {
			return nil, err
		}
		out := &setupOut{}
		out.Body.Secret = auth.TOTPSecretText(secret)
		out.Body.URI = uri
		out.Body.QRCode = "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "enableTwoFactor", Method: http.MethodPost, Path: "/auth/two-factor/enable",
		Summary: "Confirm the app's code and turn two-step login on", Errors: []int{401, 409, 422, 429},
	}), func(ctx context.Context, in *struct {
		Body struct {
			Code string `json:"code" minLength:"6" maxLength:"8"`
		}
	}) (*recoveryCodesOut, error) {
		cur, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		if cur.User.TwoFactor {
			return nil, huma.Error409Conflict("two-step login is already on")
		}
		key := cur.User.Username
		if ok, wait := s.d.Limiter.Allow("user:"+key, key); !ok {
			return nil, tooMany(wait)
		}
		secret, err := s.d.Store.PendingTOTP(ctx, s.d.Box, cur.User.ID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error409Conflict("start with POST /auth/two-factor/setup")
		}
		if err != nil {
			return nil, err
		}
		step, ok := auth.VerifyTOTP(secret, in.Body.Code, time.Now(), 0)
		if !ok {
			s.d.Limiter.Failure(key)
			return nil, huma.Error422UnprocessableEntity("the code is not correct; check the phone's clock and try the newest code")
		}
		codes, hashes := newRecoveryCodes()
		if err := s.d.Store.EnableTOTP(ctx, s.d.Box, cur.User.ID, secret, step, hashes); err != nil {
			return nil, err
		}
		s.audit(ctx, "auth.two_factor_enabled", "user:"+strconv.FormatInt(cur.User.ID, 10), nil)
		out := &recoveryCodesOut{}
		out.Body.RecoveryCodes = codes
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "disableTwoFactor", Method: http.MethodPost, Path: "/auth/two-factor/disable", DefaultStatus: http.StatusNoContent,
		Summary: "Turn two-step login off", Errors: []int{401, 409, 429},
	}), func(ctx context.Context, in *passwordCodeBody) (*struct{}, error) {
		cur, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		if s.twoFactorRequiredFor(ctx, cur.User) {
			return nil, huma.Error409Conflict("the panel requires two-step login for your account")
		}
		if err := s.checkBoth(ctx, cur.User, in.Body.Password, in.Body.Code); err != nil {
			return nil, err
		}
		if err := s.d.Store.DisableTOTP(ctx, cur.User.ID); err != nil {
			return nil, err
		}
		s.audit(ctx, "auth.two_factor_disabled", "user:"+strconv.FormatInt(cur.User.ID, 10), nil)
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "newRecoveryCodes", Method: http.MethodPost, Path: "/auth/two-factor/recovery-codes",
		Summary: "Replace your recovery codes", Description: "The old codes stop working.", Errors: []int{401, 409, 429},
	}), func(ctx context.Context, in *passwordCodeBody) (*recoveryCodesOut, error) {
		cur, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		if !cur.User.TwoFactor {
			return nil, huma.Error409Conflict("two-step login is off")
		}
		if err := s.checkBoth(ctx, cur.User, in.Body.Password, in.Body.Code); err != nil {
			return nil, err
		}
		codes, hashes := newRecoveryCodes()
		if err := s.d.Store.ReplaceRecoveryCodes(ctx, cur.User.ID, hashes); err != nil {
			return nil, err
		}
		s.audit(ctx, "auth.recovery_codes_replaced", "user:"+strconv.FormatInt(cur.User.ID, 10), nil)
		out := &recoveryCodesOut{}
		out.Body.RecoveryCodes = codes
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "resetUserTwoFactor", Method: http.MethodDelete, Path: "/users/{userId}/two-factor", DefaultStatus: http.StatusNoContent,
		Summary: "Turn off a user's two-step login", Description: "For a user who lost their phone and recovery codes. They are signed out everywhere.",
		Tags: []string{"Users"}, Security: sessionSecurity, Errors: []int{401, 403, 404, 422, 429},
	}, func(ctx context.Context, in *struct {
		UserID int64 `path:"userId" minimum:"1"`
		Body   struct {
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
		if err := s.d.Store.DisableTOTP(ctx, u.ID); err != nil {
			return nil, err
		}
		if err := s.d.Store.DeleteUserSessions(ctx, u.ID); err != nil {
			return nil, err
		}
		s.audit(ctx, "user.two_factor_reset", "user:"+strconv.FormatInt(u.ID, 10), map[string]any{"user": u.Username})
		return nil, nil
	})

	type securityBody struct {
		RequireTwoFactor string `json:"requireTwoFactor" enum:"off,admins,everyone" doc:"Who must use two-step login."`
	}
	type securityOut struct{ Body securityBody }
	huma.Register(api, huma.Operation{
		OperationID: "getSecuritySettings", Method: http.MethodGet, Path: "/security",
		Summary: "Panel security settings", Tags: []string{"Security"}, Security: sessionSecurity, Errors: []int{401, 403},
	}, func(ctx context.Context, _ *struct{}) (*securityOut, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		return &securityOut{Body: securityBody{RequireTwoFactor: s.TwoFactorPolicy(ctx)}}, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "setSecuritySettings", Method: http.MethodPut, Path: "/security",
		Summary:     "Change panel security settings",
		Description: "Requiring two-step login needs it on for your own account first, so you cannot lock yourself out.",
		Tags:        []string{"Security"}, Security: sessionSecurity, Errors: []int{401, 403, 409},
	}, func(ctx context.Context, in *struct{ Body securityBody }) (*securityOut, error) {
		cur, err := requireAdmin(ctx)
		if err != nil {
			return nil, err
		}
		v := in.Body.RequireTwoFactor
		if v != auth.TwoFactorOff && !cur.User.TwoFactor {
			return nil, huma.Error409Conflict("turn on two-step login for your own account first")
		}
		if err := s.d.Store.SetSetting(ctx, auth.TwoFactorPolicyKey, v); err != nil {
			return nil, err
		}
		s.policy.Store(&v)
		s.audit(ctx, "security.update", "", map[string]any{"requireTwoFactor": v})
		return &securityOut{Body: securityBody{RequireTwoFactor: v}}, nil
	})
}
