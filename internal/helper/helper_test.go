// SPDX-License-Identifier: AGPL-3.0-or-later

package helper

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/release"
	"github.com/azzzooiho/hearthkeep/internal/release/releasetest"
)

// fakeSys is a machine whose packages are text files holding
// "name version arch".
type fakeSys struct {
	installed string
	db        string // the panel's database file
	broken    string // a version that never becomes healthy
	failInst  string // a version whose installation fails
	stopErr   error
	running   bool
	crashes   int
	startedOn []string // "version: database" at each start
	calls     []string

	ufw         *fakeUFW
	runFirewall func() error
	runGate     func() error
	command     command
}

func (s *fakeSys) RunGate(context.Context) error     { return s.runGate() }
func (s *fakeSys) RunFirewall(context.Context) error { return s.runFirewall() }
func (s *fakeSys) Command(ctx context.Context, name string, args ...string) (string, error) {
	if s.command != nil {
		return s.command(ctx, name, args...)
	}
	return s.ufw.run(ctx, name, args...)
}

func (s *fakeSys) Installed(context.Context) (string, error) { return s.installed, nil }
func (s *fakeSys) PackageInfo(_ context.Context, deb string) (n, v, a string, err error) {
	b, err := os.ReadFile(deb)
	f := strings.Fields(string(b))
	if err != nil || len(f) != 3 {
		return "", "", "", errors.New("bad package")
	}
	return f[0], f[1], f[2], nil
}
func (s *fakeSys) Older(_ context.Context, a, b string) bool { return a < b }
func (s *fakeSys) Install(ctx context.Context, deb string) error {
	_, v, _, err := s.PackageInfo(ctx, deb)
	if err != nil {
		return err
	}
	s.calls = append(s.calls, "install "+v)
	if v == s.failInst {
		return errors.New("dpkg said no")
	}
	s.installed = v
	return s.StartPanel(ctx)
}
func (s *fakeSys) Repair(context.Context)          { s.calls = append(s.calls, "repair") }
func (s *fakeSys) StopPanel(context.Context) error { s.running = false; return s.stopErr }
func (s *fakeSys) StartPanel(context.Context) error {
	s.running = true
	b, _ := os.ReadFile(s.db)
	s.startedOn = append(s.startedOn, s.installed+": "+string(b))
	// A starting panel migrates its database.
	return os.WriteFile(s.db, []byte("db of "+s.installed), 0o600)
}
func (s *fakeSys) Healthy(context.Context) error {
	if !s.running || s.installed == s.broken {
		return errors.New("not ready")
	}
	return nil
}
func (s *fakeSys) Crashes(context.Context) int                { return s.crashes }
func (s *fakeSys) PanelLog(context.Context, time.Time) string { return "panic: boom" }
func (s *fakeSys) StartUpdate(context.Context) error          { s.calls = append(s.calls, "start"); return nil }

func pkg(v string) []byte { return []byte("hearthkeep " + v + " amd64") }

type rig struct {
	h   *Helper
	sys *fakeSys
	key releasetest.Key
}

func newRig(t *testing.T) rig {
	t.Helper()
	data := t.TempDir()
	if err := os.MkdirAll(filepath.Join(data, "db"), 0o750); err != nil {
		t.Fatal(err)
	}
	sys := &fakeSys{installed: "1.0.0", db: filepath.Join(data, "db", "hearthkeep.db"), running: true}
	if err := os.WriteFile(sys.db, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	key := releasetest.NewKey(t)
	h := New(t.TempDir(), data, sys, slog.New(slog.DiscardHandler))
	h.Keys, h.KeyErr = key.Pub, nil
	h.HealthTimeout, h.HealthEvery, h.Settle = 30*time.Millisecond, time.Millisecond, 3*time.Millisecond
	if err := os.WriteFile(h.installedDeb(), pkg("1.0.0"), 0o600); err != nil {
		t.Fatal(err)
	}
	return rig{h, sys, key}
}

func (r rig) stage(t *testing.T, v string, files map[string][]byte) string {
	t.Helper()
	dir := filepath.Join(r.h.DataDir, StagingDir, v)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for n, b := range files {
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func (r rig) dbIs(t *testing.T, want string) {
	t.Helper()
	b, err := os.ReadFile(r.sys.db)
	if err != nil || string(b) != want {
		t.Fatalf("database is %q (%v), want %q", b, err, want)
	}
}

func TestUpdateSucceeds(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	r.stage(t, "1.1.0", r.key.Files("1.1.0", pkg("1.1.0")))
	s, err := r.h.Prepare(ctx, UpdateRequest{Version: "1.1.0"})
	if err != nil || s.Phase != PhaseQueued {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := r.h.Prepare(ctx, UpdateRequest{Version: "1.1.0"}); err == nil {
		t.Fatal("second update accepted while one is queued")
	}
	if err := r.h.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	st, _ := r.h.Status(ctx)
	if st.State.Phase != PhaseDone || !st.RollbackReady || r.sys.installed != "1.1.0" || !r.sys.running {
		t.Fatalf("%+v %+v", st, r.sys)
	}
	r.dbIs(t, "db of 1.1.0")
	if _, err := os.Stat(r.h.dbCopy()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("database copy left behind")
	}
	// Applying again (e.g. at the next boot) does nothing.
	n := len(r.sys.calls)
	if err := r.h.Apply(ctx); err != nil || len(r.sys.calls) != n {
		t.Fatal("a finished update ran again")
	}
}

func TestBrokenVersionRollsBack(t *testing.T) {
	for _, how := range []string{"unhealthy", "install fails"} {
		t.Run(how, func(t *testing.T) {
			r, ctx := newRig(t), context.Background()
			if how == "unhealthy" {
				r.sys.broken = "1.1.0"
			} else {
				r.sys.failInst = "1.1.0"
			}
			r.stage(t, "1.1.0", r.key.Files("1.1.0", pkg("1.1.0")))
			if _, err := r.h.Prepare(ctx, UpdateRequest{Version: "1.1.0"}); err != nil {
				t.Fatal(err)
			}
			if err := r.h.Apply(ctx); err != nil {
				t.Fatal(err)
			}
			st, _ := r.h.Status(ctx)
			if st.State.Phase != PhaseRolledBack || st.State.Error == "" || r.sys.installed != "1.0.0" || !r.sys.running {
				t.Fatalf("%+v %+v", st, r.sys)
			}
			if how == "unhealthy" && st.State.Log != "panic: boom" {
				t.Fatalf("log %q", st.State.Log)
			}
			i := slices.IndexFunc(r.sys.startedOn, func(s string) bool { return strings.HasPrefix(s, "1.0.0: ") })
			if i < 0 || r.sys.startedOn[i] != "1.0.0: original" || slices.Contains(r.sys.startedOn, "1.0.0: db of 1.1.0") {
				t.Fatalf("old version started on the wrong database: %q", r.sys.startedOn)
			}
		})
	}
}

// A version that keeps crashing is given up on without the full wait.
func TestCrashLoopEndsTheWait(t *testing.T) {
	r := newRig(t)
	r.sys.broken, r.sys.crashes = "1.0.0", maxCrashes
	r.h.HealthTimeout = time.Hour
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.h.waitHealthy(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("got %v", err)
	}
}

func TestPowerCutDuringInstallRollsBack(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	if err := r.h.saveDB(); err != nil {
		t.Fatal(err)
	}
	r.sys.installed = "1.1.0"
	if err := r.h.writeState(State{Phase: PhaseInstalling, From: "1.0.0", To: "1.1.0"}); err != nil {
		t.Fatal(err)
	}
	if err := r.h.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	st, _ := r.h.Status(ctx)
	if st.State.Phase != PhaseRolledBack || r.sys.installed != "1.0.0" || !slices.Contains(r.sys.calls, "repair") {
		t.Fatalf("%+v %+v", st, r.sys)
	}
}

func TestStopFailureChangesNothing(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	r.stage(t, "1.1.0", r.key.Files("1.1.0", pkg("1.1.0")))
	if _, err := r.h.Prepare(ctx, UpdateRequest{Version: "1.1.0"}); err != nil {
		t.Fatal(err)
	}
	r.sys.stopErr = errors.New("no")
	if err := r.h.Apply(ctx); err == nil {
		t.Fatal("no error")
	}
	st, _ := r.h.Status(ctx)
	if st.State.Phase != PhaseFailed || r.sys.installed != "1.0.0" {
		t.Fatalf("%+v", st)
	}
	r.dbIs(t, "original")
}

func TestPrepareRefuses(t *testing.T) {
	good := func(r rig, v string) map[string][]byte { return r.key.Files(v, pkg(v)) }
	for name, c := range map[string]struct {
		req  UpdateRequest
		prep func(t *testing.T, r rig)
	}{
		"path in version": {UpdateRequest{Version: "../../etc"}, func(*testing.T, rig) {}},
		"nothing staged":  {UpdateRequest{Version: "1.1.0"}, func(*testing.T, rig) {}},
		"older": {UpdateRequest{Version: "0.9.0"}, func(t *testing.T, r rig) {
			r.stage(t, "0.9.0", good(r, "0.9.0"))
		}},
		"same": {UpdateRequest{Version: "1.0.0"}, func(t *testing.T, r rig) {
			r.stage(t, "1.0.0", good(r, "1.0.0"))
		}},
		"unsigned": {UpdateRequest{Version: "1.1.0"}, func(t *testing.T, r rig) {
			f := good(r, "1.1.0")
			delete(f, release.SignatureFile)
			r.stage(t, "1.1.0", f)
		}},
		"other key": {UpdateRequest{Version: "1.1.0"}, func(t *testing.T, r rig) {
			r.stage(t, "1.1.0", releasetest.NewKey(t).Files("1.1.0", pkg("1.1.0")))
		}},
		"changed package": {UpdateRequest{Version: "1.1.0"}, func(t *testing.T, r rig) {
			f := good(r, "1.1.0")
			f[release.PackageFile("1.1.0")] = []byte("hearthkeep 1.1.0 amd64 evil")
			r.stage(t, "1.1.0", f)
		}},
		"old release relabelled": {UpdateRequest{Version: "1.1.0"}, func(t *testing.T, r rig) {
			f := good(r, "0.9.0")
			f[release.PackageFile("1.1.0")] = pkg("0.9.0")
			r.stage(t, "1.1.0", f)
		}},
		"wrong package inside": {UpdateRequest{Version: "1.1.0"}, func(t *testing.T, r rig) {
			r.stage(t, "1.1.0", r.key.Files("1.1.0", []byte("bash 1.1.0 amd64")))
		}},
		"link out of the data folder": {UpdateRequest{Version: "1.1.0"}, func(t *testing.T, r rig) {
			f := good(r, "1.1.0")
			out := filepath.Join(t.TempDir(), "sums")
			_ = os.WriteFile(out, f[release.SumsFile], 0o600)
			delete(f, release.SumsFile)
			dir := r.stage(t, "1.1.0", f)
			if err := os.Symlink(out, filepath.Join(dir, release.SumsFile)); err != nil {
				t.Fatal(err)
			}
		}},
		"pipe": {UpdateRequest{Version: "1.1.0"}, func(t *testing.T, r rig) {
			f := good(r, "1.1.0")
			delete(f, release.SumsFile)
			dir := r.stage(t, "1.1.0", f)
			if err := syscall.Mkfifo(filepath.Join(dir, release.SumsFile), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		"no way back": {UpdateRequest{Version: "1.1.0"}, func(t *testing.T, r rig) {
			r.stage(t, "1.1.0", good(r, "1.1.0"))
			_ = os.Remove(r.h.installedDeb())
		}},
		"build without a key": {UpdateRequest{Version: "1.1.0"}, func(t *testing.T, r rig) {
			r.stage(t, "1.1.0", good(r, "1.1.0"))
			r.h.KeyErr = release.ErrNoKey
		}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			c.prep(t, r)
			_, err := r.h.Prepare(context.Background(), c.req)
			var ue userError
			if !errors.As(err, &ue) {
				t.Fatalf("got %v", err)
			}
			if len(r.sys.calls) != 0 {
				t.Fatalf("something ran: %v", r.sys.calls)
			}
			if st, _ := r.h.Status(context.Background()); st.State.Phase != PhaseIdle {
				t.Fatalf("state %+v", st)
			}
		})
	}
}

func TestPreviousPackageCanBeStaged(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	_ = os.Remove(r.h.installedDeb())
	r.stage(t, "1.1.0", r.key.Files("1.1.0", pkg("1.1.0")))
	r.stage(t, "1.0.0", r.key.Files("1.0.0", pkg("1.0.0")))
	if _, err := r.h.Prepare(ctx, UpdateRequest{Version: "1.1.0", Previous: "1.0.0"}); err != nil {
		t.Fatal(err)
	}
	if !r.h.rollbackReady(ctx) {
		t.Fatal("not ready to roll back")
	}
}

// A link planted in the db folder must not make root write outside it.
func TestRestoreDoesNotFollowLinks(t *testing.T) {
	r := newRig(t)
	if err := r.h.saveDB(); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(t.TempDir(), "victim")
	_ = os.WriteFile(victim, []byte("safe"), 0o600)
	_ = os.Remove(r.sys.db)
	if err := os.Symlink(victim, r.sys.db); err != nil {
		t.Fatal(err)
	}
	if err := r.h.restoreDB(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "safe" {
		t.Fatalf("victim overwritten with %q", b)
	}
	r.dbIs(t, "original")
}

// serveRig runs the helper on a socket for the length of the test.
func serveRig(t *testing.T, r rig) *Client {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "h.sock")
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = r.h.Serve(ctx, lis, time.Minute) }()
	t.Cleanup(func() { stop(); <-done })
	return NewClient(sock)
}

func TestClientAndServer(t *testing.T) {
	r := newRig(t)
	sock := filepath.Join(t.TempDir(), "h.sock")
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.h.Serve(context.Background(), lis, 300*time.Millisecond) }()
	c, ctx := NewClient(sock), context.Background()
	if st, err := c.UpdateStatus(ctx); err != nil || st.State.Phase != PhaseIdle || !st.RollbackReady {
		t.Fatalf("%+v %v", st, err)
	}
	if _, err := c.Update(ctx, UpdateRequest{Version: "1.1.0"}); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("got %v", err)
	}
	r.stage(t, "1.1.0", r.key.Files("1.1.0", pkg("1.1.0")))
	if s, err := c.Update(ctx, UpdateRequest{Version: "1.1.0"}); err != nil || s.To != "1.1.0" {
		t.Fatalf("%+v %v", s, err)
	}
	if err := <-done; err != nil {
		t.Fatalf("idle exit: %v", err)
	}
	if _, err := c.UpdateStatus(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}
