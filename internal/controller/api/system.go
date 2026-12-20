// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/version"
)

// UpdateBody describes the running version and the newest release.
type UpdateBody struct {
	Current   string     `json:"current" doc:"Version of this panel."`
	Enabled   bool       `json:"enabled" doc:"False when updates.check is off in the configuration."`
	Latest    string     `json:"latest,omitempty" doc:"Newest published release, once checked."`
	Available bool       `json:"available" doc:"A newer release than this panel exists."`
	URL       string     `json:"url,omitempty" doc:"Release notes page."`
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
	Error     string     `json:"error,omitempty" doc:"Why the last check failed."`
}

type updateOutput struct {
	Body UpdateBody
}

// StatusBody is the public panel status.
type StatusBody struct {
	SetupRequired bool `json:"setupRequired" doc:"True until the first admin account has been created."`
}

type statusOutput struct {
	Body StatusBody
}

func (s *Server) registerSystem(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "getStatus",
		Method:      http.MethodGet,
		Path:        "/status",
		Summary:     "Public panel status",
		Description: "Unauthenticated. Tells the UI whether to show the first-run setup wizard.",
		Tags:        []string{"System"},
	}, func(ctx context.Context, _ *struct{}) (*statusOutput, error) {
		n, err := s.d.Store.CountUsers(ctx)
		if err != nil {
			return nil, err
		}
		return &statusOutput{Body: StatusBody{SetupRequired: n == 0}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getUpdate",
		Method:      http.MethodGet,
		Path:        "/system/update",
		Summary:     "Newer release check",
		Description: "Admins only. The panel asks GitHub once a day; this returns the last answer.",
		Tags:        []string{"System"},
	}, func(ctx context.Context, _ *struct{}) (*updateOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		b := UpdateBody{Current: version.Version}
		if s.d.Updates != nil {
			i := s.d.Updates.Info()
			b.Enabled, b.Latest, b.Available, b.URL, b.Error = true, i.Latest, i.Available, i.URL, i.Err
			if !i.CheckedAt.IsZero() {
				b.CheckedAt = &i.CheckedAt
			}
		}
		return &updateOutput{Body: b}, nil
	})
}
