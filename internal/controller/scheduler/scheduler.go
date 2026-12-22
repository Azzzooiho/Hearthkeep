// SPDX-License-Identifier: AGPL-3.0-or-later

// Package scheduler runs each instance's scheduled tasks: restarts with
// warnings to players, backups, updates, console commands, start and stop.
//
// Schedules are standard five-field cron expressions in the panel's local
// time zone. A run that was due while the panel was down is skipped, not
// caught up: a restart at 04:00 that happens at 09:00 is rarely wanted.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/robfig/cron/v3"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// MaxWarnMinutes is the longest countdown before a restart, stop or update.
const MaxWarnMinutes = 60

var parser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// Parse checks a cron expression: five fields (minute hour day month
// weekday) or a descriptor such as @daily. @every is not allowed, because it
// does not follow the clock.
func Parse(expr string) (cron.Schedule, error) {
	if len(expr) > 100 {
		return nil, say.New("the schedule is too long")
	}
	if len(expr) > 6 && expr[:6] == "@every" {
		return nil, say.New("@every is not supported; use five fields, e.g. \"0 */6 * * *\" for every 6 hours")
	}
	return parser.Parse(expr)
}

// NextRuns returns the next n times a cron expression fires after t.
func NextRuns(expr string, t time.Time, n int) ([]time.Time, error) {
	s, err := Parse(expr)
	if err != nil {
		return nil, err
	}
	out := make([]time.Time, 0, n)
	for range n {
		t = s.Next(t)
		if t.IsZero() {
			break
		}
		out = append(out, t)
	}
	return out, nil
}

// Instances is what the scheduler needs from the instance manager.
type Instances interface {
	Get(ctx context.Context, id string) (store.Instance, error)
	// CheckMaintenance fails when maintenance mode forbids a start.
	CheckMaintenance(ctx context.Context, id string) error
	IsRunning(id string) bool
	StartedAt(id string) time.Time
	Players(id string) *instances.Players
	CanBroadcast(in store.Instance) bool
	Broadcast(ctx context.Context, id, message string) error
	SendCommand(ctx context.Context, id, line string) error
	Start(ctx context.Context, id string) error
	Stop(ctx context.Context, id string) error
	Restart(ctx context.Context, id string) error
	UpdateBuild(ctx context.Context, id string) error
	Backup(ctx context.Context, id string, req instances.BackupRequest) (store.Backup, <-chan error, error)
	CheckUpdate(ctx context.Context, id string) (instances.UpdateInfo, error)
	WaitIdle(ctx context.Context, id string, timeout time.Duration) error
	LastError(id string) string
}

// Deps are the scheduler's dependencies.
type Deps struct {
	Store     *store.Store
	Instances Instances
	Log       *slog.Logger
	// Audit records a run in the audit log.
	Audit func(ctx context.Context, action, instanceID string, details map[string]any)
	// Location is the time zone schedules are read in (default time.Local).
	Location *time.Location
	// Now and Sleep are replaced in tests.
	Now   func() time.Time
	Sleep func(ctx context.Context, d time.Duration) error
}

// Scheduler runs scheduled tasks.
type Scheduler struct {
	d Deps

	mu      sync.Mutex
	running map[int64]context.CancelFunc
	// soon are the restarts someone asked for with a countdown, by server.
	soon map[string]*soonRestart
	wg   sync.WaitGroup
	// ctx is the scheduler's lifetime, set by Run; runs derive from it.
	ctx context.Context
}

// New returns a scheduler. Call Run to start it.
func New(d Deps) *Scheduler {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Location == nil {
		d.Location = time.Local
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Sleep == nil {
		d.Sleep = sleep
	}
	if d.Audit == nil {
		d.Audit = func(context.Context, string, string, map[string]any) {}
	}
	return &Scheduler{d: d, running: map[int64]context.CancelFunc{}, soon: map[string]*soonRestart{}, ctx: context.Background()}
}

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Location is the time zone schedules use.
func (s *Scheduler) Location() *time.Location { return s.d.Location }

// Run checks the schedules at the start of every minute until ctx ends,
// then waits for runs in progress to stop.
func (s *Scheduler) Run(ctx context.Context) {
	s.mu.Lock()
	s.ctx = ctx
	s.mu.Unlock()
	if err := s.d.Store.ResetRunningSchedules(ctx); err != nil {
		s.d.Log.Error("reset interrupted schedules", "err", err)
	}
	for {
		now := s.d.Now()
		next := now.Truncate(time.Minute).Add(time.Minute)
		if err := sleep(ctx, next.Sub(now)); err != nil {
			break
		}
		s.Tick(ctx, next)
	}
	s.wg.Wait()
}

// Tick starts every enabled schedule that is due at minute t.
func (s *Scheduler) Tick(ctx context.Context, t time.Time) {
	t = t.In(s.d.Location).Truncate(time.Minute)
	list, err := s.d.Store.EnabledSchedules(ctx)
	if err != nil {
		s.d.Log.Error("list schedules", "err", err)
		return
	}
	for _, sc := range list {
		cs, err := Parse(sc.Cron)
		if err != nil {
			s.d.Log.Warn("schedule has an invalid cron expression", "schedule", sc.ID, "cron", sc.Cron, "err", err)
			continue
		}
		if cs.Next(t.Add(-time.Second)).Equal(t) {
			s.Start(sc, "")
		}
	}
}

// Start runs a schedule in the background, unless it is already running.
// by names the user who asked for a manual run; empty for the clock.
func (s *Scheduler) Start(sc store.Schedule, by string) bool {
	s.mu.Lock()
	ctx := s.ctx
	if ctx.Err() != nil {
		s.mu.Unlock()
		return false
	}
	if _, ok := s.running[sc.ID]; ok {
		s.mu.Unlock()
		s.d.Log.Info("schedule still running, skipped", "schedule", sc.ID)
		return false
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.running[sc.ID] = cancel
	s.wg.Add(1)
	s.mu.Unlock()
	start := s.d.Now()
	if err := s.d.Store.RecordScheduleRun(ctx, sc.ID, start, store.RunRunning, ""); err != nil {
		s.d.Log.Error("record schedule start", "schedule", sc.ID, "err", err)
	}
	go func() {
		defer s.wg.Done()
		defer func() {
			s.mu.Lock()
			delete(s.running, sc.ID)
			s.mu.Unlock()
			cancel()
		}()
		result, msg := s.execute(runCtx, sc)
		if runCtx.Err() != nil && ctx.Err() == nil && result != store.RunOK {
			result, msg = store.RunSkipped, "Cancelled."
		}
		bg := context.WithoutCancel(ctx)
		if err := s.d.Store.RecordScheduleRun(bg, sc.ID, start, result, msg); err != nil {
			s.d.Log.Error("record schedule result", "schedule", sc.ID, "err", err)
		}
		s.d.Log.Info("scheduled task ran", "schedule", sc.ID, "instance", sc.InstanceID, "action", sc.Action, "result", result, "message", msg)
		details := map[string]any{"schedule": sc.ID, "name": sc.Name, "task": sc.Action, "result": result, "message": msg}
		if by != "" {
			details["run_by"] = by
		}
		s.d.Audit(bg, "schedule.run", sc.InstanceID, details)
	}()
	return true
}

// Cancel stops a schedule's run in progress, such as a countdown.
func (s *Scheduler) Cancel(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cancel, ok := s.running[id]; ok {
		cancel()
	}
}

// Running says whether a schedule is running now.
func (s *Scheduler) Running(id int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.running[id]
	return ok
}

const (
	startTimeout   = 15 * time.Minute
	stopTimeout    = 10 * time.Minute
	installTimeout = 60 * time.Minute
)

func (s *Scheduler) execute(ctx context.Context, sc store.Schedule) (string, string) {
	m := s.d.Instances
	in, err := m.Get(ctx, sc.InstanceID)
	if err != nil {
		return store.RunFailed, err.Error()
	}
	switch sc.Action {
	case store.ActionStart, store.ActionRestart, store.ActionUpdate:
		// Checked first, so a server is not stopped that cannot start again.
		if err := m.CheckMaintenance(ctx, sc.InstanceID); errors.Is(err, instances.ErrMaintenance) {
			return store.RunSkipped, "Skipped: maintenance mode is on."
		} else if err != nil {
			return store.RunFailed, err.Error()
		}
	}
	running := m.IsRunning(sc.InstanceID)
	if sc.OnlyWhenEmpty && running {
		p := m.Players(sc.InstanceID)
		switch {
		case p == nil:
			return store.RunSkipped, "Skipped: the panel can't tell whether players are online."
		case p.Online == 1:
			return store.RunSkipped, "Skipped: 1 player is online."
		case p.Online > 1:
			return store.RunSkipped, fmt.Sprintf("Skipped: %d players are online.", p.Online)
		}
	}
	fail := func(err error) (string, string) { return store.RunFailed, err.Error() }

	switch sc.Action {
	case store.ActionCommand:
		if !running {
			return store.RunSkipped, "Skipped: the server is not running."
		}
		if err := m.SendCommand(ctx, sc.InstanceID, sc.Command); err != nil {
			return fail(err)
		}
		return store.RunOK, "Sent \"" + sc.Command + "\"."

	case store.ActionStart:
		if running {
			return store.RunSkipped, "Skipped: the server is already running."
		}
		if err := s.startAndWait(ctx, sc.InstanceID); err != nil {
			return fail(err)
		}
		return store.RunOK, "Started the server."

	case store.ActionBackup:
		_, done, err := m.Backup(ctx, sc.InstanceID, instances.BackupRequest{Kind: store.BackupScheduled, Note: sc.Name})
		if err != nil {
			return fail(err)
		}
		select {
		case err := <-done:
			if err != nil {
				return fail(err)
			}
		case <-ctx.Done():
			return fail(ctx.Err())
		}
		return store.RunOK, "Backed up the server."

	case store.ActionRestart, store.ActionStop:
		if !running {
			return store.RunSkipped, "Skipped: the server is not running."
		}
		noun := map[string]string{store.ActionRestart: "restart", store.ActionStop: "shutdown"}[sc.Action]
		if err := s.countdown(ctx, in, sc.WarnMinutes, noun); err != nil {
			return fail(err)
		}
		if !m.IsRunning(sc.InstanceID) {
			return store.RunSkipped, "Skipped: the server stopped during the countdown."
		}
		if sc.Action == store.ActionStop {
			if err := m.Stop(ctx, sc.InstanceID); err != nil {
				return fail(err)
			}
			if err := s.waitOp(ctx, sc.InstanceID, stopTimeout); err != nil {
				return fail(err)
			}
			return store.RunOK, "Stopped the server."
		}
		if err := m.Restart(ctx, sc.InstanceID); err != nil {
			return fail(err)
		}
		if err := s.waitOp(ctx, sc.InstanceID, stopTimeout+startTimeout); err != nil {
			return fail(err)
		}
		return store.RunOK, "Restarted the server."

	case store.ActionUpdateCheck:
		info, err := m.CheckUpdate(ctx, sc.InstanceID)
		if err != nil {
			return fail(err)
		}
		if info.Available {
			return store.RunOK, fmt.Sprintf("Update available: %s (installed: %s).", info.Latest, info.Current) + heldNote(info)
		}
		return store.RunOK, "Up to date: " + info.Current + "." + heldNote(info)

	case store.ActionUpdate:
		return s.update(ctx, in, sc)
	}
	return store.RunFailed, "unknown task " + sc.Action
}

// update installs a newer version, stopping the server around it with a
// countdown and starting it again if it was running.
func (s *Scheduler) update(ctx context.Context, in store.Instance, sc store.Schedule) (string, string) {
	m := s.d.Instances
	info, err := m.CheckUpdate(ctx, in.ID)
	switch {
	case errors.Is(err, instances.ErrNoUpdateCheck):
		// Update anyway: the installer fetches whatever is current.
	case err != nil:
		return store.RunFailed, err.Error()
	case !info.Available:
		return store.RunSkipped, "Already up to date: " + info.Current + "." + heldNote(info)
	}
	wasRunning := m.IsRunning(in.ID)
	if wasRunning {
		if err := s.countdown(ctx, in, sc.WarnMinutes, "update"); err != nil {
			return store.RunFailed, err.Error()
		}
		if err := m.Stop(ctx, in.ID); err != nil {
			return store.RunFailed, err.Error()
		}
		if err := s.waitOp(ctx, in.ID, stopTimeout); err != nil {
			return store.RunFailed, err.Error()
		}
	}
	if err := m.UpdateBuild(ctx, in.ID); err != nil {
		return store.RunFailed, err.Error()
	}
	if err := s.waitOp(ctx, in.ID, installTimeout); err != nil {
		// The update failed; bring the old version back up.
		if wasRunning {
			_ = s.startAndWait(ctx, in.ID)
		}
		return store.RunFailed, err.Error()
	}
	msg := "Updated the server."
	if info.Latest != "" {
		msg = "Updated to " + info.Latest + "." + heldNote(info)
	}
	if wasRunning {
		if err := s.startAndWait(ctx, in.ID); err != nil {
			return store.RunFailed, msg + " Starting it again failed: " + err.Error()
		}
	}
	return store.RunOK, msg
}

// heldNote tells about a version that waits for someone to confirm it.
func heldNote(info instances.UpdateInfo) string {
	if info.Held == "" {
		return ""
	}
	return " Version " + info.Held + " is waiting: open the server's settings to check your plugins and change to it."
}

func (s *Scheduler) startAndWait(ctx context.Context, id string) error {
	if err := s.d.Instances.Start(ctx, id); err != nil {
		return err
	}
	return s.waitOp(ctx, id, startTimeout)
}

// waitOp waits for the instance's current operation to end and reports
// its error, if any.
func (s *Scheduler) waitOp(ctx context.Context, id string, timeout time.Duration) error {
	if err := s.d.Instances.WaitIdle(ctx, id, timeout); err != nil {
		return err
	}
	if msg := s.d.Instances.LastError(id); msg != "" {
		return errors.New(msg)
	}
	return nil
}

// warnAt are the points of a countdown, before the action.
var warnAt = []time.Duration{
	60 * time.Minute, 30 * time.Minute, 15 * time.Minute, 10 * time.Minute, 5 * time.Minute,
	3 * time.Minute, 2 * time.Minute, time.Minute, 30 * time.Second, 10 * time.Second,
}

// countdown warns players at set points over warn minutes and returns when
// the time is up. Without a way to message players it returns at once.
func (s *Scheduler) countdown(ctx context.Context, in store.Instance, warn int, noun string) error {
	if warn <= 0 {
		return nil
	}
	if !s.d.Instances.CanBroadcast(in) {
		s.d.Log.Info("no broadcast command; skipping the countdown", "instance", in.ID)
		return nil
	}
	total := time.Duration(min(warn, MaxWarnMinutes)) * time.Minute
	points := []time.Duration{total}
	for _, p := range warnAt {
		if p < total {
			points = append(points, p)
		}
	}
	left := total
	for _, p := range points {
		if err := s.d.Sleep(ctx, left-p); err != nil {
			return err
		}
		left = p
		msg := fmt.Sprintf("Server %s in %s.", noun, humanLeft(p))
		if err := s.d.Instances.Broadcast(ctx, in.ID, msg); err != nil {
			s.d.Log.Warn("countdown message failed", "instance", in.ID, "err", err)
		}
	}
	return s.d.Sleep(ctx, left)
}

func humanLeft(d time.Duration) string {
	switch {
	case d >= 2*time.Minute:
		return fmt.Sprintf("%d minutes", int(d/time.Minute))
	case d >= time.Minute:
		return "1 minute"
	default:
		return fmt.Sprintf("%d seconds", int(d/time.Second))
	}
}

// ZoneName names a time zone for people: the IANA name when known (such
// as "Europe/Paris"), else its abbreviation and offset. Go calls the
// system zone "Local" unless TZ is set, so the name is read from the
// /etc/localtime link, as systemd's timedatectl sets it.
func ZoneName(loc *time.Location) string {
	if name := loc.String(); name != "Local" {
		return name
	}
	if target, err := os.Readlink("/etc/localtime"); err == nil {
		if i := strings.Index(target, "zoneinfo/"); i >= 0 {
			if name := target[i+len("zoneinfo/"):]; name != "" {
				return name
			}
		}
	}
	abbr, off := time.Now().In(loc).Zone()
	sign := "+"
	if off < 0 {
		sign, off = "-", -off
	}
	return fmt.Sprintf("%s (UTC%s%02d:%02d)", abbr, sign, off/3600, off%3600/60)
}
