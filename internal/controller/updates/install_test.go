// SPDX-License-Identifier: AGPL-3.0-or-later

package updates

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/helper"
	"github.com/azzzooiho/hearthkeep/internal/release"
	"github.com/azzzooiho/hearthkeep/internal/release/releasetest"
)

type memStore struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memStore) GetSetting(_ context.Context, k string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.m[k]; ok {
		return v, nil
	}
	return "", errors.New("not found")
}

func (s *memStore) SetSetting(_ context.Context, k, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[k] = v
	return nil
}

// fakeHelper verifies like the real one and remembers what it was asked.
type fakeHelper struct {
	mu     sync.Mutex
	status helper.Status
	got    []helper.UpdateRequest
	data   string
	files  []string
}

func (h *fakeHelper) UpdateStatus(context.Context) (helper.Status, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.status, nil
}

func (h *fakeHelper) Update(_ context.Context, r helper.UpdateRequest) (helper.State, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.got = append(h.got, r)
	h.files, _ = filepath.Glob(filepath.Join(h.data, "updates", "*", "*"))
	h.status.State = helper.State{Phase: helper.PhaseQueued, From: "1.0.0", To: r.Version, StartedAt: time.Now()}
	return h.status.State, nil
}

type fixture struct {
	i       *Installer
	h       *fakeHelper
	key     releasetest.Key
	files   map[string][]byte // path under /dl/ -> content
	audited []string
	list    string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{key: releasetest.NewKey(t), files: map[string][]byte{}}
	f.list = `[{"tag_name":"v1.1.0","body":"## Fixed\n- things","published_at":"2026-12-01T00:00:00Z"},
		{"tag_name":"v1.2.0-rc.9","prerelease":true},{"tag_name":"v1.2.0-rc.10","prerelease":true},{"tag_name":"v9.0.0","draft":true}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch p := r.URL.Path; {
		case p == "/repos/o/r/releases":
			_, _ = fmt.Fprint(w, f.list)
		case p == "/repos/o/r/releases/latest":
			_, _ = fmt.Fprint(w, strings.TrimSuffix(strings.SplitAfter(strings.TrimPrefix(f.list, "["), "},")[0], ","))
		case strings.HasPrefix(p, "/dl/") && f.files[p[4:]] != nil:
			_, _ = w.Write(f.files[p[4:]])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	data := t.TempDir()
	f.h = &fakeHelper{status: helper.Status{State: helper.State{Phase: helper.PhaseIdle}, RollbackReady: true}, data: data}
	c := &Checker{Repo: "o/r", Current: "1.0.0", BaseURL: srv.URL, Client: srv.Client(), Log: slog.New(slog.DiscardHandler)}
	f.i = NewInstaller(c, &memStore{m: map[string]string{}}, f.h, data)
	f.i.Keys, f.i.KeyErr, f.i.DownloadURL = f.key.Pub, nil, srv.URL+"/dl"
	f.i.Audit = func(_ context.Context, a string, _ map[string]any) { f.audited = append(f.audited, a) }
	return f
}

func (f *fixture) publish(v string) {
	for n, b := range f.key.Files(v, []byte("deb "+v)) {
		f.files["v"+v+"/"+n] = b
	}
}

// settle waits for the download to end and returns the resulting state.
func (f *fixture) settle(t *testing.T) helper.State {
	t.Helper()
	for range 500 {
		if s, _ := f.i.State(context.Background()); s.Phase != PhaseDownloading {
			return s
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("download did not end")
	return helper.State{}
}

func TestInstall(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	f.publish("1.1.0")
	if err := f.i.Install(ctx, "1.1.0"); !errors.Is(err, ErrNotAvailable) {
		t.Fatalf("installed without a check: %v", err)
	}
	if err := f.i.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.i.Info(); n.Latest != "1.1.0" || !strings.Contains(n.Notes, "things") || n.Published.IsZero() {
		t.Fatalf("%+v", n)
	}
	if err := f.i.Install(ctx, "1.0.5"); !errors.Is(err, ErrNotAvailable) {
		t.Fatalf("other version accepted: %v", err)
	}
	if err := f.i.Install(ctx, "1.1.0"); err != nil {
		t.Fatal(err)
	}
	if s := f.settle(t); s.Phase != helper.PhaseQueued {
		t.Fatalf("%+v", s)
	}
	if len(f.h.got) != 1 || f.h.got[0] != (helper.UpdateRequest{Version: "1.1.0"}) || len(f.h.files) != 3 {
		t.Fatalf("%+v %v", f.h.got, f.h.files)
	}
	if err := f.i.Install(ctx, "1.1.0"); !errors.Is(err, ErrRunning) {
		t.Fatalf("second update: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.h.data, "updates")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("download left behind")
	}
}

func TestInstallFetchesWayBack(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	f.h.status.RollbackReady = false
	f.publish("1.1.0")
	f.publish("1.0.0")
	_ = f.i.Check(ctx)
	if err := f.i.Install(ctx, "1.1.0"); err != nil {
		t.Fatal(err)
	}
	f.settle(t)
	if len(f.h.got) != 1 || f.h.got[0].Previous != "1.0.0" || len(f.h.files) != 6 {
		t.Fatalf("%+v %v", f.h.got, f.h.files)
	}
}

func TestBadDownloadsNeverReachTheHelper(t *testing.T) {
	for name, spoil := range map[string]func(f *fixture){
		"unsigned":  func(f *fixture) { delete(f.files, "v1.1.0/"+release.SignatureFile) },
		"changed":   func(f *fixture) { f.files["v1.1.0/"+release.PackageFile("1.1.0")] = []byte("evil") },
		"other key": func(f *fixture) { f.i.Keys = releasetest.NewKey(&testing.T{}).Pub },
		"missing":   func(f *fixture) { delete(f.files, "v1.1.0/"+release.PackageFile("1.1.0")) },
	} {
		t.Run(name, func(t *testing.T) {
			f, ctx := newFixture(t), context.Background()
			f.publish("1.1.0")
			spoil(f)
			_ = f.i.Check(ctx)
			if err := f.i.Install(ctx, "1.1.0"); err != nil {
				t.Fatal(err)
			}
			s := f.settle(t)
			if s.Phase != helper.PhaseFailed || !strings.HasPrefix(s.Error, "Nothing was changed: ") || len(f.h.got) != 0 {
				t.Fatalf("%+v %v", s, f.h.got)
			}
		})
	}
}

func TestBusyServersHoldTheUpdate(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	f.publish("1.1.0")
	_ = f.i.Check(ctx)
	f.i.Busy = func(context.Context) ([]string, error) { return []string{"Survival"}, nil }
	var be *BusyError
	if err := f.i.Install(ctx, "1.1.0"); !errors.As(err, &be) || !strings.Contains(err.Error(), "Survival") {
		t.Fatalf("got %v", err)
	}
}

func TestBetaChannel(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	if err := f.i.SetPrefs(ctx, Prefs{Beta: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.i.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.i.Info(); n.Latest != "1.2.0-rc.10" || !n.Beta {
		t.Fatalf("%+v", n)
	}
}

func TestAutomatic(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	f.publish("1.1.0")
	f.i.auto(ctx) // off by default
	if f.i.Info().Latest != "" {
		t.Fatal("checked although automatic updates are off")
	}
	_ = f.i.SetPrefs(ctx, Prefs{Auto: true})

	// A version that was rolled back is not tried again.
	f.h.status.State = helper.State{Phase: helper.PhaseRolledBack, From: "1.0.0", To: "1.1.0", StartedAt: time.Now().Add(-time.Hour)}
	f.i.auto(ctx)
	if f.settle(t); len(f.h.got) != 0 {
		t.Fatal("a failed version was tried again")
	}

	f.h.status.State = helper.State{Phase: helper.PhaseIdle}
	f.i.auto(ctx)
	f.settle(t)
	if len(f.h.got) != 1 || len(f.audited) != 1 || f.audited[0] != "system.update_started" {
		t.Fatalf("%v %v", f.h.got, f.audited)
	}
}

func TestNextAuto(t *testing.T) {
	loc := time.FixedZone("x", 3600)
	for in, want := range map[time.Time]time.Time{
		time.Date(2026, 12, 31, 3, 59, 0, 0, loc): time.Date(2026, 12, 31, 4, 0, 0, 0, loc),
		time.Date(2026, 12, 31, 4, 0, 0, 0, loc):  time.Date(2027, 1, 1, 4, 0, 0, 0, loc),
	} {
		if got := nextAuto(in); !got.Equal(want) {
			t.Errorf("nextAuto(%v) = %v", in, got)
		}
	}
}

func TestResultIsRecordedOnce(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	f.i.recordResult(ctx)
	f.h.status.State = helper.State{Phase: helper.PhaseRolledBack, From: "1.0.0", To: "1.1.0", Error: "x", StartedAt: time.Now()}
	f.i.recordResult(ctx)
	f.i.recordResult(ctx)
	if len(f.audited) != 1 || f.audited[0] != "system.update_rolled_back" {
		t.Fatalf("%v", f.audited)
	}
}

// An update started right after another must not hide how that one ended,
// and a failed download is recorded too.
func TestNextUpdateKeepsTheLastResult(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	f.h.status.State = helper.State{Phase: helper.PhaseDone, From: "0.9.0", To: "1.0.0", StartedAt: time.Now().Add(-time.Minute)}
	_ = f.i.Check(ctx)
	if err := f.i.Install(ctx, "1.1.0"); err != nil { // nothing published: the download fails
		t.Fatal(err)
	}
	f.settle(t)
	f.i.recordResult(ctx)
	if got := strings.Join(f.audited, " "); got != "system.update_done system.update_failed" {
		t.Fatalf("activity log: %s", got)
	}
}
