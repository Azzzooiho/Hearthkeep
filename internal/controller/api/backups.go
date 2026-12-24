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
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// BackupView is a backup as the API shows it.
type BackupView struct {
	ID     string `json:"id"`
	Kind   string `json:"kind" enum:"manual,scheduled,pre-update,pre-restore"`
	Status string `json:"status" enum:"running,ok,failed"`
	Note   string `json:"note"`
	// Files and Bytes describe the backed-up data; Size is the archive.
	Files      int64      `json:"files"`
	Bytes      int64      `json:"bytes"`
	Size       int64      `json:"size"`
	SHA256     string     `json:"sha256" doc:"SHA-256 of the archive"`
	Pinned     bool       `json:"pinned" doc:"Pinned backups are never removed automatically"`
	Error      string     `json:"error,omitempty"`
	CreatedBy  string     `json:"createdBy" doc:"Who asked for it; empty for the panel itself"`
	CreatedAt  time.Time  `json:"createdAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Copied     bool       `json:"copied" doc:"There is also a copy on the backup disk"`
}

func backupView(b store.Backup) BackupView {
	return BackupView{
		ID: b.ID, Kind: b.Kind, Status: b.Status, Note: b.Note, Files: b.Files, Bytes: b.Bytes, Size: b.Size,
		SHA256: b.SHA256, Pinned: b.Pinned, Error: b.Error, CreatedBy: b.CreatedBy, CreatedAt: b.CreatedAt, FinishedAt: b.FinishedAt,
	}
}

// RetentionView is a backup retention policy.
type RetentionView struct {
	KeepLast  int `json:"keepLast" minimum:"1" maximum:"100" doc:"Keep this many of the newest backups"`
	KeepDaily int `json:"keepDaily" minimum:"0" maximum:"365" doc:"Also keep the newest backup of each of this many recent days"`
}

type backupListOutput struct {
	Body struct {
		Backups    []BackupView  `json:"backups"`
		OnlyOnDisk []BackupView  `json:"onlyOnDisk" doc:"Copies on the backup disk whose backup is gone from the panel's own disk"`
		Retention  RetentionView `json:"retention"`
	}
}

type backupOutput struct {
	Body BackupView
}

type backupPath struct {
	ID       string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	BackupID string `path:"backupId" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Backup ID"`
}

type createBackupInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Note string `json:"note,omitempty" maxLength:"200" doc:"A note to recognise the backup by"`
	}
}

type retentionInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body RetentionView
}

type pinInput struct {
	ID       string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	BackupID string `path:"backupId" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Backup ID"`
	Body     struct {
		Pinned bool `json:"pinned"`
	}
}

type restoreInput struct {
	ID       string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	BackupID string `path:"backupId" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Backup ID"`
	Body     struct {
		SafetyBackup bool `json:"safetyBackup" doc:"Back up the current files first, so the restore can be undone"`
	}
}

func (s *Server) registerBackups(api huma.API) {
	reg := func(op huma.Operation) huma.Operation {
		op.Security = sessionSecurity
		op.Tags = []string{"Backups"}
		return op
	}
	m := func() *instances.Manager { return s.d.Instances }

	huma.Register(api, reg(huma.Operation{
		OperationID: "listBackups", Method: http.MethodGet, Path: "/instances/{id}/backups",
		Summary: "List an instance's backups and retention policy", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *idPath) (*backupListOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Backups); err != nil {
			return nil, err
		}
		inst, err := m().Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		out, err := s.backupList(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		out.Body.Retention = RetentionView{KeepLast: inst.BackupKeepLast, KeepDaily: inst.BackupKeepDaily}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "createBackup", Method: http.MethodPost, Path: "/instances/{id}/backups", DefaultStatus: http.StatusAccepted,
		Summary: "Back up an instance",
		Description: "Starts the backup and returns it with status \"running\". A running server is told to save its world " +
			"first. Follow progress in the console or by listing backups.",
		Errors: []int{401, 403, 404, 409, 422},
	}), func(ctx context.Context, in *createBackupInput) (*backupOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.Backups)
		if err != nil {
			return nil, err
		}
		b, _, err := m().Backup(ctx, in.ID, instances.BackupRequest{Kind: store.BackupManual, Note: in.Body.Note, By: cur.User.Username})
		if err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "backup.create", "instance:"+in.ID, map[string]any{"backup": b.ID, "note": b.Note})
		return &backupOutput{Body: backupView(b)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "setBackupRetention", Method: http.MethodPut, Path: "/instances/{id}/backups/retention",
		Summary: "Change how many backups are kept", Description: "Backups the new policy does not keep are deleted at once.",
		Errors: []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *retentionInput) (*backupListOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Backups); err != nil {
			return nil, err
		}
		if err := m().SetBackupRetention(ctx, in.ID, in.Body.KeepLast, in.Body.KeepDaily); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "backup.retention", "instance:"+in.ID, map[string]any{"keep_last": in.Body.KeepLast, "keep_daily": in.Body.KeepDaily})
		out, err := s.backupList(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		out.Body.Retention = in.Body
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "updateBackup", Method: http.MethodPatch, Path: "/instances/{id}/backups/{backupId}",
		Summary: "Pin or unpin a backup", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *pinInput) (*backupOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Backups); err != nil {
			return nil, err
		}
		b, err := m().PinBackup(ctx, in.ID, in.BackupID, in.Body.Pinned)
		if err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "backup.pin", "instance:"+in.ID, map[string]any{"backup": in.BackupID, "pinned": in.Body.Pinned})
		return &backupOutput{Body: backupView(b)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteBackup", Method: http.MethodDelete, Path: "/instances/{id}/backups/{backupId}", DefaultStatus: http.StatusNoContent,
		Summary: "Delete a backup", Errors: []int{401, 403, 404, 409, 502},
	}), func(ctx context.Context, in *backupPath) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Backups); err != nil {
			return nil, err
		}
		if err := m().DeleteBackup(ctx, in.ID, in.BackupID); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "backup.delete", "instance:"+in.ID, map[string]any{"backup": in.BackupID})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "restoreBackup", Method: http.MethodPost, Path: "/instances/{id}/backups/{backupId}/restore", DefaultStatus: http.StatusAccepted,
		Summary: "Restore a backup",
		Description: "Replaces the stopped server's files with the backup's. Starts the restore and returns; " +
			"follow progress in the console or by polling the instance.",
		Errors: []int{401, 403, 404, 409},
	}), func(ctx context.Context, in *restoreInput) (*instanceOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.Backups)
		if err != nil {
			return nil, err
		}
		if _, err := m().Restore(ctx, in.ID, instances.RestoreRequest{BackupID: in.BackupID, Safety: in.Body.SafetyBackup, By: cur.User.Username}); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "backup.restore", "instance:"+in.ID, map[string]any{"backup": in.BackupID, "safety_backup": in.Body.SafetyBackup})
		inst, err := m().Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		return &instanceOutput{Body: s.instanceView(ctx, inst)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "downloadBackup", Method: http.MethodGet, Path: "/instances/{id}/backups/{backupId}/download",
		Summary: "Download a backup archive (.tar.zst)", Errors: []int{401, 403, 404, 409},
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
		b, err := m().GetBackup(ctx, in.ID, in.BackupID)
		if err != nil {
			return nil, s.instErr(err)
		}
		if b.Status != store.BackupOK {
			return nil, huma.Error409Conflict("only a finished backup can be downloaded")
		}
		s.audit(ctx, "backup.download", "instance:"+in.ID, map[string]any{"backup": in.BackupID})
		name := backupFileName(inst.Name, b.CreatedAt)
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			hc.SetHeader("Content-Type", "application/zstd")
			hc.SetHeader("Content-Length", strconv.FormatInt(b.Size, 10))
			hc.SetHeader("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
			hc.SetHeader("X-Content-Type-Options", "nosniff")
			if err := m().DownloadBackup(hc.Context(), in.ID, in.BackupID, false, hc.BodyWriter()); err != nil {
				s.d.Log.Warn("backup download failed", "instance", in.ID, "backup", in.BackupID, "err", err)
			}
		}}, nil
	})
}

// backupList returns a server's backups, and the copies on the backup disk
// that have no backup any more.
func (s *Server) backupList(ctx context.Context, id string) (*backupListOutput, error) {
	list, err := s.d.Instances.Backups(ctx, id)
	if err != nil {
		return nil, s.instErr(err)
	}
	copies, err := s.d.Instances.Copies(ctx, id)
	if err != nil {
		return nil, s.instErr(err)
	}
	copied := map[string]bool{}
	for _, c := range copies {
		copied[c.ID] = true
	}
	out := &backupListOutput{}
	out.Body.Backups, out.Body.OnlyOnDisk = make([]BackupView, len(list)), []BackupView{}
	here := map[string]bool{}
	for i, b := range list {
		here[b.ID] = true
		out.Body.Backups[i] = backupView(b)
		out.Body.Backups[i].Copied = copied[b.ID]
	}
	for _, c := range copies {
		if !here[c.ID] {
			v := backupView(c)
			v.Copied = true
			out.Body.OnlyOnDisk = append(out.Body.OnlyOnDisk, v)
		}
	}
	return out, nil
}

// backupFileName names a downloaded backup after its server and time.
func backupFileName(server string, at time.Time) string {
	return safeFileName(server) + "-" + at.Local().Format("2006-01-02-1504") + ".tar.zst"
}

// safeFileName keeps only characters that are safe in a file name.
func safeFileName(name string) string {
	safe := make([]rune, 0, len(name))
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			safe = append(safe, r)
		case r == ' ' || r == '.':
			safe = append(safe, '-')
		}
	}
	if len(safe) == 0 {
		return "server"
	}
	return string(safe)
}
