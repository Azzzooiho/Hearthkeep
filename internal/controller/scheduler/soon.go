// SPDX-License-Identifier: AGPL-3.0-or-later

package scheduler

import (
	"context"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
)

// soonRestart is a restart that waits for its countdown.
type soonRestart struct {
	at     time.Time
	cancel context.CancelFunc
}

// ErrNoRestart is returned when there is no countdown to cancel.
var ErrNoRestart = say.New("no restart is waiting")

// RestartSoon warns the players on a server and restarts it after the
// given minutes. by names who asked for it.
func (s *Scheduler) RestartSoon(ctx context.Context, id string, minutes int, by string) (time.Time, error) {
	m := s.d.Instances
	in, err := m.Get(ctx, id)
	if err != nil {
		return time.Time{}, err
	}
	switch {
	case minutes < 1 || minutes > MaxWarnMinutes:
		return time.Time{}, say.Errorf("%w: the countdown must be 1 to %d minutes", instances.ErrInvalid, MaxWarnMinutes)
	case !m.IsRunning(id):
		return time.Time{}, say.Errorf("%w: the server is not running", instances.ErrState)
	case !m.CanBroadcast(in):
		return time.Time{}, say.Errorf("%w: the panel cannot send messages to players of this game", instances.ErrInvalid)
	}
	if err := m.CheckMaintenance(ctx, id); err != nil {
		return time.Time{}, err
	}
	asAdmin := instances.IsAdmin(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return time.Time{}, s.ctx.Err()
	}
	if s.soon[id] != nil {
		return time.Time{}, say.Errorf("%w: a restart is already counting down", instances.ErrState)
	}
	run := m.StartedAt(id)
	rctx, cancel := context.WithCancel(s.ctx)
	r := &soonRestart{at: s.d.Now().Add(time.Duration(minutes) * time.Minute), cancel: cancel}
	s.soon[id] = r
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		err := s.countdown(rctx, in, minutes, "restart")
		s.mu.Lock()
		delete(s.soon, id)
		cancelled := rctx.Err() != nil
		stopping := s.ctx.Err() != nil
		s.mu.Unlock()
		cancel()
		bg := context.WithoutCancel(rctx)
		if asAdmin {
			bg = instances.AsAdmin(bg)
		}
		switch {
		case stopping:
			return
		case cancelled:
			if m.IsRunning(id) && m.StartedAt(id).Equal(run) {
				if err := m.Broadcast(bg, id, "The restart was cancelled."); err != nil {
					s.d.Log.Warn("cancel message failed", "instance", id, "err", err)
				}
			}
			return
		case !m.IsRunning(id) || !m.StartedAt(id).Equal(run):
			s.d.Log.Info("restart skipped: the server stopped during the countdown", "instance", id)
			return
		}
		if err == nil {
			err = m.Restart(bg, id)
		}
		details := map[string]any{"minutes": minutes, "run_by": by}
		if err != nil {
			s.d.Log.Warn("restart after countdown failed", "instance", id, "err", err)
			details["error"] = err.Error()
		}
		s.d.Audit(bg, "instance.countdown_restart", id, details)
	}()
	return r.at, nil
}

// RestartAt returns when a counting-down restart happens, or the zero time.
func (s *Scheduler) RestartAt(id string) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.soon[id]; r != nil {
		return r.at
	}
	return time.Time{}
}

// CancelRestart stops a restart's countdown and tells the players.
func (s *Scheduler) CancelRestart(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.soon[id]
	if r == nil {
		return ErrNoRestart
	}
	r.cancel()
	return nil
}
