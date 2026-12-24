// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/agent/backup"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// backupFile returns where a backup archive is kept.
func (a *Agent) backupFile(instanceID, backupID string) (string, error) {
	if !ValidID(instanceID) || !ValidID(backupID) {
		return "", connect.NewError(connect.CodeInvalidArgument, errors.New("invalid instance or backup id"))
	}
	if a.opts.BackupsDir == "" {
		return "", connect.NewError(connect.CodeUnavailable, errors.New("backups are not set up on this node"))
	}
	return filepath.Join(a.opts.BackupsDir, instanceID, backupID+backup.Ext), nil
}

// CreateBackup implements AgentService.CreateBackup.
func (a *Agent) CreateBackup(_ context.Context, req *connect.Request[agentv1.CreateBackupRequest]) (*connect.Response[agentv1.CreateBackupResponse], error) {
	file, err := a.backupFile(req.Msg.GetInstanceId(), req.Msg.GetBackupId())
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(file); err == nil {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("a backup with this id exists"))
	}
	d, err := a.dir(req.Msg.GetInstanceId())
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	opt := backup.Options{Exclude: req.Msg.GetExclude(), ExactDirs: req.Msg.GetExactDirs()}
	if ex := req.Msg.GetExact(); len(ex) > 0 {
		opt.Exact = make(map[string]int64, len(ex))
		for p, n := range ex {
			if n > 1<<50 {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("file length out of range"))
			}
			opt.Exact[path.Clean(p)] = int64(n)
		}
	}
	res, err := backup.Create(file, d.FS(), opt)
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.CreateBackupResponse{
		Files: uint64(res.Files), Bytes: uint64(res.Bytes), Size: uint64(res.Size), Sha256: res.SHA256, //nolint:gosec // non-negative
	}), nil
}

// RestoreBackup implements AgentService.RestoreBackup.
func (a *Agent) RestoreBackup(ctx context.Context, req *connect.Request[agentv1.RestoreBackupRequest]) (*connect.Response[agentv1.RestoreBackupResponse], error) {
	id := req.Msg.GetInstanceId()
	file, err := a.backupFile(id, req.Msg.GetBackupId())
	if err != nil {
		return nil, err
	}
	if req.Msg.GetFromCopy() {
		if file, err = a.copyFile(id, req.Msg.GetBackupId()); err != nil {
			return nil, err
		}
	}
	if _, err := os.Stat(file); err != nil {
		return nil, rpcErr(err)
	}
	if a.rt != nil {
		st, err := a.rt.Status(ctx, id)
		if err != nil {
			return nil, rpcErr(err)
		}
		if st.GetState() == agentv1.ContainerState_CONTAINER_STATE_RUNNING {
			return nil, rpcErr(ErrRunning)
		}
	}
	dataDir, err := a.prepare(id)
	if err != nil {
		return nil, rpcErr(err)
	}
	if req.Msg.GetFromCopy() {
		// The disk may have been lying in a drawer for a year.
		if err := backup.Check(ctx, file, req.Msg.GetSha256()); err != nil {
			return nil, rpcErr(err)
		}
	}
	st, err := backup.Restore(file, dataDir, req.Msg.GetKeep())
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.RestoreBackupResponse{Files: uint64(st.Files), Bytes: uint64(st.Bytes)}), nil //nolint:gosec // non-negative
}

// ReadBackup implements AgentService.ReadBackup.
func (a *Agent) ReadBackup(_ context.Context, req *connect.Request[agentv1.ReadBackupRequest], stream *connect.ServerStream[agentv1.ReadBackupResponse]) error {
	file, err := a.backupFile(req.Msg.GetInstanceId(), req.Msg.GetBackupId())
	if err != nil {
		return err
	}
	if req.Msg.GetFromCopy() {
		if file, err = a.copyFile(req.Msg.GetInstanceId(), req.Msg.GetBackupId()); err != nil {
			return err
		}
	}
	f, err := os.Open(file) //nolint:gosec // built from validated IDs
	if err != nil {
		return rpcErr(err)
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return rpcErr(err)
	}
	buf := make([]byte, maxChunk)
	first := true
	for {
		n, rerr := f.Read(buf)
		if n > 0 || first {
			msg := &agentv1.ReadBackupResponse{Data: buf[:n]}
			if first {
				msg.Size, first = uint64(fi.Size()), false //nolint:gosec // non-negative
			}
			if err := stream.Send(msg); err != nil {
				return err
			}
		}
		if errors.Is(rerr, io.EOF) {
			return nil
		}
		if rerr != nil {
			return rpcErr(rerr)
		}
	}
}

// DeleteBackup implements AgentService.DeleteBackup. Deleting a backup that
// is already gone is not an error.
func (a *Agent) DeleteBackup(_ context.Context, req *connect.Request[agentv1.DeleteBackupRequest]) (*connect.Response[agentv1.DeleteBackupResponse], error) {
	file, err := a.backupFile(req.Msg.GetInstanceId(), req.Msg.GetBackupId())
	if err != nil {
		return nil, err
	}
	for _, f := range []string{file, file + ".part"} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, rpcErr(err)
		}
	}
	return connect.NewResponse(&agentv1.DeleteBackupResponse{}), nil
}

// removeBackups deletes all of an instance's backups.
func (a *Agent) removeBackups(id string) error {
	if a.opts.BackupsDir == "" || !ValidID(id) {
		return nil
	}
	return os.RemoveAll(filepath.Join(a.opts.BackupsDir, id))
}
