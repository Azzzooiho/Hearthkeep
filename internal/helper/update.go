// SPDX-License-Identifier: AGPL-3.0-or-later

package helper

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"syscall"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/release"
	"github.com/azzzooiho/hearthkeep/internal/tailscale"
)

// maxCrashes is how many crashes in a row make a version count as broken
// without waiting for the rest of HealthTimeout.
const maxCrashes = 4

// Helper does the privileged jobs.
type Helper struct {
	// Dir is the helper's own root-only folder.
	Dir string
	// DataDir is the panel's data folder. The panel's user can write
	// there, so everything read from it is untrusted.
	DataDir string
	Keys    release.Keys
	KeyErr  error
	Sys     System
	// File names the release file to install, for a version.
	File func(v string) string
	// RepairHint says what helps when going back failed too.
	RepairHint string
	Log        *slog.Logger
	// OwnPorts are the panel's TCP ports, which are never opened in the
	// firewall.
	OwnPorts []int
	// Tailscale reads the state of the Tailscale service.
	Tailscale *tailscale.Client
	// TailscaleWait is how long connecting or getting a sign-in page may take.
	TailscaleWait time.Duration
	// Root is put before system paths; tests use it.
	Root string

	// HealthTimeout is how long a new version may take to become ready,
	// HealthEvery how often to look, and Settle how long it must stay so.
	HealthTimeout, HealthEvery, Settle time.Duration
}

// New returns a helper with the default timings.
func New(dir, dataDir string, sys System, log *slog.Logger) *Helper {
	keys, err := release.TrustedKeys()
	return &Helper{
		Dir: dir, DataDir: dataDir, Keys: keys, KeyErr: err, Sys: sys, Log: log,
		File: release.PackageFile, RepairHint: "Run the install command again on the machine to repair the panel.",
		HealthTimeout: 2 * time.Minute, HealthEvery: time.Second, Settle: 10 * time.Second,
		Tailscale: tailscale.New("", ""), TailscaleWait: 30 * time.Second,
	}
}

// userError is a problem worth showing to the admin as it is.
type userError struct{ msg string }

func (e userError) Error() string { return e.msg }

// HelperMessage marks the error as one to show to the admin.
func (e userError) HelperMessage() string { return e.msg }

func userErrorf(format string, a ...any) error { return userError{fmt.Sprintf(format, a...)} }

func (h *Helper) newDeb() string       { return filepath.Join(h.Dir, "new.deb") }
func (h *Helper) installedDeb() string { return filepath.Join(h.Dir, "installed.deb") }
func (h *Helper) dbCopy() string       { return filepath.Join(h.Dir, "db") }

// rollbackReady reports whether installed.deb is the installed version.
func (h *Helper) rollbackReady(ctx context.Context) bool {
	if _, ok := h.Sys.(Undoer); ok {
		return true
	}
	if _, err := os.Stat(h.installedDeb()); err != nil {
		return false
	}
	cur, err := h.Sys.Installed(ctx)
	if err != nil {
		return false
	}
	name, v, _, err := h.Sys.PackageInfo(ctx, h.installedDeb())
	return err == nil && name == pkgName && v == cur
}

// Status returns the last update's state.
func (h *Helper) Status(ctx context.Context) (Status, error) {
	s, err := h.readState()
	if err != nil {
		return Status{}, err
	}
	return Status{State: s, RollbackReady: h.rollbackReady(ctx)}, nil
}

// Prepare copies the staged release into the root-only folder, verifies it
// there and starts the update unit.
func (h *Helper) Prepare(ctx context.Context, r UpdateRequest) (State, error) {
	if h.KeyErr != nil {
		return State{}, userError{h.KeyErr.Error()}
	}
	if !release.ValidVersion(r.Version) || (r.Previous != "" && !release.ValidVersion(r.Previous)) {
		return State{}, userErrorf("that is not a version number")
	}
	cur, err := h.readState()
	if err != nil {
		return State{}, err
	}
	if cur.Active() {
		return State{}, userErrorf("an update to %s is already running", cur.To)
	}
	if ts, err := h.TailscaleStatus(); err != nil {
		return State{}, err
	} else if ts.Installing {
		return State{}, userErrorf("Tailscale is being installed right now; try again in a few minutes")
	}
	installed, err := h.Sys.Installed(ctx)
	if err != nil {
		return State{}, err
	}
	if !h.Sys.Older(ctx, installed, release.DebVersion(r.Version)) {
		return State{}, userErrorf("version %s is not newer than the installed %s", r.Version, installed)
	}
	if err := h.take(ctx, r.Version, h.newDeb()); err != nil {
		return State{}, err
	}
	if !h.rollbackReady(ctx) {
		if r.Previous == "" || release.DebVersion(r.Previous) != installed {
			return State{}, userErrorf("the package of the installed version is missing, so a failed update could not be undone")
		}
		if err := h.take(ctx, r.Previous, h.installedDeb()); err != nil {
			return State{}, err
		}
	}
	s := State{Phase: PhaseQueued, From: installed, To: r.Version, StartedAt: time.Now().UTC()}
	if err := h.writeState(s); err != nil {
		return State{}, err
	}
	if err := h.Sys.StartUpdate(ctx); err != nil {
		s.Phase, s.Error, s.FinishedAt = PhaseFailed, "The update could not be started. Nothing was changed.", time.Now().UTC()
		_ = h.writeState(s)
		return State{}, err
	}
	h.Log.Info("update accepted", "from", s.From, "to", s.To)
	return s, nil
}

// take copies the staged package of version v to dst and verifies the copy.
func (h *Helper) take(ctx context.Context, v, dst string) error {
	root, err := os.OpenRoot(h.DataDir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	dir := path.Join(StagingDir, v)
	sums, err := readSmall(root, path.Join(dir, release.SumsFile))
	if err != nil {
		return userErrorf("the downloaded release is incomplete (%s)", release.SumsFile)
	}
	sig, err := readSmall(root, path.Join(dir, release.SignatureFile))
	if err != nil {
		return userErrorf("version %s is not signed, so it was not installed", v)
	}
	want, err := release.VerifySums(h.Keys, v, h.File(v), sums, sig)
	if err != nil {
		return userErrorf("version %s was refused: %v", v, err)
	}

	tmp := dst + ".part"
	defer func() { _ = os.Remove(tmp) }()
	if err := copyIn(root, path.Join(dir, h.File(v)), tmp, release.MaxPackageBytes); err != nil {
		return userErrorf("the downloaded package could not be read: %v", err)
	}
	f, err := os.Open(tmp) //nolint:gosec // the helper's own folder
	if err != nil {
		return err
	}
	err = release.CheckSHA256(f, want)
	_ = f.Close()
	if err != nil {
		return userErrorf("version %s was refused: %v", v, err)
	}
	name, ver, arch, err := h.Sys.PackageInfo(ctx, tmp)
	if err != nil {
		return err
	}
	if name != pkgName || ver != release.DebVersion(v) || arch != release.Arch {
		return userErrorf("version %s was refused: the package inside is %s %s for %s", v, name, ver, arch)
	}
	return os.Rename(tmp, dst)
}

// openRegular opens a file under root without following links out of it
// and without blocking on a pipe.
func openRegular(root *os.Root, name string) (*os.File, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err == nil && !st.Mode().IsRegular() {
		err = errors.New("not a regular file")
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func readSmall(root *os.Root, name string) ([]byte, error) {
	f, err := openRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, release.MaxSmallBytes+1))
	if err == nil && len(b) > release.MaxSmallBytes {
		err = errors.New("file too large")
	}
	return b, err
}

func copyIn(root *os.Root, name, dst string, limit int64) error {
	in, err := openRegular(root, name)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) //nolint:gosec // the helper's own folder
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(in, limit+1))
	if err == nil && n > limit {
		err = errors.New("file too large")
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// Apply runs the queued update. It is the body of the update unit, which is
// separate from the panel and the helper so that restarting either does not
// interrupt it. The unit also runs at boot: if the machine went down during
// an update, Apply puts the old version back.
func (h *Helper) Apply(ctx context.Context) error {
	s, err := h.readState()
	if err != nil {
		return err
	}
	switch s.Phase {
	case PhaseQueued:
	case PhaseInstalling, PhaseChecking, PhaseRolling:
		h.Sys.Repair(ctx)
		return h.rollBack(ctx, s, errors.New("the machine was switched off during the update"))
	default:
		return nil
	}

	if err := h.Sys.StopPanel(ctx); err != nil {
		return h.finish(s, PhaseFailed, "The panel could not be stopped. Nothing was changed.", err)
	}
	if err := h.saveDB(); err != nil {
		startErr := h.Sys.StartPanel(ctx)
		return h.finish(s, PhaseFailed, "The panel's database could not be copied first. Nothing was changed.", errors.Join(err, startErr))
	}
	s.Phase = PhaseInstalling
	if err := h.writeState(s); err != nil {
		startErr := h.Sys.StartPanel(ctx)
		return errors.Join(err, startErr)
	}
	started := time.Now()
	h.Log.Info("installing", "version", s.To)
	if err := h.Sys.Install(ctx, h.newDeb()); err != nil {
		h.Sys.Repair(ctx)
		return h.rollBack(ctx, s, fmt.Errorf("installing it failed: %w", err))
	}
	s.Phase = PhaseChecking
	_ = h.writeState(s)
	err = h.Sys.StartPanel(ctx)
	if err == nil {
		err = h.waitHealthy(ctx)
	}
	if err != nil {
		s.Log = h.Sys.PanelLog(ctx, started)
		return h.rollBack(ctx, s, fmt.Errorf("it did not start properly: %w", err))
	}
	// The new version is good: it is what a later update goes back to.
	if u, ok := h.Sys.(Undoer); ok {
		if err := u.Commit(ctx); err != nil {
			h.Log.Error("remove the previous version", "err", err)
		}
	}
	if err := os.Rename(h.newDeb(), h.installedDeb()); err != nil {
		h.Log.Error("keep package", "err", err)
	}
	_ = os.RemoveAll(h.dbCopy())
	return h.finish(s, PhaseDone, "", nil)
}

// rollBack puts the previous version and its database back.
func (h *Helper) rollBack(ctx context.Context, s State, cause error) error {
	h.Log.Error("update failed, going back", "version", s.To, "err", cause)
	s.Phase = PhaseRolling
	_ = h.writeState(s)
	reason := fmt.Sprintf("Version %s was not kept: %v.", s.To, cause)
	fail := func(step string, err error) error {
		return h.finish(s, PhaseFailed, reason+" Going back also failed while "+step+
			". "+h.RepairHint+" Your game servers and their files are not affected.", err)
	}
	// Installing starts the old version, so its database must be back first:
	// it must never see the new version's.
	goBack := func() (string, error) {
		if err := h.Sys.StopPanel(ctx); err != nil {
			h.Log.Warn("stop panel", "err", err)
		}
		if err := h.restoreDB(); err != nil {
			return "restoring the panel's database", err
		}
		if u, ok := h.Sys.(Undoer); ok {
			return "putting the previous version back", u.Undo(ctx)
		}
		return "reinstalling the previous version", h.Sys.Install(ctx, h.installedDeb())
	}
	if _, err := goBack(); err != nil {
		h.Log.Warn("going back failed, trying once more", "err", err)
		// Repairing may start the new version again, so do every step again.
		h.Sys.Repair(ctx)
		if step, err := goBack(); err != nil {
			return fail(step, err)
		}
	}
	err := h.Sys.StartPanel(ctx)
	if err == nil {
		err = h.waitHealthy(ctx)
	}
	if err != nil {
		return fail("starting the previous version", err)
	}
	_ = os.Remove(h.newDeb())
	_ = os.RemoveAll(h.dbCopy())
	return h.finish(s, PhaseRolledBack, reason, nil)
}

func (h *Helper) finish(s State, phase, msg string, err error) error {
	s.Phase, s.Error, s.FinishedAt = phase, msg, time.Now().UTC()
	if err != nil {
		h.Log.Error("update ended", "phase", phase, "err", err)
	} else {
		h.Log.Info("update ended", "phase", phase, "version", s.To)
	}
	return errors.Join(err, h.writeState(s))
}

// waitHealthy waits until the panel is ready and stays so for Settle.
func (h *Helper) waitHealthy(ctx context.Context) error {
	deadline := time.Now().Add(h.HealthTimeout)
	var since time.Time
	for {
		err := h.Sys.Healthy(ctx)
		now := time.Now()
		switch {
		case err != nil:
			since = time.Time{}
			if now.After(deadline) || h.Sys.Crashes(ctx) >= maxCrashes {
				return err
			}
		case since.IsZero():
			since = now
		}
		if err == nil && now.Sub(since) >= h.Settle {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(h.HealthEvery):
		}
	}
}

// dbFiles are the SQLite database and its side files.
var dbFiles = []string{"hearthkeep.db", "hearthkeep.db-wal", "hearthkeep.db-shm"}

// saveDB copies the stopped panel's database.
func (h *Helper) saveDB() error {
	root, err := os.OpenRoot(h.DataDir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := os.RemoveAll(h.dbCopy()); err != nil {
		return err
	}
	if err := os.MkdirAll(h.dbCopy(), 0o700); err != nil {
		return err
	}
	for i, name := range dbFiles {
		err := copyIn(root, path.Join("db", name), filepath.Join(h.dbCopy(), name), 1<<40)
		if i > 0 && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// restoreDB puts the copy back, owned like the db folder. New files are
// created, never written through whatever has the name now.
func (h *Helper) restoreDB() error {
	root, err := os.OpenRoot(h.DataDir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if _, err := os.Stat(filepath.Join(h.dbCopy(), dbFiles[0])); err != nil {
		return err
	}
	st, err := root.Stat("db")
	if err != nil {
		return err
	}
	for _, name := range dbFiles {
		if err := root.Remove(path.Join("db", name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for _, name := range dbFiles {
		in, err := os.Open(filepath.Join(h.dbCopy(), name)) //nolint:gosec // the helper's own folder
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		err = copyOut(root, path.Join("db", name), in, st)
		_ = in.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func copyOut(root *os.Root, name string, in io.Reader, like fs.FileInfo) error {
	out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if sys, ok := like.Sys().(*syscall.Stat_t); err == nil && ok && isRoot() {
		err = out.Chown(int(sys.Uid), int(sys.Gid))
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}
