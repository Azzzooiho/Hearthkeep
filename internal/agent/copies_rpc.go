// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"
	"golang.org/x/sys/unix"

	"github.com/azzzooiho/hearthkeep/internal/agent/backup"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

var errNoCopyDisk = say.New("the backup disk is not connected")

// copyFile returns where the second copy of a backup is kept.
func (a *Agent) copyFile(instanceID, backupID string) (string, error) {
	if !ValidID(instanceID) || !ValidID(backupID) {
		return "", connect.NewError(connect.CodeInvalidArgument, errors.New("invalid instance or backup id"))
	}
	if st, err := a.copyDisk(); st == agentv1.CopyDiskState_COPY_DISK_STATE_ABSENT {
		return "", connect.NewError(connect.CodeUnavailable, errNoCopyDisk)
	} else if err != nil {
		return "", rpcErr(err)
	}
	dir := filepath.Join(a.opts.CopiesDir, instanceID)
	// The disk may have been in another machine: follow no links on it.
	for _, p := range []string{dir, filepath.Join(dir, backupID+backup.Ext)} {
		if fi, err := os.Lstat(p); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
			return "", connect.NewError(connect.CodeInvalidArgument, errors.New("a link on the backup disk is not followed"))
		}
	}
	return filepath.Join(dir, backupID+backup.Ext), nil
}

// copyDisk says whether the disk for copies is there. Without one, the
// folder it belongs to is part of the system disk, and nothing may be
// written: a copy on the same disk is none.
func (a *Agent) copyDisk() (agentv1.CopyDiskState, error) {
	const (
		absent = agentv1.CopyDiskState_COPY_DISK_STATE_ABSENT
		failed = agentv1.CopyDiskState_COPY_DISK_STATE_FAILED
	)
	if a.opts.CopiesDir == "" {
		return absent, nil
	}
	mount := filepath.Dir(a.opts.CopiesDir)
	if !a.opts.CopiesAnyDisk {
		var at, above unix.Stat_t
		switch err := unix.Stat(mount, &at); {
		case errors.Is(err, fs.ErrNotExist):
			return absent, nil
		case err != nil:
			return failed, err
		}
		if err := unix.Stat(filepath.Dir(mount), &above); err != nil {
			return failed, err
		}
		if at.Dev == above.Dev {
			return absent, nil
		}
		// In a container every folder of the host looks like a disk.
		if a.opts.OwnDisk != nil && !a.opts.OwnDisk(mount) {
			return absent, nil
		}
	}
	fi, err := os.Lstat(a.opts.CopiesDir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return absent, nil
	case err != nil:
		return failed, err
	case !fi.IsDir():
		return failed, errors.New("the folder for copies is not a folder")
	}
	if err := unix.Access(a.opts.CopiesDir, unix.W_OK|unix.X_OK); err != nil {
		return failed, err
	}
	return agentv1.CopyDiskState_COPY_DISK_STATE_READY, nil
}

// GetCopyDisk implements AgentService.GetCopyDisk.
func (a *Agent) GetCopyDisk(context.Context, *connect.Request[agentv1.GetCopyDiskRequest]) (*connect.Response[agentv1.GetCopyDiskResponse], error) {
	st, err := a.copyDisk()
	res := &agentv1.GetCopyDiskResponse{State: st}
	if err != nil {
		res.Error = err.Error()
	}
	if st == agentv1.CopyDiskState_COPY_DISK_STATE_READY {
		var s unix.Statfs_t
		if err := unix.Statfs(a.opts.CopiesDir, &s); err != nil {
			res.State, res.Error = agentv1.CopyDiskState_COPY_DISK_STATE_FAILED, err.Error()
		} else {
			res.TotalBytes, res.FreeBytes = s.Blocks*uint64(s.Bsize), s.Bavail*uint64(s.Bsize) //nolint:gosec,unconvert // non-negative
		}
	}
	return connect.NewResponse(res), nil
}

// CopyBackup implements AgentService.CopyBackup.
func (a *Agent) CopyBackup(ctx context.Context, req *connect.Request[agentv1.CopyBackupRequest]) (*connect.Response[agentv1.CopyBackupResponse], error) {
	src, err := a.backupFile(req.Msg.GetInstanceId(), req.Msg.GetBackupId())
	if err != nil {
		return nil, err
	}
	dst, err := a.copyFile(req.Msg.GetInstanceId(), req.Msg.GetBackupId())
	if err != nil {
		return nil, err
	}
	if len(req.Msg.GetInfo()) > backup.MaxInfo {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("the note is too long"))
	}
	n, err := backup.Copy(ctx, src, dst, req.Msg.GetSha256(), req.Msg.GetInfo())
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&agentv1.CopyBackupResponse{Size: uint64(n)}), nil //nolint:gosec // non-negative
}

// ListCopies implements AgentService.ListCopies.
func (a *Agent) ListCopies(ctx context.Context, _ *connect.Request[agentv1.ListCopiesRequest]) (*connect.Response[agentv1.ListCopiesResponse], error) {
	st, err := a.copyDisk()
	if st == agentv1.CopyDiskState_COPY_DISK_STATE_ABSENT {
		return nil, connect.NewError(connect.CodeUnavailable, errNoCopyDisk)
	} else if err != nil {
		return nil, rpcErr(err)
	}
	// A root keeps links on the disk from leading elsewhere.
	root, err := os.OpenRoot(a.opts.CopiesDir)
	if err != nil {
		return nil, rpcErr(err)
	}
	defer func() { _ = root.Close() }()
	servers, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, rpcErr(err)
	}
	res := &agentv1.ListCopiesResponse{}
	for _, s := range servers {
		if !s.IsDir() || !ValidID(s.Name()) {
			continue
		}
		files, err := fs.ReadDir(root.FS(), s.Name())
		if err != nil {
			return nil, rpcErr(err)
		}
		for _, f := range files {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			id, ok := strings.CutSuffix(f.Name(), backup.Ext)
			if !ok || !ValidID(id) || !f.Type().IsRegular() {
				continue
			}
			fi, err := f.Info()
			if err != nil {
				return nil, rpcErr(err)
			}
			info, err := readNote(root, s.Name()+"/"+id+backup.InfoExt)
			if err != nil {
				a.opts.Log.Warn("a copy on the backup disk has no readable note", "instance", s.Name(), "backup", id, "err", err)
				continue
			}
			res.Copies = append(res.Copies, &agentv1.BackupCopy{InstanceId: s.Name(), BackupId: id, Size: uint64(fi.Size()), Info: info}) //nolint:gosec // non-negative
		}
	}
	return connect.NewResponse(res), nil
}

func readNote(root *os.Root, name string) ([]byte, error) {
	fi, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > backup.MaxInfo {
		return nil, errors.New("not a normal note")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, backup.MaxInfo))
}

// DeleteCopy implements AgentService.DeleteCopy. Deleting a copy that is
// already gone is not an error.
func (a *Agent) DeleteCopy(_ context.Context, req *connect.Request[agentv1.DeleteCopyRequest]) (*connect.Response[agentv1.DeleteCopyResponse], error) {
	file, err := a.copyFile(req.Msg.GetInstanceId(), req.Msg.GetBackupId())
	if err != nil {
		return nil, err
	}
	for _, f := range []string{file, file + ".part", backup.InfoFile(file)} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, rpcErr(err)
		}
	}
	// The server's folder goes with its last copy.
	_ = os.Remove(filepath.Dir(file))
	return connect.NewResponse(&agentv1.DeleteCopyResponse{}), nil
}
