// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"testing"
	"time"
)

func fastPolicy(d *Deps) {
	d.CrashPolicy = &CrashPolicy{
		FirstDelay: 50 * time.Millisecond, MaxDelay: 400 * time.Millisecond,
		LoopCount: 3, LoopWindow: time.Minute, StableRun: time.Minute, AutostartGap: time.Second,
	}
}

func (h *harness) starts(id string) int {
	h.agent.mu.Lock()
	defer h.agent.mu.Unlock()
	return h.agent.starts[id]
}

func (h *harness) crash(id string, code int32) {
	h.agent.mu.Lock()
	h.agent.exit(id, code)
	h.agent.mu.Unlock()
}

func TestCrashPolicyDelays(t *testing.T) {
	p := DefaultCrashPolicy
	want := []time.Duration{10 * time.Second, 20 * time.Second, 40 * time.Second, 80 * time.Second, 160 * time.Second, 5 * time.Minute, 5 * time.Minute}
	for i, w := range want {
		if got := p.delay(i + 1); got != w {
			t.Errorf("crash %d: %s, want %s", i+1, got, w)
		}
	}
}

func TestCrashRestartsThenStopsLooping(t *testing.T) {
	h := newHarness(t, fastPolicy)
	ctx := context.Background()
	in := h.create(t, map[string]int{"game": freePort(t)})
	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateRunning)

	// Two crashes are restarted, each after a longer wait.
	for n := 1; n <= 2; n++ {
		h.crash(in.ID, 1)
		eventually(t, "restart pending", func() bool { return h.state(t, in.ID).RestartAt != nil || h.starts(in.ID) > n })
		eventually(t, "restarted", func() bool { return h.starts(in.ID) == n+1 })
		h.waitState(t, in.ID, StateRunning)
	}
	// The third within the window is a loop: flagged, not restarted.
	h.crash(in.ID, 1)
	eventually(t, "crash loop", func() bool { return h.state(t, in.ID).CrashLoop })
	time.Sleep(600 * time.Millisecond)
	if n := h.starts(in.ID); n != 3 {
		t.Fatalf("restarted during a crash loop: %d starts", n)
	}
	st := h.state(t, in.ID)
	if st.State != StateCrashed || st.RestartAt != nil {
		t.Fatalf("loop status: %+v", st)
	}
	stored, _ := h.store.Instance(ctx, in.ID)
	if stored.CrashLoopAt == nil {
		t.Fatal("crash loop not stored")
	}
	entries, err := h.store.ListAudit(ctx, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	var loops, restarts int
	for _, e := range entries {
		switch e.Action {
		case "instance.crash_loop":
			loops++
		case "instance.auto_restart":
			restarts++
		}
	}
	if loops != 1 || restarts != 2 {
		t.Fatalf("audit: %d loops, %d restarts", loops, restarts)
	}

	// Starting by hand clears the flag.
	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateRunning)
	stored, _ = h.store.Instance(ctx, in.ID)
	if stored.CrashLoopAt != nil {
		t.Fatal("crash loop not cleared by a manual start")
	}
}

func TestStopCommandIsNotACrash(t *testing.T) {
	h := newHarness(t, fastPolicy)
	ctx := context.Background()
	in := h.create(t, map[string]int{"game": freePort(t)})
	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateRunning)
	if err := h.m.SendCommand(ctx, in.ID, "/stop"); err != nil {
		t.Fatal(err)
	}
	h.crash(in.ID, 0)
	h.waitState(t, in.ID, StateStopped)
	time.Sleep(200 * time.Millisecond)
	if n := h.starts(in.ID); n != 1 {
		t.Fatalf("restarted after a stop command: %d starts", n)
	}
}

func TestNoRestartWhenTurnedOff(t *testing.T) {
	h := newHarness(t, fastPolicy)
	ctx := context.Background()
	in := h.create(t, map[string]int{"game": freePort(t)})
	if err := h.m.SetRestartOnCrash(ctx, in.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateRunning)
	h.crash(in.ID, 137)
	h.waitState(t, in.ID, StateCrashed)
	time.Sleep(200 * time.Millisecond)
	if n := h.starts(in.ID); n != 1 {
		t.Fatalf("restarted with restart off: %d starts", n)
	}
}

func TestStopCancelsPendingRestart(t *testing.T) {
	h := newHarness(t, func(d *Deps) {
		fastPolicy(d)
		d.CrashPolicy.FirstDelay = 300 * time.Millisecond
	})
	ctx := context.Background()
	in := h.create(t, map[string]int{"game": freePort(t)})
	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateRunning)
	h.crash(in.ID, 1)
	eventually(t, "restart pending", func() bool { return h.state(t, in.ID).RestartAt != nil })
	if err := h.m.Stop(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if n := h.starts(in.ID); n != 1 {
		t.Fatalf("restarted after stop: %d starts", n)
	}
	h.waitState(t, in.ID, StateStopped)
}

// A crash while the server is busy (e.g. a backup is being taken) restarts
// it once the operation is done, instead of giving up.
func TestRestartWaitsWhileBusy(t *testing.T) {
	h := newHarness(t, fastPolicy)
	ctx := context.Background()
	in := h.create(t, map[string]int{"game": freePort(t)})
	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateRunning)

	l, err := h.m.claim(in.ID, "backing up")
	if err != nil {
		t.Fatal(err)
	}
	h.crash(in.ID, 1)
	time.Sleep(300 * time.Millisecond) // several restart attempts
	if n := h.starts(in.ID); n != 1 {
		t.Fatalf("started while busy: %d starts", n)
	}
	h.m.release(l, "")
	eventually(t, "restarted after the backup", func() bool { return h.starts(in.ID) == 2 })
	h.waitState(t, in.ID, StateRunning)
}
