// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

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
}
