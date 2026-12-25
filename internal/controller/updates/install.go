// SPDX-License-Identifier: AGPL-3.0-or-later

package updates

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/release"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

// Settings keys.
const (
	betaSetting = "updates.beta"
	autoSetting = "updates.auto"
	// seenSetting is when the last finished update that was written to the
	// activity log started.
	seenSetting = "updates.seen"
)

// autoHour is when automatic updates are installed, in the host's time.
const autoHour = 4

// PhaseDownloading is the panel's own phase, before the helper takes over.
const PhaseDownloading = "downloading"

// Problems the admin can do something about.
var (
	ErrRunning      = say.New("an update is already running")
	ErrNotAvailable = say.New("that is not the newest available version: check for updates again")
)

// BusyError lists servers in the middle of something a restart would break.
type BusyError struct{ Servers []string }

func (e *BusyError) Error() string {
	return "wait until these servers are done with their backup, installation or restart: " + strings.Join(e.Servers, ", ")
}

// Store keeps panel settings.
type Store interface {
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Helper is the root helper.
type Helper interface {
	UpdateStatus(ctx context.Context) (helper.Status, error)
	Update(ctx context.Context, r helper.UpdateRequest) (helper.State, error)
}

// Installer installs releases found by its Checker.
type Installer struct {
	*Checker
	Store   Store
	Helper  Helper
	DataDir string
	Keys    release.Keys
	KeyErr  error
	// File names the release file to install, for a version.
	File func(v string) string
	// DownloadURL is where release files are: <DownloadURL>/v<version>/<file>.
	DownloadURL string
	// Downloads has no overall timeout; a stalled download ends with ctx.
	Downloads *http.Client
	// Busy names servers that must not be interrupted now.
	Busy func(ctx context.Context) ([]string, error)
	// Audit records an event that no signed-in user caused.
	Audit func(ctx context.Context, action string, details map[string]any)
	Now   func() time.Time

	recordMu sync.Mutex // one record at a time

	mu    sync.Mutex
	local helper.State // the download, or why it failed
}

// NewInstaller returns an installer for the running build.
func NewInstaller(c *Checker, st Store, h Helper, dataDir string) *Installer {
	keys, err := release.TrustedKeys()
	i := &Installer{
		Checker: c, Store: st, Helper: h, DataDir: dataDir, Keys: keys, KeyErr: err, File: release.PackageFile,
		DownloadURL: "https://github.com/" + version.Repo + "/releases/download",
		Downloads:   &http.Client{Timeout: 30 * time.Minute},
		Now:         time.Now,
	}
	if s := release.TestServer(); s != "" {
		c.BaseURL, i.DownloadURL = s, s+"/dl"
	}
	c.Beta = func(ctx context.Context) bool { return i.flag(ctx, betaSetting) }
	return i
}

func (i *Installer) flag(ctx context.Context, key string) bool {
	v, err := i.Store.GetSetting(ctx, key)
	return err == nil && v == "true"
}

// Prefs are the admin's choices.
type Prefs struct{ Beta, Auto bool }

// Prefs returns the current choices; both are off by default.
func (i *Installer) Prefs(ctx context.Context) Prefs {
	return Prefs{Beta: i.flag(ctx, betaSetting), Auto: i.flag(ctx, autoSetting)}
}

// SetPrefs stores the choices.
func (i *Installer) SetPrefs(ctx context.Context, p Prefs) error {
	if err := i.Store.SetSetting(ctx, betaSetting, fmt.Sprint(p.Beta)); err != nil {
		return err
	}
	return i.Store.SetSetting(ctx, autoSetting, fmt.Sprint(p.Auto))
}

// State is the progress or result of the last update, and whether "Update
// now" can work here (reason is empty) or why not.
func (i *Installer) State(ctx context.Context) (s helper.State, reason string) {
	i.mu.Lock()
	local := i.local
	i.mu.Unlock()
	if i.KeyErr != nil {
		return local, i.KeyErr.Error()
	}
	st, err := i.Helper.UpdateStatus(ctx)
	if errors.Is(err, helper.ErrUnavailable) {
		return local, helper.ErrUnavailable.Error()
	}
	if err != nil {
		return local, err.Error()
	}
	if local.Phase == PhaseDownloading || local.StartedAt.After(st.State.StartedAt) {
		return local, ""
	}
	return st.State, ""
}

// Install starts installing version v, which must be the one the last check
// found, and returns at once. State tells how it goes.
func (i *Installer) Install(ctx context.Context, v string) error {
	info := i.Info()
	if !info.Available || info.Latest != v {
		return ErrNotAvailable
	}
	st, reason := i.State(ctx)
	if reason != "" {
		return errors.New(reason)
	}
	if st.Active() {
		return ErrRunning
	}
	if err := i.checkBusy(ctx); err != nil {
		return err
	}
	// The new update replaces the last one's result: note that first.
	i.record(ctx, st)
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.local.Phase == PhaseDownloading {
		return ErrRunning
	}
	i.local = helper.State{Phase: PhaseDownloading, From: i.Current, To: v, StartedAt: i.Now().UTC()}
	go i.run(context.WithoutCancel(ctx), v)
	return nil
}

func (i *Installer) checkBusy(ctx context.Context) error {
	if i.Busy == nil {
		return nil
	}
	names, err := i.Busy(ctx)
	if err != nil {
		return err
	}
	if len(names) > 0 {
		return &BusyError{names}
	}
	return nil
}

func (i *Installer) run(ctx context.Context, v string) {
	err := i.fetchAndHandOver(ctx, v)
	if err == nil {
		i.mu.Lock()
		defer i.mu.Unlock()
		i.local = helper.State{} // the helper reports from here on
		return
	}
	i.Log.Error("update not started", "version", v, "err", err)
	i.mu.Lock()
	s := i.local
	i.mu.Unlock()
	s.Phase, s.FinishedAt = helper.PhaseFailed, i.Now().UTC()
	s.Error = "Nothing was changed: " + err.Error() + "."
	i.record(ctx, s)
	i.mu.Lock()
	defer i.mu.Unlock()
	i.local = s
}

func (i *Installer) fetchAndHandOver(ctx context.Context, v string) error {
	base := filepath.Join(i.DataDir, helper.StagingDir)
	defer func() { _ = os.RemoveAll(base) }()
	if err := os.RemoveAll(base); err != nil {
		return err
	}
	st, err := i.Helper.UpdateStatus(ctx)
	if err != nil {
		return err
	}
	req := helper.UpdateRequest{Version: v}
	if err := i.download(ctx, base, v); err != nil {
		return err
	}
	if !st.RollbackReady {
		// Installed some other way: fetch the running version as well, so
		// that there is something to go back to.
		req.Previous = i.Current
		if err := i.download(ctx, base, i.Current); err != nil {
			return say.Errorf("the installed version could not be downloaded as a way back: %w", err)
		}
	}
	// Something may have started during the download.
	if err := i.checkBusy(ctx); err != nil {
		return err
	}
	_, err = i.Helper.Update(ctx, req)
	return err
}

// download fetches and verifies one release into base/<version>. The helper
// verifies again; checking here gives a clear message early.
func (i *Installer) download(ctx context.Context, base, v string) error {
	if !release.ValidVersion(v) {
		return fmt.Errorf("invalid version %q", v)
	}
	dir := filepath.Join(base, v)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	for _, f := range []struct {
		name string
		max  int64
	}{{release.SumsFile, release.MaxSmallBytes}, {release.SignatureFile, release.MaxSmallBytes}, {i.File(v), release.MaxPackageBytes}} {
		err := i.fetchFile(ctx, i.DownloadURL+"/v"+v+"/"+f.name, filepath.Join(dir, f.name), f.max)
		if errors.Is(err, errMissing) && f.name == release.SignatureFile {
			return say.Errorf("version %s is not signed", v)
		}
		if err != nil {
			return fmt.Errorf("download %s: %w", f.name, err)
		}
	}
	sums, err := os.ReadFile(filepath.Join(dir, release.SumsFile)) //nolint:gosec // validated version
	if err != nil {
		return err
	}
	sig, err := os.ReadFile(filepath.Join(dir, release.SignatureFile)) //nolint:gosec // validated version
	if err != nil {
		return err
	}
	want, err := release.VerifySums(i.Keys, v, i.File(v), sums, sig)
	if err != nil {
		return err
	}
	deb, err := os.Open(filepath.Join(dir, i.File(v))) //nolint:gosec // validated version
	if err != nil {
		return err
	}
	defer func() { _ = deb.Close() }()
	return release.CheckSHA256(deb, want)
}

var errMissing = say.New("the file is not there")

func (i *Installer) fetchFile(ctx context.Context, url, dst string, limit int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", version.UserAgent())
	resp, err := i.Downloads.Do(req) //nolint:gosec // fixed GitHub URL with a validated version
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return errMissing
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub answered %s", resp.Status)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640) //nolint:gosec // validated version
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, limit+1))
	if err == nil && n > limit {
		err = say.New("the file is too large")
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// RunAuto records how the last update ended, then installs new releases at
// 4 AM on days the setting is on. check is false when update checks are
// turned off in the configuration.
func (i *Installer) RunAuto(ctx context.Context, check bool) {
	i.recordResult(ctx)
	if !check {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(nextAuto(i.Now()).Sub(i.Now())):
		}
		i.auto(ctx)
	}
}

// nextAuto is the next 4 AM after t.
func nextAuto(t time.Time) time.Time {
	n := time.Date(t.Year(), t.Month(), t.Day(), autoHour, 0, 0, 0, t.Location())
	if !n.After(t) {
		n = time.Date(t.Year(), t.Month(), t.Day()+1, autoHour, 0, 0, 0, t.Location())
	}
	return n
}

func (i *Installer) auto(ctx context.Context) {
	if !i.Prefs(ctx).Auto {
		return
	}
	if err := i.Check(ctx); err != nil {
		i.Log.Warn("automatic update: check failed", "err", err)
		return
	}
	info := i.Info()
	if !info.Available {
		return
	}
	// Do not try a version again every night that already failed here.
	if st, _ := i.State(ctx); st.To == info.Latest && (st.Phase == helper.PhaseRolledBack || st.Phase == helper.PhaseFailed) && st.From != "" && i.fromHelper(st) {
		i.Log.Warn("automatic update skipped: this version failed before", "version", info.Latest)
		return
	}
	details := map[string]any{"from": i.Current, "to": info.Latest, "automatic": true}
	if err := i.Install(ctx, info.Latest); err != nil {
		i.Log.Warn("automatic update not started", "err", err)
		return
	}
	i.audit(ctx, "system.update_started", details)
}

// fromHelper tells a real installation attempt from a failed download,
// which is worth trying again.
func (i *Installer) fromHelper(s helper.State) bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return !s.StartedAt.Equal(i.local.StartedAt)
}

func (i *Installer) audit(ctx context.Context, action string, details map[string]any) {
	if i.Audit != nil {
		i.Audit(ctx, action, details)
	}
}

// recordResult notes how the update that restarted the panel ended. The
// helper is still watching the panel right after the start, hence the wait.
func (i *Installer) recordResult(ctx context.Context) {
	for range 60 {
		st, err := i.Helper.UpdateStatus(ctx)
		if err != nil {
			return
		}
		if !st.State.Active() {
			i.record(ctx, st.State)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

// record writes a finished update to the activity log, unless it or a later
// one is there already.
func (i *Installer) record(ctx context.Context, s helper.State) {
	action := map[string]string{
		helper.PhaseDone:       "system.update_done",
		helper.PhaseRolledBack: "system.update_rolled_back",
		helper.PhaseFailed:     "system.update_failed",
	}[s.Phase]
	if action == "" {
		return
	}
	i.recordMu.Lock()
	defer i.recordMu.Unlock()
	if v, err := i.Store.GetSetting(ctx, seenSetting); err == nil {
		if seen, err := time.Parse(time.RFC3339Nano, v); err == nil && !s.StartedAt.After(seen) {
			return
		}
	}
	d := map[string]any{"from": s.From, "to": s.To}
	if s.Error != "" {
		d["error"] = s.Error
	}
	i.audit(ctx, action, d)
	if err := i.Store.SetSetting(ctx, seenSetting, s.StartedAt.Format(time.RFC3339Nano)); err != nil {
		i.Log.Error("store update result", "err", err)
	}
}
