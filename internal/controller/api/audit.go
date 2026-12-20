// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// AuditView is one entry of the audit log.
type AuditView struct {
	ID       int64          `json:"id"`
	Time     time.Time      `json:"time"`
	Username string         `json:"username" doc:"Who did it; empty for the panel itself."`
	IP       string         `json:"ip"`
	Action   string         `json:"action" doc:"What happened, e.g. auth.login or instance.start."`
	Target   string         `json:"target" doc:"What it happened to, e.g. instance:abc123 or user:4."`
	Details  map[string]any `json:"details"`
}

func (s *Server) registerAudit(api huma.API) {
	type auditOut struct {
		Body struct {
			Entries []AuditView `json:"entries"`
			// Next pages backwards: pass it as before for older entries.
			Next int64 `json:"next,omitempty"`
		}
	}
	huma.Register(api, huma.Operation{
		OperationID: "listAudit", Method: http.MethodGet, Path: "/audit",
		Summary:     "Audit log",
		Description: "Who did what, newest first. Entries are kept for a year.",
		Tags:        []string{"Security"}, Security: sessionSecurity, Errors: []int{401, 403},
	}, func(ctx context.Context, in *struct {
		Username string `query:"username" maxLength:"64"`
		Action   string `query:"action" maxLength:"64" doc:"An action, or a group ending in a dot such as auth."`
		Target   string `query:"target" maxLength:"128"`
		Before   int64  `query:"before" minimum:"0"`
		Limit    int    `query:"limit" minimum:"0" maximum:"500" default:"100"`
	}) (*auditOut, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		es, err := s.d.Store.FindAudit(ctx, store.AuditFilter{
			Username: in.Username, Action: in.Action, Target: in.Target, BeforeID: in.Before, Limit: in.Limit,
		})
		if err != nil {
			return nil, err
		}
		out := &auditOut{}
		out.Body.Entries = make([]AuditView, 0, len(es))
		for _, e := range es {
			d := e.Details
			if d == nil {
				d = map[string]any{}
			}
			out.Body.Entries = append(out.Body.Entries, AuditView{
				ID: e.ID, Time: e.TS, Username: e.Username, IP: e.IP, Action: e.Action, Target: e.Target, Details: d,
			})
		}
		limit := in.Limit
		if limit <= 0 {
			limit = 100
		}
		if len(es) == limit {
			out.Body.Next = es[len(es)-1].ID
		}
		return out, nil
	})
}
