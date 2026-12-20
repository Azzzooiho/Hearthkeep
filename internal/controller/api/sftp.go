// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// SFTPInfo describes the SFTP server for people setting up a client.
type SFTPInfo struct {
	Port        int    `json:"port"`
	Fingerprint string `json:"fingerprint" doc:"The host key's SHA-256 fingerprint, to check on first connection"`
}

type sftpOutput struct {
	Body struct {
		Enabled bool `json:"enabled"`
		SFTPInfo
		Username string `json:"username" doc:"Sign in with this and your panel password"`
	}
}

func (s *Server) registerSFTP(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "getSFTP", Method: http.MethodGet, Path: "/sftp", Tags: []string{"Files"},
		Summary: "How to connect with an SFTP app", Security: sessionSecurity, Errors: []int{401},
	}, func(ctx context.Context, _ *struct{}) (*sftpOutput, error) {
		cur, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		out := &sftpOutput{}
		out.Body.Username = cur.User.Username
		if s.d.SFTP != nil {
			out.Body.Enabled = true
			out.Body.SFTPInfo = *s.d.SFTP
		}
		return out, nil
	})
}
