// SPDX-License-Identifier: AGPL-3.0-or-later

package scheduler

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
)

func TestRestartSoon(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	at, err := h.s.RestartSoon(ctx, "srv1", 5, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Until(at); d < 4*time.Minute || d > 5*time.Minute {
		t.Errorf("restart in %s", d)
	}
	eventually(t, func() bool { return h.s.RestartAt("srv1").IsZero() })
	calls := h.fake.Calls()
	for _, want := range []string{"5 minutes", "1 minute", "10 seconds"} {
		if !slices.ContainsFunc(calls, func(c string) bool { return c == "say Server restart in "+want+"." }) {
			t.Errorf("no warning %q in %q", want, calls)
		}
	}
	if calls[len(calls)-1] != "restart" {
		t.Errorf("calls end with %q", calls[len(calls)-1])
	}
}

func TestRestartSoonCancelledOrOverdue(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	wait := make(chan struct{})
	h.s.d.Sleep = func(ctx context.Context, _ time.Duration) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wait:
			return nil
		}
	}
	if _, err := h.s.RestartSoon(ctx, "srv1", 5, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.RestartSoon(ctx, "srv1", 5, "admin"); !errors.Is(err, instances.ErrState) {
		t.Errorf("second countdown: %v", err)
	}
	if err := h.s.CancelRestart("srv1"); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return h.s.RestartAt("srv1").IsZero() })
	eventually(t, func() bool { return slices.Contains(h.fake.Calls(), "say The restart was cancelled.") })
	if err := h.s.CancelRestart("srv1"); !errors.Is(err, ErrNoRestart) {
		t.Errorf("cancel again: %v", err)
	}

	// The server was restarted by hand meanwhile: nothing to do.
	if _, err := h.s.RestartSoon(ctx, "srv1", 5, "admin"); err != nil {
		t.Fatal(err)
	}
	h.fake.mu.Lock()
	h.fake.started = time.Now()
	h.fake.mu.Unlock()
	close(wait)
	eventually(t, func() bool { return h.s.RestartAt("srv1").IsZero() })
	time.Sleep(20 * time.Millisecond)
	if slices.Contains(h.fake.Calls(), "restart") {
		t.Error("restarted a newer run")
	}

	h.fake.canBroadcast = false
	if _, err := h.s.RestartSoon(ctx, "srv1", 5, "admin"); !errors.Is(err, instances.ErrInvalid) {
		t.Errorf("without messages: %v", err)
	}
	h.fake.setRunning(false)
	if _, err := h.s.RestartSoon(ctx, "srv1", 5, "admin"); !errors.Is(err, instances.ErrState) {
		t.Errorf("stopped server: %v", err)
	}
}
