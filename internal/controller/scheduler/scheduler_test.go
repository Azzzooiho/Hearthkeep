// SPDX-License-Identifier: AGPL-3.0-or-later

package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/db"
)

// fakeInstances records what the scheduler asks for.
type fakeInstances struct {
	mu           sync.Mutex
	running      bool
	players      *instances.Players
	canBroadcast bool
	maintenance  bool
	update       instances.UpdateInfo
	updateErr    error
	calls        []string
	lastError    string
	started      time.Time
}

func (f *fakeInstances) call(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
}

func (f *fakeInstances) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *fakeInstances) Get(_ context.Context, id string) (store.Instance, error) {
	return store.Instance{ID: id}, nil
}

func (f *fakeInstances) CheckMaintenance(ctx context.Context, _ string) error {
	if f.maintenance && !instances.IsAdmin(ctx) {
		return instances.ErrMaintenance
	}
	return nil
}

func (f *fakeInstances) IsRunning(string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running
}

func (f *fakeInstances) StartedAt(string) time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.started
}

func (f *fakeInstances) Players(string) *instances.Players {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.players
}

func (f *fakeInstances) CanBroadcast(store.Instance) bool { return f.canBroadcast }

func (f *fakeInstances) Broadcast(_ context.Context, _, msg string) error {
	f.call("say " + msg)
	return nil
}

func (f *fakeInstances) SendCommand(_ context.Context, _, line string) error {
	f.call("cmd " + line)
	return nil
}

func (f *fakeInstances) setRunning(r bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running = r
}

func (f *fakeInstances) Start(context.Context, string) error {
	f.call("start")
	f.setRunning(true)
	return nil
}

func (f *fakeInstances) Stop(context.Context, string) error {
	f.call("stop")
	f.setRunning(false)
	return nil
}

func (f *fakeInstances) Restart(context.Context, string) error {
	f.call("restart")
	return nil
}

func (f *fakeInstances) UpdateBuild(context.Context, string) error {
	f.call("update build")
	return nil
}

func (f *fakeInstances) Backup(_ context.Context, _ string, req instances.BackupRequest) (store.Backup, <-chan error, error) {
	f.call("backup " + req.Kind + " " + req.Note)
	done := make(chan error, 1)
	done <- nil
	return store.Backup{}, done, nil
}

func (f *fakeInstances) CheckUpdate(context.Context, string) (instances.UpdateInfo, error) {
	return f.update, f.updateErr
}

func (f *fakeInstances) WaitIdle(context.Context, string, time.Duration) error { return nil }

func (f *fakeInstances) LastError(string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastError
}

type harness struct {
	s      *Scheduler
	st     *store.Store
	fake   *fakeInstances
	slept  []time.Duration
	sleepM sync.Mutex
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	st := store.New(d)
	if err := st.CreateInstance(ctx, store.Instance{ID: "srv1", Name: "Survival", TemplateID: "minecraft-java", NodeID: "local",
		InstallState: store.InstallInstalled}); err != nil {
		t.Fatal(err)
	}
	h := &harness{st: st, fake: &fakeInstances{running: true, canBroadcast: true}}
	h.s = New(Deps{
		Store: st, Instances: h.fake, Log: slog.New(slog.DiscardHandler), Location: time.UTC,
		Sleep: func(ctx context.Context, d time.Duration) error {
			h.sleepM.Lock()
			h.slept = append(h.slept, d)
			h.sleepM.Unlock()
			return ctx.Err()
		},
	})
	return h
}

func (h *harness) add(t *testing.T, sc store.Schedule) store.Schedule {
	t.Helper()
	sc.InstanceID, sc.Enabled = "srv1", true
	if sc.Name == "" {
		sc.Name = "task"
	}
	if sc.Cron == "" {
		sc.Cron = "0 4 * * *"
	}
	out, err := h.st.CreateSchedule(context.Background(), sc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// run starts a schedule now and waits for its result.
func (h *harness) run(t *testing.T, sc store.Schedule) store.Schedule {
	t.Helper()
	if !h.s.Start(sc, "admin") {
		t.Fatal("not started")
	}
	deadline := time.Now().Add(5 * time.Second)
	for h.s.Running(sc.ID) {
		if time.Now().After(deadline) {
			t.Fatal("run did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}
	got, err := h.st.Schedule(context.Background(), "srv1", sc.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestParse(t *testing.T) {
	for _, ok := range []string{"0 4 * * *", "*/15 * * * *", "30 3 * * 1-5", "@daily", "@weekly"} {
		if _, err := Parse(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "0 4 * *", "0 0 4 * * *", "@every 5m", "61 * * * *", "nonsense"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	at := time.Date(2026, 12, 19, 3, 59, 0, 0, time.UTC)
	runs, err := NextRuns("0 4 * * *", at, 2)
	if err != nil || len(runs) != 2 || !runs[0].Equal(at.Add(time.Minute)) || !runs[1].Equal(at.Add(24*time.Hour+time.Minute)) {
		t.Fatalf("next runs = %v, %v", runs, err)
	}
}

func TestTickStartsDueSchedules(t *testing.T) {
	h := newHarness(t)
	due := h.add(t, store.Schedule{Action: store.ActionCommand, Command: "say due", Cron: "0 4 * * *"})
	h.add(t, store.Schedule{Action: store.ActionCommand, Command: "say not due", Cron: "0 5 * * *"})
	off := h.add(t, store.Schedule{Action: store.ActionCommand, Command: "say disabled", Cron: "0 4 * * *"})
	off.Enabled = false
	if _, err := h.st.UpdateSchedule(context.Background(), off); err != nil {
		t.Fatal(err)
	}
	h.s.Tick(context.Background(), time.Date(2026, 12, 19, 4, 0, 0, 0, time.UTC))
	eventually(t, func() bool { return !h.s.Running(due.ID) && len(h.fake.Calls()) == 1 })
	if got := h.fake.Calls(); !slices.Equal(got, []string{"cmd say due"}) {
		t.Fatalf("calls: %v", got)
	}
	sc, _ := h.st.Schedule(context.Background(), "srv1", due.ID)
	if sc.LastResult != store.RunOK || sc.LastRunAt == nil {
		t.Fatalf("result: %+v", sc)
	}
}

func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRestartCountdown(t *testing.T) {
	h := newHarness(t)
	sc := h.run(t, h.add(t, store.Schedule{Action: store.ActionRestart, WarnMinutes: 5}))
	if sc.LastResult != store.RunOK {
		t.Fatalf("result: %s %s", sc.LastResult, sc.LastMessage)
	}
	want := []string{
		"say Server restart in 5 minutes.", "say Server restart in 3 minutes.", "say Server restart in 2 minutes.",
		"say Server restart in 1 minute.", "say Server restart in 30 seconds.", "say Server restart in 10 seconds.", "restart",
	}
	if got := h.fake.Calls(); !slices.Equal(got, want) {
		t.Fatalf("calls:\n%v\nwant\n%v", got, want)
	}
	var total time.Duration
	for _, d := range h.slept {
		total += d
	}
	if total != 5*time.Minute {
		t.Fatalf("countdown slept %v (%v)", total, h.slept)
	}
}

func TestCountdownWithoutBroadcastDoesNotWait(t *testing.T) {
	h := newHarness(t)
	h.fake.canBroadcast = false
	sc := h.run(t, h.add(t, store.Schedule{Action: store.ActionStop, WarnMinutes: 10}))
	if sc.LastResult != store.RunOK || !slices.Equal(h.fake.Calls(), []string{"stop"}) || len(h.slept) != 0 {
		t.Fatalf("result %s, calls %v, slept %v", sc.LastResult, h.fake.Calls(), h.slept)
	}
}

func TestOnlyWhenEmpty(t *testing.T) {
	h := newHarness(t)
	sc := h.add(t, store.Schedule{Action: store.ActionRestart, OnlyWhenEmpty: true})

	// Unknown player count: skip rather than kick players.
	if got := h.run(t, sc); got.LastResult != store.RunSkipped || !strings.Contains(got.LastMessage, "can't tell") {
		t.Fatalf("unknown players: %s %s", got.LastResult, got.LastMessage)
	}
	h.fake.players = &instances.Players{Online: 2}
	if got := h.run(t, sc); got.LastResult != store.RunSkipped || got.LastMessage != "Skipped: 2 players are online." {
		t.Fatalf("players online: %s %s", got.LastResult, got.LastMessage)
	}
	h.fake.players = &instances.Players{Online: 0}
	if got := h.run(t, sc); got.LastResult != store.RunOK {
		t.Fatalf("empty: %s %s", got.LastResult, got.LastMessage)
	}
	if got := h.fake.Calls(); !slices.Equal(got, []string{"restart"}) {
		t.Fatalf("calls: %v", got)
	}
}

func TestSkipsWhenNotRunning(t *testing.T) {
	h := newHarness(t)
	h.fake.running = false
	for _, action := range []string{store.ActionRestart, store.ActionStop, store.ActionCommand} {
		sc := h.run(t, h.add(t, store.Schedule{Action: action, Command: "say hi"}))
		if sc.LastResult != store.RunSkipped {
			t.Errorf("%s: %s %s", action, sc.LastResult, sc.LastMessage)
		}
	}
	if sc := h.run(t, h.add(t, store.Schedule{Action: store.ActionStart})); sc.LastResult != store.RunOK {
		t.Fatalf("start: %s %s", sc.LastResult, sc.LastMessage)
	}
	if got := h.fake.Calls(); !slices.Equal(got, []string{"start"}) {
		t.Fatalf("calls: %v", got)
	}
}

func TestBackupAndFailure(t *testing.T) {
	h := newHarness(t)
	if sc := h.run(t, h.add(t, store.Schedule{Name: "Nightly", Action: store.ActionBackup})); sc.LastResult != store.RunOK {
		t.Fatalf("backup: %s %s", sc.LastResult, sc.LastMessage)
	}
	if got := h.fake.Calls(); !slices.Equal(got, []string{"backup scheduled Nightly"}) {
		t.Fatalf("calls: %v", got)
	}
	h.fake.lastError = "The restart failed: port in use"
	if sc := h.run(t, h.add(t, store.Schedule{Action: store.ActionRestart})); sc.LastResult != store.RunFailed || !strings.Contains(sc.LastMessage, "port in use") {
		t.Fatalf("failed restart: %s %s", sc.LastResult, sc.LastMessage)
	}
}

func TestUpdate(t *testing.T) {
	h := newHarness(t)
	sc := h.add(t, store.Schedule{Action: store.ActionUpdate, WarnMinutes: 1})

	h.fake.update = instances.UpdateInfo{Current: "1.21.4", Latest: "1.21.4"}
	if got := h.run(t, sc); got.LastResult != store.RunSkipped || len(h.fake.Calls()) != 0 {
		t.Fatalf("up to date: %s %s, calls %v", got.LastResult, got.LastMessage, h.fake.Calls())
	}

	h.fake.update = instances.UpdateInfo{Current: "1.21.4", Latest: "1.21.5", Available: true}
	if got := h.run(t, sc); got.LastResult != store.RunOK || got.LastMessage != "Updated to 1.21.5." {
		t.Fatalf("update: %s %s", got.LastResult, got.LastMessage)
	}
	want := []string{"say Server update in 1 minute.", "say Server update in 30 seconds.", "say Server update in 10 seconds.", "stop", "update build", "start"}
	if got := h.fake.Calls(); !slices.Equal(got, want) {
		t.Fatalf("calls:\n%v\nwant\n%v", got, want)
	}

	// A new game version is reported, not installed.
	h.fake.calls = nil
	h.fake.update = instances.UpdateInfo{Current: "1.21.4", Latest: "1.21.4", Held: "26.1"}
	if got := h.run(t, sc); got.LastResult != store.RunSkipped || !strings.Contains(got.LastMessage, "Version 26.1 is waiting") || len(h.fake.Calls()) != 0 {
		t.Fatalf("held: %s %s, calls %v", got.LastResult, got.LastMessage, h.fake.Calls())
	}
	h.fake.update = instances.UpdateInfo{Current: "1.21.4", Latest: "1.21.5", Available: true}

	// An update check only reports.
	h.fake.calls = nil
	if got := h.run(t, h.add(t, store.Schedule{Action: store.ActionUpdateCheck})); got.LastMessage != "Update available: 1.21.5 (installed: 1.21.4)." {
		t.Fatalf("check: %s", got.LastMessage)
	}
	if len(h.fake.Calls()) != 0 {
		t.Fatalf("a check changed something: %v", h.fake.Calls())
	}
	h.fake.updateErr = errors.New("no network")
	if got := h.run(t, sc); got.LastResult != store.RunFailed {
		t.Fatalf("failed check: %s", got.LastResult)
	}
}

func TestCancelStopsCountdown(t *testing.T) {
	h := newHarness(t)
	block := make(chan struct{})
	h.s.d.Sleep = func(ctx context.Context, _ time.Duration) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-block:
			return nil
		}
	}
	sc := h.add(t, store.Schedule{Action: store.ActionRestart, WarnMinutes: 5})
	h.s.Start(sc, "")
	eventually(t, func() bool { return h.s.Running(sc.ID) })
	if h.s.Start(sc, "") {
		t.Fatal("a second run started while the first was running")
	}
	h.s.Cancel(sc.ID)
	eventually(t, func() bool { return !h.s.Running(sc.ID) })
	got, _ := h.st.Schedule(context.Background(), "srv1", sc.ID)
	if got.LastResult != store.RunSkipped || slices.Contains(h.fake.Calls(), "restart") {
		t.Fatalf("after cancel: %s %s, calls %v", got.LastResult, got.LastMessage, h.fake.Calls())
	}
}

func TestZoneName(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("no time zone database")
	}
	if got := ZoneName(paris); got != "Europe/Paris" {
		t.Fatalf("named zone: %q", got)
	}
	if got := ZoneName(time.FixedZone("XYZ", -(3*3600 + 30*60))); got != "XYZ" {
		t.Fatalf("fixed zone: %q", got)
	}
	if got := ZoneName(time.Local); got == "" || got == "Local" {
		t.Fatalf("local zone: %q", got)
	}
}

func TestMaintenanceSkipsStarts(t *testing.T) {
	h := newHarness(t)
	h.fake.maintenance = true
	for _, tc := range []struct {
		action  string
		running bool
		want    string
	}{
		{store.ActionStart, false, store.RunSkipped},
		{store.ActionRestart, true, store.RunSkipped},
		{store.ActionUpdate, true, store.RunSkipped},
		{store.ActionStop, true, store.RunOK},
	} {
		h.fake.setRunning(tc.running)
		sc := h.run(t, h.add(t, store.Schedule{Name: tc.action, Cron: "0 4 * * *", Action: tc.action}))
		if sc.LastResult != tc.want {
			t.Errorf("%s: %s %s", tc.action, sc.LastResult, sc.LastMessage)
		}
	}
}
