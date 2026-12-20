// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// SteamAccountView is a saved Steam login. The password is never returned.
type SteamAccountView struct {
	ID         string     `json:"id"`
	Username   string     `json:"username"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
}

// PromptView is a question an install is waiting on.
type PromptView struct {
	Kind    string    `json:"kind" enum:"steamGuard"`
	Message string    `json:"message"`
	Since   time.Time `json:"since"`
}

type steamAccountListOutput struct {
	Body struct {
		Accounts []SteamAccountView `json:"accounts"`
	}
}

type steamAccountOutput struct {
	Body SteamAccountView
}

type steamAccountCreateInput struct {
	Body struct {
		Username string `json:"username" minLength:"1" maxLength:"64" pattern:"^[A-Za-z0-9_.@-]+$" doc:"The Steam account name (not the profile name)."`
		Password string `json:"password" minLength:"1" maxLength:"256" doc:"Stored encrypted; never shown again."`
	}
}

type steamAccountIDPath struct {
	ID int64 `path:"id"`
}

type steamPasswordInput struct {
	ID   int64 `path:"id"`
	Body struct {
		Password string `json:"password" minLength:"1" maxLength:"256"`
	}
}

type promptAnswerInput struct {
	ID   string `path:"id"`
	Body struct {
		Answer string `json:"answer" minLength:"1" maxLength:"64" doc:"The Steam Guard code."`
	}
}

func steamView(a store.SteamAccount) SteamAccountView {
	return SteamAccountView{ID: strconv.FormatInt(a.ID, 10), Username: a.Username, CreatedAt: a.CreatedAt, LastUsedAt: a.LastUsedAt}
}

func (s *Server) registerSteam(api huma.API) {
	tags := []string{"Steam"}
	reg := func(op huma.Operation) huma.Operation {
		op.Security = sessionSecurity
		op.Tags = tags
		return op
	}

	huma.Register(api, reg(huma.Operation{
		OperationID: "listSteamAccounts", Method: http.MethodGet, Path: "/steam-accounts",
		Summary:     "List saved Steam accounts",
		Description: "Names only, for choosing the account a server downloads with. Passwords are never returned.",
		Errors:      []int{401},
	}), func(ctx context.Context, _ *struct{}) (*steamAccountListOutput, error) {
		if _, err := requireUser(ctx); err != nil {
			return nil, err
		}
		list, err := s.d.Store.SteamAccounts(ctx)
		if err != nil {
			return nil, err
		}
		out := &steamAccountListOutput{}
		out.Body.Accounts = []SteamAccountView{}
		for _, a := range list {
			out.Body.Accounts = append(out.Body.Accounts, steamView(a))
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "createSteamAccount", Method: http.MethodPost, Path: "/steam-accounts", DefaultStatus: http.StatusCreated,
		Summary: "Save a Steam account (admins)", Errors: []int{401, 403, 409, 422},
	}), func(ctx context.Context, in *steamAccountCreateInput) (*steamAccountOutput, error) {
		cur, err := requireAdmin(ctx)
		if err != nil {
			return nil, err
		}
		if s.d.Box == nil {
			return nil, huma.Error500InternalServerError("secrets are not available")
		}
		a, err := s.d.Store.CreateSteamAccount(ctx, in.Body.Username, cur.User.Username, func(id int64) ([]byte, error) {
			return s.d.Box.Seal([]byte(in.Body.Password), store.SteamAAD(id))
		})
		if errors.Is(err, store.ErrSteamAccountExists) {
			return nil, huma.Error409Conflict(err.Error())
		}
		if err != nil {
			return nil, err
		}
		s.audit(ctx, "steam_account.create", "steam_account:"+strconv.FormatInt(a.ID, 10), map[string]any{"username": a.Username})
		return &steamAccountOutput{Body: steamView(a)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "setSteamAccountPassword", Method: http.MethodPut, Path: "/steam-accounts/{id}/password", DefaultStatus: http.StatusNoContent,
		Summary: "Change a saved Steam account's password (admins)", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *steamPasswordInput) (*struct{}, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if s.d.Box == nil {
			return nil, huma.Error500InternalServerError("secrets are not available")
		}
		sealed, err := s.d.Box.Seal([]byte(in.Body.Password), store.SteamAAD(in.ID))
		if err != nil {
			return nil, err
		}
		if err := s.d.Store.SetSteamPassword(ctx, in.ID, sealed); errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("Steam account not found")
		} else if err != nil {
			return nil, err
		}
		s.audit(ctx, "steam_account.password", "steam_account:"+strconv.FormatInt(in.ID, 10), nil)
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteSteamAccount", Method: http.MethodDelete, Path: "/steam-accounts/{id}", DefaultStatus: http.StatusNoContent,
		Summary:     "Remove a saved Steam account (admins)",
		Description: "Also forgets the login Steam remembered for it, so using the account again asks for a Steam Guard code.",
		Errors:      []int{401, 403, 404},
	}), func(ctx context.Context, in *steamAccountIDPath) (*struct{}, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		a, err := s.d.Store.SteamAccount(ctx, in.ID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("Steam account not found")
		} else if err != nil {
			return nil, err
		}
		if err := s.d.Store.DeleteSteamAccount(ctx, in.ID); err != nil {
			return nil, err
		}
		if _, err := s.d.Agent.RemoveSteamProfile(ctx, connect.NewRequest(&agentv1.RemoveSteamProfileRequest{
			Profile: instances.SteamProfile(in.ID),
		})); err != nil {
			s.d.Log.Warn("remove Steam profile", "account", in.ID, "err", err)
		}
		s.audit(ctx, "steam_account.delete", "steam_account:"+strconv.FormatInt(in.ID, 10), map[string]any{"username": a.Username})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "answerInstancePrompt", Method: http.MethodPost, Path: "/instances/{id}/prompt", DefaultStatus: http.StatusNoContent,
		Summary: "Answer the question an install is waiting on (a Steam Guard code)", Tags: []string{"Instances"},
		Errors: []int{401, 403, 404, 409, 422},
	}), func(ctx context.Context, in *promptAnswerInput) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.InstanceManage); err != nil {
			return nil, err
		}
		err := s.d.Instances.AnswerPrompt(ctx, in.ID, in.Body.Answer)
		if errors.Is(err, instances.ErrNoPrompt) {
			return nil, huma.Error409Conflict(err.Error())
		}
		if err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "instance.prompt_answer", "instance:"+in.ID, nil)
		return nil, nil
	})
}

// checkSteamChoice lets only admins point a server at a saved Steam
// account: the account is the admin's, even though its password is never
// shown. Anyone may clear the choice.
func (s *Server) checkSteamChoice(cur *auth.Current, templateID string, current, values map[string]any) error {
	if cur == nil || cur.User.IsAdmin {
		return nil
	}
	t, ok := s.d.Instances.Templates().Get(templateID)
	if !ok {
		return nil
	}
	for k, v := range values {
		st := t.SettingByKey(k)
		if st == nil || st.Type != "steamAccount" {
			continue
		}
		next := templates.Format(v)
		if next != "" && next != templates.Format(current[k]) {
			return huma.Error403Forbidden("Only an administrator can choose a saved Steam account.")
		}
	}
	return nil
}
