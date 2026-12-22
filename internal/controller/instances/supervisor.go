// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// CrashPolicy says how crashed servers are restarted. Docker's own restart
// policy is off: the panel decides, so it can back off and give up.
type CrashPolicy struct {
	// FirstDelay is the wait before the first restart; each further crash
	// in a row doubles it, up to MaxDelay.
	FirstDelay time.Duration
	MaxDelay   time.Duration
	// LoopCount crashes within LoopWindow is a crash loop: the server is
	// flagged and not restarted until someone starts it.
	LoopCount  int
	LoopWindow time.Duration
	// StableRun is how long a run must last for the crash streak (and so
	// the delay) to start over.
	StableRun time.Duration
	// AutostartGap is the most autostart waits for one server to be ready
	// before starting the next, so they do not all load at once.
	AutostartGap time.Duration
}

// DefaultCrashPolicy waits 10 s, 20 s, 40 s … up to 5 min; 3 crashes in 10 minutes
// is a loop.
var DefaultCrashPolicy = CrashPolicy{
	FirstDelay: 10 * time.Second, MaxDelay: 5 * time.Minute,
	LoopCount: 3, LoopWindow: 10 * time.Minute, StableRun: 10 * time.Minute,
	AutostartGap: 2 * time.Minute,
}

// intendedExitWindow is how long after a stop command typed in the console
// an exit counts as intended rather than as a crash.
const intendedExitWindow = 5 * time.Minute

func (p CrashPolicy) delay(streak int) time.Duration {
	d := p.FirstDelay
	for i := 1; i < streak && d < p.MaxDelay; i++ {
		d *= 2
	}
	return min(d, p.MaxDelay)
}

// crashLoopMessage explains why a server was not restarted.
func (p CrashPolicy) crashLoopMessage() string {
	return fmt.Sprintf("The server crashed %d times within %s, so it is not restarted automatically. "+
		"Check the console for the cause, then start it again.", p.LoopCount, humanDuration(p.LoopWindow))
}

func humanDuration(d time.Duration) string {
	switch {
	case d >= time.Minute && d%time.Minute == 0:
		n := int(d / time.Minute)
		if n == 1 {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", n)
	default:
		return d.Round(time.Second).String()
	}
}

// noteCommand remembers a stop command typed in the console, so the exit
// that follows is not taken for a crash.
func (m *Manager) noteCommand(id, stopCommand, line string) {
	if stopCommand == "" || !strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(line, "/")), stopCommand) {
		return
	}
	l := m.get(id)
	m.mu.Lock()
	l.stopTypedAt = time.Now()
	m.mu.Unlock()
}

// onUnexpectedExit handles a container that stopped while it should run.
func (m *Manager) onUnexpectedExit(id string, rt *agentv1.InstanceRuntime) {
	ctx := context.WithoutCancel(m.bg())
	in, err := m.d.Store.Instance(ctx, id)
	if err != nil || !in.WantRunning {
		return
	}
	l := m.get(id)
	now := time.Now()
	m.mu.Lock()
	typed := !l.stopTypedAt.IsZero() && now.Sub(l.stopTypedAt) < intendedExitWindow
	l.stopTypedAt = time.Time{}
	m.mu.Unlock()
	if typed && !rt.GetOomKilled() {
		if err := m.d.Store.SetWantRunning(ctx, id, false); err != nil {
			m.d.Log.Error("record stop", "instance", id, "err", err)
		}
		m.panel(ctx, id, "The server stopped after the stop command.")
		return
	}

	m.panel(ctx, id, crashMessage(rt))
	m.d.Log.Warn("instance stopped unexpectedly", "instance", id, "exit_code", rt.GetExitCode(), "oom", rt.GetOomKilled())
	m.auditSystem(ctx, "instance.crashed", id, map[string]any{"exit_code": rt.GetExitCode(), "oom_killed": rt.GetOomKilled()})
	go m.explainCrash(ctx, in, rt)

	p := m.policy
	m.mu.Lock()
	kept := l.crashes[:0]
	for _, t := range l.crashes {
		if now.Sub(t) < p.LoopWindow {
			kept = append(kept, t)
		}
	}
	l.crashes = append(kept, now)
	if started := rt.GetStartedAtUnix(); started > 0 && now.Sub(time.Unix(started, 0)) >= p.StableRun {
		l.streak = 0
	}
	l.streak++
	crashes, streak := len(l.crashes), l.streak
	m.mu.Unlock()

	if crashes >= p.LoopCount {
		if err := m.d.Store.SetCrashLoop(ctx, id, &now); err != nil {
			m.d.Log.Error("record crash loop", "instance", id, "err", err)
		}
		m.panel(ctx, id, p.crashLoopMessage())
		m.d.Log.Error("instance is crash looping; not restarting", "instance", id, "crashes", crashes)
		m.auditSystem(ctx, "instance.crash_loop", id, map[string]any{"crashes": crashes, "window_seconds": int(p.LoopWindow.Seconds())})
		return
	}
	if !in.RestartOnCrash {
		m.panel(ctx, id, "Automatic restart after a crash is off for this server.")
		return
	}
	if err := m.checkMaintenance(ctx, in); err != nil {
		m.panel(ctx, id, "Not restarted automatically: maintenance mode is on.")
		return
	}
	d := p.delay(streak)
	m.panel(ctx, id, fmt.Sprintf("Restarting automatically in %s.", humanDuration(d)))
	m.scheduleRestart(id, d)
}

func (m *Manager) auditSystem(ctx context.Context, action, id string, details map[string]any) {
	if err := m.d.Store.Audit(ctx, store.AuditEntry{Username: "system", Action: action, Target: "instance:" + id, Details: details}); err != nil {
		m.d.Log.Error("audit write failed", "action", action, "err", err)
	}
}

func (m *Manager) scheduleRestart(id string, d time.Duration) {
	l := m.get(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	if l.restartTimer != nil {
		l.restartTimer.Stop()
	}
	l.restartAt = time.Now().Add(d)
	l.restartGen++
	gen := l.restartGen
	l.restartTimer = time.AfterFunc(d, func() { m.autoRestart(id, gen) })
}

func (m *Manager) autoRestart(id string, gen uint64) {
	ctx := m.bg()
	if ctx.Err() != nil {
		return
	}
	l := m.get(id)
	m.mu.Lock()
	if l.restartTimer == nil || l.restartGen != gen {
		// Cancelled or replaced in the meantime.
		m.mu.Unlock()
		return
	}
	l.restartTimer, l.restartAt = nil, time.Time{}
	m.mu.Unlock()
	in, err := m.d.Store.Instance(ctx, id)
	if err != nil || !in.WantRunning || in.CrashLoopAt != nil {
		return
	}
	if err := m.startOp(ctx, id, opStarting, true); err != nil {
		if errors.Is(err, ErrBusy) {
			// A backup or install is still running (the crash may have
			// happened during one): try again once it is done.
			m.scheduleRestart(id, m.policy.FirstDelay)
			return
		}
		m.panel(ctx, id, "The automatic restart failed: "+err.Error())
		m.d.Log.Warn("automatic restart failed", "instance", id, "err", err)
		return
	}
	m.d.Log.Info("restarted crashed instance", "instance", id)
	m.auditSystem(ctx, "instance.auto_restart", id, nil)
}

// cancelRestart drops a pending automatic restart.
func (m *Manager) cancelRestart(id string) {
	l := m.get(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	if l.restartTimer != nil {
		l.restartTimer.Stop()
		l.restartTimer, l.restartAt = nil, time.Time{}
	}
}

// resetCrashes forgets past crashes: someone started the server by hand.
func (m *Manager) resetCrashes(ctx context.Context, in store.Instance) error {
	m.cancelRestart(in.ID)
	l := m.get(in.ID)
	m.mu.Lock()
	l.crashes, l.streak = nil, 0
	m.mu.Unlock()
	if in.CrashLoopAt != nil {
		return m.d.Store.SetCrashLoop(ctx, in.ID, nil)
	}
	return nil
}

// SetRestartOnCrash changes whether a crashed server restarts on its own.
func (m *Manager) SetRestartOnCrash(ctx context.Context, id string, on bool) error {
	if err := m.d.Store.SetRestartOnCrash(ctx, id, on); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	if !on {
		m.cancelRestart(id)
	}
	return nil
}

// waitReady waits until a server is ready, stopped, or the timeout passes.
func (m *Manager) waitReady(ctx context.Context, id string, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		l := m.get(id)
		m.mu.Lock()
		done := l.ready || (l.busy == "" && !running(l.rt))
		m.mu.Unlock()
		if done {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
