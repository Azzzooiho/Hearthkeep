// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMaintenanceBlocksStarts(t *testing.T) {
	h := newHarness(t, fastPolicy)
	ctx := context.Background()
	in := h.create(t, map[string]int{"game": freePort(t)})
	set := map[string]func(on bool) error{
		"server": func(on bool) error { return h.m.SetMaintenance(ctx, in.ID, on) },
		"panel":  func(on bool) error { _, err := h.m.SetPanelMaintenance(ctx, on, "admin"); return err },
	}
	for name, turn := range set {
		if err := turn(true); err != nil {
			t.Fatal(err)
		}
		for what, err := range map[string]error{
			"start": h.m.Start(ctx, in.ID), "restart": h.m.Restart(ctx, in.ID), "check": h.m.CheckMaintenance(ctx, in.ID),
		} {
			if !errors.Is(err, ErrMaintenance) || !errors.Is(err, ErrState) {
				t.Errorf("%s, %s: %v", name, what, err)
			}
		}
		if err := h.m.CheckMaintenance(AsAdmin(ctx), in.ID); err != nil {
			t.Errorf("%s: admin: %v", name, err)
		}
		if err := turn(false); err != nil {
			t.Fatal(err)
		}
		if err := h.m.CheckMaintenance(ctx, in.ID); err != nil {
			t.Errorf("%s: off: %v", name, err)
		}
	}
	if p, err := h.m.SetPanelMaintenance(ctx, true, "admin"); err != nil || p.By != "admin" || p.Since.IsZero() {
		t.Errorf("%+v %v", p, err)
	}
	// An admin starts it; a crash is then not restarted.
	if err := h.m.Start(AsAdmin(ctx), in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateRunning)
	h.crash(in.ID, 1)
	h.waitState(t, in.ID, StateCrashed)
	time.Sleep(400 * time.Millisecond)
	if n := h.starts(in.ID); n != 1 {
		t.Errorf("started %d times", n)
	}
	if st := h.state(t, in.ID); st.RestartAt != nil {
		t.Error("a restart is waiting")
	}
	if err := h.m.SetMaintenance(ctx, "nope", true); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
}

func TestMaintenanceKeepsServerAsleep(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	id := h.installed(t, "A")
	if err := h.store.PlayerJoined(ctx, id, "Steve", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := h.m.SetMaintenance(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if got := h.m.wake(ctx, id, "Steve", "203.0.113.5", nil); got != sayClosed {
		t.Errorf("%q", got)
	}
	// Strangers learn nothing more than before.
	if got := h.m.wake(ctx, id, "Nobody", "203.0.113.5", nil); got != sayStranger {
		t.Errorf("%q", got)
	}
}
