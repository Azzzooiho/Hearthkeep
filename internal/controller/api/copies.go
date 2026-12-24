// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
)

// CopiedServerView is a server with copies on the backup disk.
type CopiedServerView struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Game   string    `json:"game" doc:"The template's name, or its ID when the panel does not have it"`
	EULA   string    `json:"eula,omitempty" doc:"Link to the licence to accept before bringing the server back"`
	CanAdd bool      `json:"canAdd" doc:"The panel knows the game"`
	Known  bool      `json:"known" doc:"The panel still has this server"`
	Copies int       `json:"copies"`
	Size   int64     `json:"size"`
	Newest time.Time `json:"newest"`
}

// BackupDiskView is the state of the backup disk.
type BackupDiskView struct {
	Enabled   bool               `json:"enabled"`
	State     string             `json:"state" enum:"absent,ready,failed"`
	Total     uint64             `json:"total"`
	Free      uint64             `json:"free"`
	Retention RetentionView      `json:"retention"`
	Problem   string             `json:"problem,omitempty" enum:"missing,broken,full,failed"`
	Detail    string             `json:"detail,omitempty"`
	Copying   string             `json:"copying,omitempty" doc:"Name of the server whose backup is being copied"`
	Waiting   int                `json:"waiting" doc:"Backups that still have to be copied"`
	Servers   []CopiedServerView `json:"servers"`
}

type backupDiskOutput struct{ Body BackupDiskView }

func (s *Server) backupDisk(ctx context.Context) (*backupDiskOutput, error) {
	st, err := s.d.Instances.CopyStatus(ctx)
	if err != nil {
		return nil, err
	}
	v := BackupDiskView{
		Enabled: st.Enabled, State: st.State, Total: st.Total, Free: st.Free, Problem: st.Problem, Detail: st.Detail,
		Retention: RetentionView{KeepLast: st.Rules.KeepLast, KeepDaily: st.Rules.KeepDaily}, Copying: st.Copying, Waiting: st.Waiting,
		Servers: make([]CopiedServerView, len(st.Servers)),
	}
	for i, c := range st.Servers {
		v.Servers[i] = CopiedServerView{ID: c.ID, Name: c.Name, Game: c.Template, Known: c.Known, Copies: c.Copies, Size: c.Size, Newest: c.Newest}
		if t, ok := s.d.Instances.Templates().Get(c.Template); ok {
			v.Servers[i].Game, v.Servers[i].CanAdd = t.Name, true
			if t.EULA != nil {
				v.Servers[i].EULA = t.EULA.URL
			}
		}
	}
	return &backupDiskOutput{Body: v}, nil
}

func (s *Server) registerCopies(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security = sessionSecurity
		op.Tags = []string{"Backups"}
		return op
	}
	m := func() *instances.Manager { return s.d.Instances }

	huma.Register(api, reg(huma.Operation{
		OperationID: "getBackupDisk", Method: http.MethodGet, Path: "/backup-disk",
		Summary: "Show the backup disk and the servers that have copies on it", Errors: []int{401, 403},
	}), func(ctx context.Context, _ *struct{}) (*backupDiskOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		return s.backupDisk(ctx)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "setBackupDisk", Method: http.MethodPut, Path: "/backup-disk",
		Summary:     "Turn copying on or off and set how many copies of each server are kept",
		Description: "Copies the new rule does not keep are deleted at the next round.",
		Errors:      []int{401, 403, 422},
	}), func(ctx context.Context, in *struct {
		Body struct {
			Enabled   bool          `json:"enabled"`
			Retention RetentionView `json:"retention"`
		}
	}) (*backupDiskOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		r := instances.CopyRules{KeepLast: in.Body.Retention.KeepLast, KeepDaily: in.Body.Retention.KeepDaily}
		if err := m().SetCopies(ctx, in.Body.Enabled, r); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "backup.copy_settings", "", map[string]any{"enabled": in.Body.Enabled, "keep_last": r.KeepLast, "keep_daily": r.KeepDaily})
		return s.backupDisk(ctx)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "checkBackupDisk", Method: http.MethodPost, Path: "/backup-disk/check",
		Summary: "Look at the backup disk now and copy what is missing", Errors: []int{401, 403},
	}), func(ctx context.Context, _ *struct{}) (*backupDiskOutput, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		m().CheckCopyDisk(ctx)
		return s.backupDisk(ctx)
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "bringBackServer", Method: http.MethodPost, Path: "/backup-disk/servers/{id}", DefaultStatus: http.StatusAccepted,
		Summary: "Make a server again from its newest copy on the backup disk", Errors: []int{401, 403, 404, 409, 422, 502},
	}), func(ctx context.Context, in *struct {
		ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
		Body struct {
			AcceptEULA bool `json:"acceptEula,omitempty"`
		}
	}) (*instanceOutput, error) {
		cur, err := requireAdmin(ctx)
		if err != nil {
			return nil, err
		}
		inst, err := m().BringBack(ctx, in.ID, "", in.Body.AcceptEULA, cur.User.Username)
		if err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "backup.bring_back", "instance:"+inst.ID, map[string]any{"name": inst.Name})
		return &instanceOutput{Body: s.instanceView(ctx, inst)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteCopiedServer", Method: http.MethodDelete, Path: "/backup-disk/servers/{id}", DefaultStatus: http.StatusNoContent,
		Summary: "Delete all copies of a server the panel no longer has", Errors: []int{401, 403, 404, 409, 502},
	}), func(ctx context.Context, in *struct {
		ID string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$"`
	}) (*struct{}, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if err := m().DeleteCopiedServer(ctx, in.ID); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "backup.copies_delete", "instance:"+in.ID, nil)
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "restoreBackupCopy", Method: http.MethodPost, Path: "/instances/{id}/backup-copies/{backupId}/restore", DefaultStatus: http.StatusAccepted,
		Summary: "Restore a backup from the backup disk", Description: "Works like restoring a backup. The copy is checked first.",
		Errors: []int{401, 403, 404, 409},
	}), func(ctx context.Context, in *restoreInput) (*instanceOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.Backups)
		if err != nil {
			return nil, err
		}
		if _, err := m().Restore(ctx, in.ID, instances.RestoreRequest{
			BackupID: in.BackupID, Safety: in.Body.SafetyBackup, By: cur.User.Username, FromCopy: true,
		}); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "backup.restore", "instance:"+in.ID, map[string]any{"backup": in.BackupID, "safety_backup": in.Body.SafetyBackup, "from_disk": true})
		inst, err := m().Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		return &instanceOutput{Body: s.instanceView(ctx, inst)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteBackupCopy", Method: http.MethodDelete, Path: "/instances/{id}/backup-copies/{backupId}", DefaultStatus: http.StatusNoContent,
		Summary: "Delete a copy whose backup is gone", Description: "Only administrators can, so that nobody else can remove a server's last backup.",
		Errors: []int{401, 403, 404, 409, 502},
	}), func(ctx context.Context, in *backupPath) (*struct{}, error) {
		if _, err := requireAdmin(ctx); err != nil {
			return nil, err
		}
		if err := m().DeleteCopy(ctx, in.ID, in.BackupID); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "backup.copy_delete", "instance:"+in.ID, map[string]any{"backup": in.BackupID})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "downloadBackupCopy", Method: http.MethodGet, Path: "/instances/{id}/backup-copies/{backupId}/download",
		Summary: "Download a backup from the backup disk (.tar.zst)", Errors: []int{401, 403, 404},
		Responses: map[string]*huma.Response{"200": {
			Description: "The archive",
			Content:     map[string]*huma.MediaType{"application/zstd": {}},
		}},
	}), func(ctx context.Context, in *backupPath) (*huma.StreamResponse, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Backups); err != nil {
			return nil, err
		}
		inst, err := m().Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		b, err := m().GetCopy(in.ID, in.BackupID)
		if err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "backup.download", "instance:"+in.ID, map[string]any{"backup": in.BackupID, "from_disk": true})
		name := backupFileName(inst.Name, b.CreatedAt)
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			hc.SetHeader("Content-Type", "application/zstd")
			hc.SetHeader("Content-Length", strconv.FormatInt(b.Size, 10))
			hc.SetHeader("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
			hc.SetHeader("X-Content-Type-Options", "nosniff")
			if err := m().DownloadBackup(hc.Context(), in.ID, in.BackupID, true, hc.BodyWriter()); err != nil {
				s.d.Log.Warn("download from the backup disk failed", "instance", in.ID, "backup", in.BackupID, "err", err)
			}
		}}, nil
	})
}
