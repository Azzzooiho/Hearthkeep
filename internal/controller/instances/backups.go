// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// Operation names for backups.
const (
	opBackingUp = "backing up"
	opRestoring = "restoring"
)

// Retention limits accepted from users.
const (
	MaxKeepLast  = 100
	MaxKeepDaily = 365
)

// defaultFlushWait is how long to wait after a save command sent over
// stdin, where the game gives no reply to wait for.
const defaultFlushWait = 10 * time.Second

// saveTimeout bounds one save command over RCON. Writing a large world can
// take a while.
const saveTimeout = 120 * time.Second

// ErrBackupNotFound is returned for an unknown backup.
var ErrBackupNotFound = say.New("backup not found")

// BackupRequest asks for a backup.
type BackupRequest struct {
	Kind string
	Note string
	By   string
}

// Backup starts a backup of the instance and returns its record. The
// backup runs in the background; done receives its result.
//
// A running server is told to stop autosaving and write its world first,
// if its template says how, and to resume autosaving afterwards.
func (m *Manager) Backup(ctx context.Context, id string, req BackupRequest) (store.Backup, <-chan error, error) {
	in, err := m.Get(ctx, id)
	if err != nil {
		return store.Backup{}, nil, err
	}
	t, err := m.Template(in)
	if err != nil {
		return store.Backup{}, nil, err
	}
	if len(req.Note) > 200 {
		return store.Backup{}, nil, say.Errorf("%w: the note is longer than 200 characters", ErrInvalid)
	}
	if in.InstallState != store.InstallInstalled {
		return store.Backup{}, nil, say.Errorf("%w: install the server before backing it up", ErrState)
	}
	l, err := m.claim(id, opBackingUp)
	if err != nil {
		return store.Backup{}, nil, err
	}
	m.mu.Lock()
	starting := running(l.rt) && !l.ready
	m.mu.Unlock()
	if starting {
		m.release(l, "")
		return store.Backup{}, nil, say.Errorf("%w: the server is starting; back it up once it is running", ErrState)
	}
	b, err := m.d.Store.CreateBackup(ctx, store.Backup{ID: newID(), InstanceID: id, Kind: req.Kind, Note: strings.TrimSpace(req.Note), CreatedBy: req.By})
	if err != nil {
		m.release(l, "")
		return store.Backup{}, nil, err
	}
	done := make(chan error, 1)
	go func() {
		ctx := m.bg()
		err := m.runBackup(ctx, in, t, b)
		msg := ""
		if err != nil {
			msg = "The backup failed: " + err.Error()
		}
		m.release(l, msg)
		done <- err
	}()
	return b, done, nil
}

// runBackup makes the archive for a created backup record, records the
// result and applies retention. The caller holds the instance's claim.
func (m *Manager) runBackup(ctx context.Context, in store.Instance, t *templates.Template, b store.Backup) error {
	start := time.Now()
	m.panel(ctx, in.ID, "Backing up the server…")
	res, err := m.archive(ctx, in, t, b.ID)
	if err != nil {
		b.Status, b.Error = store.BackupFailed, err.Error()
		m.panel(ctx, in.ID, "The backup failed: "+err.Error())
		m.d.Log.Warn("backup failed", "instance", in.ID, "backup", b.ID, "err", err)
		// Remove a partial archive, if any.
		_, _ = m.d.Agent.DeleteBackup(context.WithoutCancel(ctx), connect.NewRequest(&agentv1.DeleteBackupRequest{InstanceId: in.ID, BackupId: b.ID}))
		m.auditSystem(ctx, "backup.failed", in.ID, map[string]any{"backup": b.ID, "kind": b.Kind, "error": err.Error()})
	} else {
		b.Status = store.BackupOK
		b.Files, b.Bytes, b.Size, b.SHA256 = int64(res.GetFiles()), int64(res.GetBytes()), int64(res.GetSize()), res.GetSha256() //nolint:gosec // sizes fit
		m.panel(ctx, in.ID, fmt.Sprintf("Backup finished: %d files, %s compressed to %s in %s.",
			b.Files, humanBytes(res.GetBytes()), humanBytes(res.GetSize()), time.Since(start).Round(time.Second)))
	}
	if serr := m.d.Store.FinishBackup(context.WithoutCancel(ctx), b); serr != nil {
		m.d.Log.Error("record backup", "instance", in.ID, "backup", b.ID, "err", serr)
		if err == nil {
			err = serr
		}
	}
	if err == nil {
		m.applyRetention(context.WithoutCancel(ctx), in.ID)
		m.kickCopies()
	}
	return err
}

// archive asks the agent for the archive, wrapping it in the template's save
// commands when the server is running.
func (m *Manager) archive(ctx context.Context, in store.Instance, t *templates.Template, backupID string) (*agentv1.CreateBackupResponse, error) {
	l := m.get(in.ID)
	m.mu.Lock()
	isRunning := running(l.rt)
	m.mu.Unlock()
	save := t.Lifecycle.Save
	if isRunning && save == nil {
		m.panel(ctx, in.ID, "This game has no save commands, so a backup of the running server may be inconsistent. Stop it first for a clean copy.")
	}
	if isRunning && save != nil {
		if save.Disable != "" {
			if err := m.gameCommand(ctx, in, t, save.Disable, 0); err != nil {
				return nil, say.Errorf("turn off autosave: %w", err)
			}
		}
		if save.Enable != "" {
			defer func() {
				// Always turn autosave back on, even when the copy failed.
				c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
				defer cancel()
				if err := m.gameCommand(c, in, t, save.Enable, 0); err != nil {
					m.panel(c, in.ID, "Could not turn autosave back on ("+err.Error()+"). Run \""+save.Enable+"\" in the console.")
					m.d.Log.Error("save-on after backup failed", "instance", in.ID, "err", err)
				}
			}()
		}
		if save.Query != nil {
			files, err := m.queryHeldFiles(ctx, in, save.Query)
			if err != nil {
				return nil, say.Errorf("ask the game which files to copy: %w", err)
			}
			exact := make(map[string]uint64, len(files))
			for p, n := range files {
				exact[path.Join(save.Query.Dir, p)] = uint64(n) //nolint:gosec // parsed as non-negative
			}
			return m.createBackup(ctx, in, t, backupID, exact, []string{save.Query.Dir})
		}
		if save.Flush != "" {
			wait := defaultFlushWait
			if save.FlushSeconds > 0 {
				wait = time.Duration(save.FlushSeconds) * time.Second
			}
			if err := m.gameCommand(ctx, in, t, save.Flush, wait); err != nil {
				return nil, say.Errorf("save the world: %w", err)
			}
		}
	}
	return m.createBackup(ctx, in, t, backupID, nil, nil)
}

func (m *Manager) createBackup(ctx context.Context, in store.Instance, t *templates.Template, backupID string, exact map[string]uint64, exactDirs []string) (*agentv1.CreateBackupResponse, error) {
	res, err := m.d.Agent.CreateBackup(ctx, connect.NewRequest(&agentv1.CreateBackupRequest{
		InstanceId: in.ID, BackupId: backupID, Exclude: append(t.Backup.Skipped(), seasonsDir+"/"), Exact: exact, ExactDirs: exactDirs,
	}))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrAgent, err)
	}
	return res.Msg, nil
}

// queryHeldFiles sends the save query command until the game says its files
// are ready, and returns the files it lists with the length to copy.
func (m *Manager) queryHeldFiles(ctx context.Context, in store.Instance, q *templates.SaveQuery) (map[string]int64, error) {
	timeout := 60 * time.Second
	if q.TimeoutSeconds > 0 {
		timeout = time.Duration(q.TimeoutSeconds) * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stream, err := m.d.Agent.AttachConsole(ctx, connect.NewRequest(&agentv1.AttachConsoleRequest{InstanceId: in.ID}))
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	lines := make(chan string, 64)
	since := time.Now().UnixMilli() - 1000 // allow for clock steps; history before this is ignored
	go func() {
		defer close(lines)
		for stream.Receive() {
			for _, l := range stream.Msg().GetLines() {
				if l.GetTimeUnixMs() >= since && (l.GetStream() == agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT || l.GetStream() == agentv1.ConsoleStream_CONSOLE_STREAM_STDERR) {
					select {
					case lines <- l.GetText():
					case <-ctx.Done():
						return
					}
				}
			}
		}
	}()
	ready := compiled(q.Ready)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	send := func() error {
		_, err := m.d.Agent.SendInput(ctx, connect.NewRequest(&agentv1.SendInputRequest{InstanceId: in.ID, Line: q.Command}))
		return err
	}
	if err := send(); err != nil {
		return nil, err
	}
	gotReady := false
	for {
		select {
		case <-ctx.Done():
			return nil, say.Errorf("the game did not list its files within %s", timeout)
		case <-tick.C:
			if !gotReady {
				if err := send(); err != nil {
					return nil, err
				}
			}
		case l, ok := <-lines:
			if !ok {
				return nil, say.New("the console closed")
			}
			if !gotReady {
				gotReady = ready.MatchString(l)
				continue
			}
			files, err := parseHeldFiles(l)
			if err != nil {
				return nil, err
			}
			return files, nil
		}
	}
}

// parseHeldFiles reads "path:length, path:length" as printed by Bedrock's
// "save query". A path that itself contains ", " would be misread; Bedrock
// world folder names rarely do.
func parseHeldFiles(line string) (map[string]int64, error) {
	files := map[string]int64{}
	for part := range strings.SplitSeq(strings.TrimSpace(line), ", ") {
		i := strings.LastIndexByte(part, ':')
		if i <= 0 {
			return nil, say.Errorf("unexpected file list entry %q", part)
		}
		n, err := strconv.ParseInt(part[i+1:], 10, 64)
		p := path.Clean(part[:i])
		if err != nil || n < 0 || path.IsAbs(p) || p == ".." || strings.HasPrefix(p, "../") {
			return nil, say.Errorf("unexpected file list entry %q", part)
		}
		files[p] = n
	}
	if len(files) == 0 {
		return nil, say.New("the game listed no files")
	}
	return files, nil
}

// gameCommand sends a command to the running game and waits for it to take
// effect: over RCON, when the game has it, the reply says it is done; over
// stdin it waits for stdinWait.
func (m *Manager) gameCommand(ctx context.Context, in store.Instance, t *templates.Template, line string, stdinWait time.Duration) error {
	m.consoleLines(ctx, in.ID, agentv1.ConsoleStream_CONSOLE_STREAM_STDIN, line)
	if t.RCON != nil {
		out, err := m.rconTimeout(ctx, in, t, line, saveTimeout)
		if out = strings.TrimRight(out, "\r\n"); out != "" {
			m.consoleLines(ctx, in.ID, agentv1.ConsoleStream_CONSOLE_STREAM_STDOUT, strings.Split(out, "\n")...)
		}
		return err
	}
	if _, err := m.d.Agent.SendInput(ctx, connect.NewRequest(&agentv1.SendInputRequest{InstanceId: in.ID, Line: line})); err != nil {
		return err
	}
	if stdinWait > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(stdinWait):
		}
	}
	return nil
}

// applyRetention deletes backups the instance's policy no longer keeps.
func (m *Manager) applyRetention(ctx context.Context, id string) {
	in, err := m.d.Store.Instance(ctx, id)
	if err != nil {
		return
	}
	list, err := m.d.Store.Backups(ctx, id)
	if err != nil {
		m.d.Log.Error("list backups for retention", "instance", id, "err", err)
		return
	}
	for _, b := range store.ExpiredBackups(list, in.BackupKeepLast, in.BackupKeepDaily, time.Local) {
		if err := m.removeBackup(ctx, b); err != nil {
			m.d.Log.Warn("remove old backup", "instance", id, "backup", b.ID, "err", err)
			continue
		}
		m.d.Log.Info("removed old backup", "instance", id, "backup", b.ID)
	}
}

func (m *Manager) removeBackup(ctx context.Context, b store.Backup) error {
	if _, err := m.d.Agent.DeleteBackup(ctx, connect.NewRequest(&agentv1.DeleteBackupRequest{InstanceId: b.InstanceID, BackupId: b.ID})); err != nil {
		return fmt.Errorf("%w: %w", ErrAgent, err)
	}
	if err := m.d.Store.DeleteBackup(ctx, b.InstanceID, b.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

// Backups lists an instance's backups, newest first.
func (m *Manager) Backups(ctx context.Context, id string) ([]store.Backup, error) {
	if _, err := m.Get(ctx, id); err != nil {
		return nil, err
	}
	return m.d.Store.Backups(ctx, id)
}

// GetBackup returns one backup.
func (m *Manager) GetBackup(ctx context.Context, id, backupID string) (store.Backup, error) {
	b, err := m.d.Store.Backup(ctx, id, backupID)
	if errors.Is(err, store.ErrNotFound) {
		return b, ErrBackupNotFound
	}
	return b, err
}

// DeleteBackup removes a finished backup.
func (m *Manager) DeleteBackup(ctx context.Context, id, backupID string) error {
	b, err := m.GetBackup(ctx, id, backupID)
	if err != nil {
		return err
	}
	if b.Status == store.BackupRunning {
		return say.Errorf("%w: the backup is still running", ErrBusy)
	}
	return m.removeBackup(ctx, b)
}

// PinBackup pins or unpins a backup; pinned backups are never removed by
// retention.
func (m *Manager) PinBackup(ctx context.Context, id, backupID string, pinned bool) (store.Backup, error) {
	b, err := m.d.Store.SetBackupPinned(ctx, id, backupID, pinned)
	if errors.Is(err, store.ErrNotFound) {
		return b, ErrBackupNotFound
	}
	if err == nil && !pinned {
		m.applyRetention(ctx, id)
	}
	return b, err
}

// SetBackupRetention changes the retention policy and applies it.
func (m *Manager) SetBackupRetention(ctx context.Context, id string, keepLast, keepDaily int) error {
	if keepLast < 1 || keepLast > MaxKeepLast || keepDaily < 0 || keepDaily > MaxKeepDaily {
		return say.Errorf("%w: keep 1 to %d recent backups and 0 to %d daily ones", ErrInvalid, MaxKeepLast, MaxKeepDaily)
	}
	if err := m.d.Store.SetBackupRetention(ctx, id, keepLast, keepDaily); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	m.applyRetention(ctx, id)
	return nil
}

// RestoreRequest asks for a restore.
type RestoreRequest struct {
	BackupID string
	// Safety takes a backup of the current files first.
	Safety bool
	By     string
	// FromCopy takes it from the backup disk.
	FromCopy bool
}

// Restore replaces a stopped server's files with a backup's. It runs in the
// background; done receives the result.
func (m *Manager) Restore(ctx context.Context, id string, req RestoreRequest) (<-chan error, error) {
	in, err := m.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	t, err := m.Template(in)
	if err != nil {
		return nil, err
	}
	var b store.Backup
	if req.FromCopy {
		b, err = m.GetCopy(id, req.BackupID)
	} else {
		b, err = m.GetBackup(ctx, id, req.BackupID)
	}
	if err != nil {
		return nil, err
	}
	if b.Status != store.BackupOK {
		return nil, say.Errorf("%w: only a finished backup can be restored", ErrState)
	}
	l, err := m.claim(id, opRestoring)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	isRunning := running(l.rt)
	m.mu.Unlock()
	if isRunning {
		m.release(l, "")
		return nil, say.Errorf("%w: stop the server before restoring a backup", ErrState)
	}
	m.cancelRestart(id)
	var safety store.Backup
	if req.Safety {
		safety, err = m.d.Store.CreateBackup(ctx, store.Backup{
			ID: newID(), InstanceID: id, Kind: store.BackupPreRestore, CreatedBy: req.By,
			Note: "Before restoring the backup of " + b.CreatedAt.Local().Format("2 Jan 2006 15:04"),
		})
		if err != nil {
			m.release(l, "")
			return nil, err
		}
	}
	done := make(chan error, 1)
	go func() {
		ctx := m.bg()
		err := m.runRestore(ctx, in, t, b, safety, req.FromCopy)
		msg := ""
		if err != nil {
			msg = "The restore failed: " + err.Error()
		}
		m.release(l, msg)
		done <- err
	}()
	return done, nil
}

func (m *Manager) runRestore(ctx context.Context, in store.Instance, t *templates.Template, b, safety store.Backup, fromCopy bool) error {
	if safety.ID != "" {
		if err := m.runBackup(ctx, in, t, safety); err != nil {
			m.panel(ctx, in.ID, "The restore was not started because the backup of the current files failed.")
			return say.Errorf("back up the current files: %w", err)
		}
	}
	m.panel(ctx, in.ID, "Restoring the backup of "+b.CreatedAt.Local().Format("2 Jan 2006 15:04")+"…")
	res, err := m.d.Agent.RestoreBackup(ctx, connect.NewRequest(&agentv1.RestoreBackupRequest{
		InstanceId: in.ID, BackupId: b.ID, Keep: append(slices.Clone(t.Backup.Program), seasonsDir+"/"), FromCopy: fromCopy, Sha256: b.SHA256,
	}))
	if err != nil {
		m.panel(ctx, in.ID, "The restore failed and the server's files were left as they were: "+err.Error())
		return fmt.Errorf("%w: %w", ErrAgent, err)
	}
	m.panel(ctx, in.ID, fmt.Sprintf("Restored %d files (%s).", res.Msg.GetFiles(), humanBytes(res.Msg.GetBytes())))
	// The restored files may have a different RCON password or ports in
	// their config; write the panel's values back.
	if in.InstallState == store.InstallInstalled {
		sec, err := m.openSecrets(in)
		if err != nil {
			return err
		}
		if err := m.writeConfig(ctx, in, t, t.WithDefaults(in.Settings), sec, false); err != nil {
			m.panel(ctx, in.ID, "Could not write the panel's settings into the restored files: "+err.Error())
			return err
		}
	}
	return nil
}

// DownloadBackup streams a backup archive to w.
// The archive comes from the backup disk with fromCopy.
func (m *Manager) DownloadBackup(ctx context.Context, id, backupID string, fromCopy bool, w io.Writer) error {
	stream, err := m.d.Agent.ReadBackup(ctx, connect.NewRequest(&agentv1.ReadBackupRequest{InstanceId: id, BackupId: backupID, FromCopy: fromCopy}))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrAgent, err)
	}
	defer func() { _ = stream.Close() }()
	for stream.Receive() {
		if _, err := w.Write(stream.Msg().GetData()); err != nil {
			return err
		}
	}
	if err := stream.Err(); err != nil {
		if isNotFound(err) {
			return ErrBackupNotFound
		}
		return fmt.Errorf("%w: %w", ErrAgent, err)
	}
	return nil
}

// cleanInterruptedBackups marks backups cut off by a panel restart as
// failed and removes their partial archives.
func (m *Manager) cleanInterruptedBackups(ctx context.Context) {
	list, err := m.d.Store.FailInterruptedBackups(ctx)
	if err != nil {
		m.d.Log.Error("mark interrupted backups", "err", err)
		return
	}
	for _, b := range list {
		m.d.Log.Warn("a backup was interrupted by a panel restart", "instance", b.InstanceID, "backup", b.ID)
		_, _ = m.d.Agent.DeleteBackup(ctx, connect.NewRequest(&agentv1.DeleteBackupRequest{InstanceId: b.InstanceID, BackupId: b.ID}))
	}
}

// preUpdateBackup backs up an installed server before an update. The
// caller holds the instance's claim.
func (m *Manager) preUpdateBackup(ctx context.Context, in store.Instance, t *templates.Template) error {
	b, err := m.d.Store.CreateBackup(ctx, store.Backup{ID: newID(), InstanceID: in.ID, Kind: store.BackupPreUpdate, Note: "Before the update"})
	if err != nil {
		return err
	}
	if err := m.runBackup(ctx, in, t, b); err != nil {
		return say.Errorf("the backup before the update failed, so the update was not started: %w", err)
	}
	return nil
}
